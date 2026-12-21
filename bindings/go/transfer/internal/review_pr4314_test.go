package internal

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/blob"
	"ocm.software/open-component-model/bindings/go/credentials"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	descriptorv2 "ocm.software/open-component-model/bindings/go/descriptor/v2"
	ctfrepo "ocm.software/open-component-model/bindings/go/oci/spec/repository/v1/ctf"
	"ocm.software/open-component-model/bindings/go/repository"
	"ocm.software/open-component-model/bindings/go/runtime"
	uploadv1alpha1 "ocm.software/open-component-model/bindings/go/transfer/transformation/spec/v1alpha1"
	transformv1alpha1 "ocm.software/open-component-model/bindings/go/transform/spec/v1alpha1"
	wgetrepo "ocm.software/open-component-model/bindings/go/wget/repository"
	wgetaccessv1 "ocm.software/open-component-model/bindings/go/wget/spec/access/v1"
)

type pr4314CredResolver struct{}

func (pr4314CredResolver) Resolve(_ context.Context, _ runtime.Identity) (runtime.Typed, error) {
	return nil, credentials.ErrNotFound
}

type pr4314RepoProvider struct {
	repository.ComponentVersionRepositoryProvider
	repo repository.ComponentVersionRepository
}

func (p pr4314RepoProvider) GetComponentVersionRepositoryCredentialConsumerIdentity(_ context.Context, _ runtime.Typed) (runtime.Identity, error) {
	return nil, nil
}

func (p pr4314RepoProvider) GetComponentVersionRepository(_ context.Context, _ runtime.Typed, _ runtime.Typed) (repository.ComponentVersionRepository, error) {
	return p.repo, nil
}

type pr4314CVRepo struct {
	repository.ComponentVersionRepository
	addFn func(ctx context.Context, component, version string, res *descriptor.Resource, content blob.ReadOnlyBlob) (*descriptor.Resource, error)
}

func (r pr4314CVRepo) AddLocalResource(ctx context.Context, component, version string, res *descriptor.Resource, content blob.ReadOnlyBlob) (*descriptor.Resource, error) {
	return r.addFn(ctx, component, version, res, content)
}

type pr4314IdentityErrResourceRepo struct {
	repository.ResourceRepository
	identityErr   error
	downloadCalls int
}

func (r *pr4314IdentityErrResourceRepo) GetResourceCredentialConsumerIdentity(_ context.Context, _ *descriptor.Resource) (runtime.Identity, error) {
	return nil, r.identityErr
}

func (r *pr4314IdentityErrResourceRepo) DownloadResource(_ context.Context, _ *descriptor.Resource, _ runtime.Typed) (blob.ReadOnlyBlob, error) {
	r.downloadCalls++
	return nil, errors.New("unexpected DownloadResource call")
}

// TestReviewPR4314_F1_LowercaseGetVerbNotRepeatable verifies that if processResource
// classifies a lowercase "get" verb as streamable (repeatable), the resulting streamed
// blob actually supports HEAD metadata probing (Size) and repeated reads as required by
// TransferWgetTo{OCI,CTF}LocalBlob.
func TestReviewPR4314_F1_LowercaseGetVerbNotRepeatable(t *testing.T) {
	r := require.New(t)

	payload := []byte("hello world")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if req.Method == http.MethodHead {
			w.Header().Set("Content-Length", "11")
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)

	access := &wgetaccessv1.Wget{
		Type: runtime.NewVersionedType("Wget", wgetaccessv1.Version),
		URL:  srv.URL + "/artifact.bin",
		Verb: "get",
	}
	var rawAccess runtime.Raw
	r.NoError(runtime.NewScheme(runtime.WithAllowUnknown()).Convert(access, &rawAccess))

	res := descriptorv2.Resource{
		ElementMeta: descriptorv2.ElementMeta{
			ObjectMeta: descriptorv2.ObjectMeta{Name: "artifact", Version: "1.0.0"},
		},
		Type:     "blob",
		Relation: descriptorv2.ExternalRelation,
		Access:   &rawAccess,
	}
	val := &discoveryValue{
		Descriptor: &descriptor.Descriptor{
			Component: descriptor.Component{
				ComponentMeta: descriptor.ComponentMeta{
					ObjectMeta: descriptor.ObjectMeta{Name: "ocm.software/comp", Version: "1.0.0"},
				},
			},
		},
	}
	target := &ctfrepo.Repository{Type: runtime.Type{Name: ctfrepo.Type, Version: "v1"}, FilePath: "./archive"}
	tgd := &transformv1alpha1.TransformationGraphDefinition{}
	ids := map[int]string{}

	fileExprs, err := processResource(t.Context(), res, access, "comp1", val, tgd, target, ids, 0)
	r.NoError(err)

	// If processResource chose the buffered DownloadWgetResource path, non-repeatable
	// handling is not required and the test passes.
	if len(fileExprs) > 0 {
		return
	}

	// Otherwise it chose the fused streaming path, so the blob handed to AddLocalResource
	// must actually be repeatable (support HEAD size probing and a second read).
	trScheme := runtime.NewScheme()
	trScheme.MustRegisterScheme(uploadv1alpha1.Scheme)

	var gotSize int64
	var secondReadErr error
	transformer := &TransferToLocalBlob{
		Scheme: trScheme,
		RepoProvider: pr4314RepoProvider{repo: pr4314CVRepo{
			addFn: func(_ context.Context, _ string, _ string, res *descriptor.Resource, content blob.ReadOnlyBlob) (*descriptor.Resource, error) {
				if sa, ok := content.(blob.SizeAware); ok {
					gotSize = sa.Size()
				}
				rc1, err := content.ReadCloser()
				if err != nil {
					return nil, err
				}
				_, _ = io.ReadAll(rc1)
				_ = rc1.Close()

				rc2, err := content.ReadCloser()
				if err != nil {
					secondReadErr = err
				} else {
					_, secondReadErr = io.ReadAll(rc2)
					_ = rc2.Close()
				}
				return res, nil
			},
		}},
		ResourceRepository: wgetrepo.NewResourceRepository(wgetrepo.WithHTTPClient(srv.Client())),
	}

	step := &uploadv1alpha1.TransferWgetToCTFLocalBlob{
		Type: uploadv1alpha1.TransferWgetToCTFLocalBlobV1alpha1,
		Spec: &uploadv1alpha1.TransferWgetToCTFLocalBlobSpec{
			Access:         *access,
			Repository:     *target,
			Component:      "ocm.software/comp",
			Version:        "1.0.0",
			TargetResource: &res,
		},
	}
	_, err = transformer.Transform(t.Context(), step)
	r.NoError(err)
	r.Equal(int64(len(payload)), gotSize, "streamed wget blob with verb %q should probe size via HEAD", access.Verb)
	r.NoError(secondReadErr, "streamed wget blob with verb %q must be readable more than once", access.Verb)
}

// TestReviewPR4314_F2_ConsumerIdentityErrorNotSwallowed verifies that TransferToLocalBlob
// propagates errors from GetResourceCredentialConsumerIdentity instead of silently
// continuing with nil credentials (matching DownloadWgetResource and DownloadS3Resource).
func TestReviewPR4314_F2_ConsumerIdentityErrorNotSwallowed(t *testing.T) {
	r := require.New(t)

	trScheme := runtime.NewScheme()
	trScheme.MustRegisterScheme(uploadv1alpha1.Scheme)

	wantErr := errors.New("consumer identity resolution failed")
	resRepo := &pr4314IdentityErrResourceRepo{identityErr: wantErr}

	transformer := &TransferToLocalBlob{
		Scheme: trScheme,
		RepoProvider: pr4314RepoProvider{repo: pr4314CVRepo{
			addFn: func(_ context.Context, _ string, _ string, res *descriptor.Resource, _ blob.ReadOnlyBlob) (*descriptor.Resource, error) {
				return res, nil
			},
		}},
		ResourceRepository: resRepo,
		CredentialProvider: pr4314CredResolver{},
	}

	targetRes := &descriptorv2.Resource{
		ElementMeta: descriptorv2.ElementMeta{
			ObjectMeta: descriptorv2.ObjectMeta{Name: "data", Version: "1.0.0"},
		},
	}
	step := &uploadv1alpha1.TransferWgetToCTFLocalBlob{
		Type: uploadv1alpha1.TransferWgetToCTFLocalBlobV1alpha1,
		Spec: &uploadv1alpha1.TransferWgetToCTFLocalBlobSpec{
			Access: wgetaccessv1.Wget{
				Type: runtime.NewVersionedType("Wget", wgetaccessv1.Version),
				URL:  "https://example.com/artifact.bin",
			},
			Repository:     ctfrepo.Repository{Type: runtime.Type{Name: ctfrepo.Type, Version: "v1"}, FilePath: "./archive"},
			Component:      "ocm.software/comp",
			Version:        "1.0.0",
			TargetResource: targetRes,
		},
	}

	_, err := transformer.Transform(t.Context(), step)
	r.ErrorIs(err, wantErr, "TransferToLocalBlob must return consumer identity errors instead of swallowing them")
	r.Zero(resRepo.downloadCalls, "DownloadResource must not be called unauthenticated after consumer identity resolution fails")
}
