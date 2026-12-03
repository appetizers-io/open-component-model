package repository

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"ocm.software/open-component-model/bindings/go/blob"
	checksumhttpv1alpha1 "ocm.software/open-component-model/bindings/go/configuration/checksum/http/v1alpha1/spec"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	ocmhttp "ocm.software/open-component-model/bindings/go/http"
	"ocm.software/open-component-model/bindings/go/repository"
	"ocm.software/open-component-model/bindings/go/repository/integrity"
	"ocm.software/open-component-model/bindings/go/runtime"
	"ocm.software/open-component-model/bindings/go/wget/checksum"
	"ocm.software/open-component-model/bindings/go/wget/checksum/httpverify"
	"ocm.software/open-component-model/bindings/go/wget/internal/download"
	accessspec "ocm.software/open-component-model/bindings/go/wget/spec/access"
	v1 "ocm.software/open-component-model/bindings/go/wget/spec/access/v1"
	wgetcreds "ocm.software/open-component-model/bindings/go/wget/spec/credentials"
	wgetidentity "ocm.software/open-component-model/bindings/go/wget/spec/identity"
	identityv1 "ocm.software/open-component-model/bindings/go/wget/spec/identity/v1"
)

const (
	// genericBlobDigestV1 is the normalisation algorithm for a plain
	// downloaded blob.
	genericBlobDigestV1 = "genericBlobDigest/v1"
)

var _ repository.ResourceRepository = (*ResourceRepository)(nil)

// ResourceRepository implements repository.ResourceRepository for wget access
// types.
type ResourceRepository struct {
	client          *http.Client
	maxDownloadSize int64
	// checksumConfig steers the digest processor's [checksumhttpv1alpha1.ChecksumMode].
	// Nil means "compute from stream without external verification".
	checksumConfig *checksumhttpv1alpha1.Config
}

// NewResourceRepository builds a wget resource repository.
func NewResourceRepository(opts ...Option) *ResourceRepository {
	options := &Options{}
	for _, opt := range opts {
		opt(options)
	}
	client := options.Client
	if client == nil {
		client = ocmhttp.New()
	}
	var maxSize int64
	if options.MaxDownloadSize != nil {
		maxSize = *options.MaxDownloadSize
	} else {
		maxSize = DefaultMaxDownloadSize
	}
	return &ResourceRepository{
		client:          client,
		maxDownloadSize: maxSize,
		checksumConfig:  options.ChecksumConfig,
	}
}

func (r *ResourceRepository) GetResourceRepositoryScheme() *runtime.Scheme {
	return accessspec.Scheme
}

func (r *ResourceRepository) GetResourceCredentialConsumerIdentity(ctx context.Context, resource *descriptor.Resource) (runtime.Identity, error) {
	if resource == nil {
		return nil, fmt.Errorf("resource is required")
	}
	if resource.Access == nil {
		return nil, fmt.Errorf("resource access is required")
	}

	wget := v1.Wget{}
	if err := r.GetResourceRepositoryScheme().Convert(resource.Access, &wget); err != nil {
		return nil, fmt.Errorf("error converting resource access spec: %w", err)
	}

	if wget.URL == "" {
		return nil, fmt.Errorf("url is required")
	}

	identity, err := identityv1.IdentityFromURL(wget.URL)
	if err != nil {
		return nil, fmt.Errorf("error parsing wget URL to identity: %w", err)
	}

	return identity, nil
}

// DownloadResource returns a blob streaming the resource and enforces the
// configured checksum policy over the transferred bytes. This is the by-value
// transfer path (access → local blob), so it re-runs the source-side
// verification rules: under Require the advertised checksum must verify (and
// must exist), under Prefer it verifies when advertised, and Skip performs no
// verification. No request is sent here: Require with nothing advertised fails
// the blob's reader before the body is read, and a checksum mismatch fails it at
// the end of the body (its last Read and its Close).
func (r *ResourceRepository) DownloadResource(ctx context.Context, resource *descriptor.Resource, credentials runtime.Typed) (blob.ReadOnlyBlob, error) {
	if resource == nil {
		return nil, fmt.Errorf("resource is required")
	}
	url := policyURL(resource)
	policy, hasPolicy := httpverify.PolicyForMode(r.checksumConfig.ModeForURL(url))

	var extra []download.Option
	if hasPolicy {
		extra = append(extra,
			download.WithHeaderCheck(func(header http.Header) error {
				if _, _, err := checksum.Expect(ctx, policy, checksum.Input{URL: url, Headers: header}, nil); err != nil {
					return fmt.Errorf("checksum verification failed for wget access %q: %w", url, err)
				}
				return nil
			}),
			download.WithDigestAlgorithms(httpverify.DigestAlgorithms(policy)...),
			download.WithVerifier(func(header http.Header, computed download.Computed) error {
				if err := httpverify.Verify(ctx, url, policy, header, computed); err != nil {
					return fmt.Errorf("checksum verification failed for wget access %q: %w", url, err)
				}
				return nil
			}),
		)
	}
	b, _, err := r.download(ctx, resource, credentials, extra...)
	if err != nil {
		return nil, err
	}
	// The body streams, so the content is bound to the resource digest when it is read.
	verified, err := integrity.Verify(ctx, resource.Digest, b,
		integrity.WithLogAttrs(slog.Any("resource", resource.ToIdentity())))
	if err != nil {
		return nil, fmt.Errorf("resource %q from %q: %w", resource.Name, url, err)
	}
	return verified, nil
}

// download prepares the resource download and returns the streaming blob plus
// the decoded access spec. Extra options are appended after the repository
// defaults so callers can check and verify the stream via
// [download.WithHeaderCheck], [download.WithDigestAlgorithms] and
// [download.WithVerifier].
func (r *ResourceRepository) download(ctx context.Context, resource *descriptor.Resource, credentials runtime.Typed, extra ...download.Option) (*download.Blob, *v1.Wget, error) {
	if resource == nil {
		return nil, nil, fmt.Errorf("resource is required")
	}
	if resource.Access == nil {
		return nil, nil, fmt.Errorf("resource access is required")
	}

	wget := &v1.Wget{}
	if err := accessspec.Scheme.Convert(resource.Access, wget); err != nil {
		return nil, nil, fmt.Errorf("error converting resource access spec: %w", err)
	}

	opts := append([]download.Option{
		download.WithClient(r.client),
		download.WithMaxDownloadSize(r.maxDownloadSize),
		download.WithCredentials(credentials),
	}, extra...)

	b, err := download.Download(ctx, download.Request{
		URL:        wget.URL,
		MediaType:  wget.MediaType,
		Header:     wget.Header,
		Verb:       wget.Verb,
		Body:       wget.Body,
		NoRedirect: wget.NoRedirect,
	}, opts...)
	if err != nil {
		return nil, nil, err
	}
	return b, wget, nil
}

// UploadResource is not supported for wget access types.
func (r *ResourceRepository) UploadResource(ctx context.Context, res *descriptor.Resource, content blob.ReadOnlyBlob, credentials runtime.Typed) (*descriptor.Resource, error) {
	return nil, fmt.Errorf("upload is not supported for wget access type")
}

// GetResourceDigestProcessorCredentialConsumerIdentity reuses the download
// identity so credentials apply to both paths.
func (r *ResourceRepository) GetResourceDigestProcessorCredentialConsumerIdentity(ctx context.Context, resource *descriptor.Resource) (runtime.Identity, error) {
	return r.GetResourceCredentialConsumerIdentity(ctx, resource)
}

// ProcessResourceDigest establishes a wget access resource's digest, either by
// pinning from source-advertised response headers via a single HEAD (Require,
// Prefer) or by downloading and hashing (Skip, or Prefer with nothing
// advertised). A pinned Digest must agree with whichever authority was used.
// Downloaded bytes are hashed with SHA-256, or with SHA-512 when the pinned
// Digest uses it, so a digest pinned from an ecosystem that records SHA-512
// (npm lockfile integrity) can be verified without switching algorithms.
func (r *ResourceRepository) ProcessResourceDigest(ctx context.Context, resource *descriptor.Resource, credentials runtime.Typed) (*descriptor.Resource, error) {
	url := policyURL(resource)
	mode := r.checksumConfig.ModeForURL(url)

	algorithm := checksum.StorageAlgorithm
	if resource.Digest != nil {
		pinned, ok := checksum.ByOCMName(resource.Digest.HashAlgorithm)
		if !ok || (pinned.Hash != checksum.SHA256.Hash && pinned.Hash != checksum.SHA512.Hash) {
			return nil, fmt.Errorf("unsupported hash algorithm: expected %s or %s, got %s", checksum.SHA256.OCMName, checksum.SHA512.OCMName, resource.Digest.HashAlgorithm)
		}
		algorithm = pinned
	}

	switch mode {
	case checksumhttpv1alpha1.ChecksumModeRequire, checksumhttpv1alpha1.ChecksumModePrefer:
		policy := checksum.Policy{Sources: checksum.BuiltinSources(), OnMissing: checksum.Compute}
		if mode == checksumhttpv1alpha1.ChecksumModeRequire {
			policy.OnMissing = checksum.Fail
		}
		result, done, err := r.processDigestViaPeek(ctx, resource, credentials, policy, algorithm)
		if err != nil {
			return nil, err
		}
		if done {
			return result, nil
		}
		slog.DebugContext(ctx, "wget: no source-advertised checksum; downloading and hashing", "url", url, "algorithm", algorithm.OCMName)
	case checksumhttpv1alpha1.ChecksumModeSkip:
		// Never consult source checksums; always download and hash.
	}

	// Download-and-hash path (Skip, or Prefer that found nothing advertised).
	data, wget, err := r.download(ctx, resource, credentials)
	if err != nil {
		return nil, fmt.Errorf("error downloading resource for digest processing: %w", err)
	}

	rc, err := data.ReadCloser()
	if err != nil {
		return nil, fmt.Errorf("error reading resource for digest processing: %w", err)
	}
	h := algorithm.New()
	_, copyErr := blob.CopyReader(h, rc)
	if err := errors.Join(copyErr, rc.Close()); err != nil {
		return nil, fmt.Errorf("error reading resource for digest processing: %w", err)
	}
	sum := hex.EncodeToString(h.Sum(nil))

	resource = resource.DeepCopy()
	if resource.Digest == nil {
		resource.Digest = &descriptor.Digest{
			HashAlgorithm:          algorithm.OCMName,
			NormalisationAlgorithm: genericBlobDigestV1,
			Value:                  sum,
		}
		slog.DebugContext(ctx, "wget: digest recorded from downloaded bytes", "url", wget.URL, "value", sum)
		return resource, nil
	}

	if resource.Digest.NormalisationAlgorithm != genericBlobDigestV1 {
		return nil, fmt.Errorf("unsupported normalisation algorithm: expected %s, got %s", genericBlobDigestV1, resource.Digest.NormalisationAlgorithm)
	}
	if !strings.EqualFold(pinnedHex(resource.Digest.Value), sum) {
		return nil, fmt.Errorf("digest mismatch: expected %s, got %s", resource.Digest.Value, sum)
	}
	slog.DebugContext(ctx, "wget: pinned digest matches downloaded bytes", "url", wget.URL, "value", sum)

	return resource, nil
}

func (r *ResourceRepository) GetCredentialTypeScheme() *runtime.Scheme {
	return wgetcreds.Scheme
}

// GetConsumerIdentityTypeScheme returns the scheme with the consumer identity types the
// wget resource repository resolves credentials for, including the HTTP aliases.
func (r *ResourceRepository) GetConsumerIdentityTypeScheme() *runtime.Scheme {
	return wgetidentity.Scheme
}

// processDigestViaPeek runs the no-download fast path. done=true means the
// digest is established; done=false signals "fall back to download".
func (r *ResourceRepository) processDigestViaPeek(
	ctx context.Context,
	resource *descriptor.Resource,
	credentials runtime.Typed,
	policy checksum.Policy,
	algorithm checksum.Algorithm,
) (*descriptor.Resource, bool, error) {
	url := policyURL(resource)
	// The access-side pin becomes the resource digest, which OCM/OCI storage
	// and signing accept only as SHA-256 or SHA-512. A source advertising only
	// a weaker algorithm (MD5, SHA-1) is treated as "not advertised", so Require
	// fails and Prefer falls through to download-and-hash — a weak algorithm
	// never leaks into the descriptor. SHA-256 wins when both offered. A pinned
	// digest only accepts its own algorithm, so a source advertising SHA-256 does
	// not make a SHA-512 pin fail before the download could have verified it.
	prefer := []checksum.Algorithm{checksum.SHA256, checksum.SHA512}
	if resource.Digest != nil {
		prefer = []checksum.Algorithm{algorithm}
	}
	slog.DebugContext(ctx, "wget: peeking source-advertised checksum", "url", url, "prefer", algorithmNames(prefer))

	// HEAD must mirror the download's inputs and redirect policy so it probes
	// the same bytes and never forwards credentials across a redirect.
	wget := v1.Wget{}
	if err := accessspec.Scheme.Convert(resource.Access, &wget); err != nil {
		return nil, false, fmt.Errorf("error converting resource access spec: %w", err)
	}
	exp, ok, err := httpverify.Peek(ctx, r.client, credentials, httpverify.PeekRequest{
		URL:        wget.URL,
		Header:     wget.Header,
		Body:       wget.Body,
		NoRedirect: wget.NoRedirect,
	}, policy, prefer)
	if err != nil {
		return nil, false, fmt.Errorf("checksum peek failed for wget access %q: %w", url, err)
	}
	if !ok {
		if policy.OnMissing == checksum.Fail {
			return nil, false, fmt.Errorf("no advertised checksum for wget access %q and onMissing is %q", url, policy.OnMissing)
		}
		return nil, false, nil
	}
	slog.DebugContext(ctx, "wget: source advertised digest",
		"url", url, "algorithm", exp.Algorithm.OCMName, "value", exp.Value)

	out := resource.DeepCopy()
	if out.Digest != nil {
		if !strings.EqualFold(out.Digest.HashAlgorithm, exp.Algorithm.OCMName) {
			return nil, false, fmt.Errorf("pinned digest algorithm %q does not match the source-advertised algorithm %q", out.Digest.HashAlgorithm, exp.Algorithm.OCMName)
		}
		if out.Digest.NormalisationAlgorithm != "" && out.Digest.NormalisationAlgorithm != genericBlobDigestV1 {
			return nil, false, fmt.Errorf("unsupported normalisation algorithm: expected %s, got %s", genericBlobDigestV1, out.Digest.NormalisationAlgorithm)
		}
		if !strings.EqualFold(pinnedHex(out.Digest.Value), exp.Value) {
			return nil, false, fmt.Errorf("pinned digest %s does not match source-advertised %s digest %s", out.Digest.Value, exp.Algorithm.OCMName, exp.Value)
		}
	}
	out.Digest = &descriptor.Digest{
		HashAlgorithm:          exp.Algorithm.OCMName,
		NormalisationAlgorithm: genericBlobDigestV1,
		Value:                  exp.Value,
	}
	slog.DebugContext(ctx, "wget: digest pinned from source-advertised checksum", "url", url, "algorithm", exp.Algorithm.OCMName, "value", exp.Value)
	return out, true, nil
}

// pinnedHex returns the hex value of a pinned digest, which may be bare hex or
// in go-digest form ("sha256:<hex>").
func pinnedHex(value string) string {
	if _, encoded, ok := strings.Cut(value, ":"); ok {
		return encoded
	}
	return value
}

func algorithmNames(algorithms []checksum.Algorithm) []string {
	names := make([]string, 0, len(algorithms))
	for _, a := range algorithms {
		names = append(names, a.OCMName)
	}
	return names
}

// policyURL returns the URL used for wget-config host matching, or "" for a
// missing or non-wget access.
func policyURL(resource *descriptor.Resource) string {
	if resource == nil || resource.Access == nil {
		return ""
	}
	wget := v1.Wget{}
	if err := accessspec.Scheme.Convert(resource.Access, &wget); err != nil {
		return ""
	}
	return wget.URL
}
