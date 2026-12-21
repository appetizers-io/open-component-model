package setup_test

import (
	"log/slog"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/cli/internal/plugin/builtin"
	filesystemv1alpha1 "ocm.software/open-component-model/bindings/go/configuration/filesystem/v1alpha1/spec"
	"ocm.software/open-component-model/bindings/go/credentials"
	credconfigruntime "ocm.software/open-component-model/bindings/go/credentials/spec/config/runtime"
	helmcredsv1 "ocm.software/open-component-model/bindings/go/helm/spec/credentials/v1"
	helmidentityv1 "ocm.software/open-component-model/bindings/go/helm/spec/identity/v1"
	httpv1alpha1 "ocm.software/open-component-model/bindings/go/http/spec/config/v1alpha1"
	ocicredsv1 "ocm.software/open-component-model/bindings/go/oci/spec/credentials/v1"
	credidentityv1 "ocm.software/open-component-model/bindings/go/oci/spec/identity/v1"
	"ocm.software/open-component-model/bindings/go/plugin/manager"
	"ocm.software/open-component-model/bindings/go/runtime"
)

// TestReviewPR4650_F1_MultipleTypedCredentialsOnOneConsumer verifies that a consumer
// configured with two valid registered typed credentials (e.g., two OCICredentials/v1
// entries) does not fail credential graph construction with "no credential plugin
// registered for type OCICredentials/v1" and does not prevent unrelated consumers from
// resolving credentials.
func TestReviewPR4650_F1_MultipleTypedCredentialsOnOneConsumer(t *testing.T) {
	r := require.New(t)
	ctx := t.Context()

	pm := manager.NewPluginManager(ctx)
	r.NoError(builtin.Register(pm, &filesystemv1alpha1.Config{}, &httpv1alpha1.Config{}, nil, nil, slog.Default()))

	ociType := runtime.NewVersionedType(ocicredsv1.OCICredentialsType, ocicredsv1.Version)
	helmType := runtime.NewVersionedType(helmcredsv1.HelmHTTPCredentialsType, helmcredsv1.Version)

	ociIdentity := runtime.Identity{
		"type":     credidentityv1.Type.String(),
		"hostname": "ghcr.io",
	}
	helmIdentity := runtime.Identity{
		"type":     helmidentityv1.VersionedType.String(),
		"hostname": "charts.example.com",
	}

	cfg := &credconfigruntime.Config{
		Consumers: []credconfigruntime.Consumer{
			{
				Identities: []runtime.Identity{ociIdentity},
				Credentials: []runtime.Typed{
					&runtime.Raw{
						Type: ociType,
						Data: []byte(`{"type":"OCICredentials/v1","username":"user1","password":"pass1"}`),
					},
					&runtime.Raw{
						Type: ociType,
						Data: []byte(`{"type":"OCICredentials/v1","username":"user2","password":"pass2"}`),
					},
				},
			},
			{
				Identities: []runtime.Identity{helmIdentity},
				Credentials: []runtime.Typed{
					&runtime.Raw{
						Type: helmType,
						Data: []byte(`{"type":"HelmHTTPCredentials/v1","username":"helmuser","password":"helmpass"}`),
					},
				},
			},
		},
	}

	graph, err := credentials.ToGraph(ctx, cfg, credentials.Options{
		RepositoryPluginProvider:       pm.CredentialRepositoryRegistry,
		CredentialPluginProvider:       pm.CredentialPluginRegistry,
		CredentialRepositoryTypeScheme: pm.CredentialRepositoryRegistry.RepositoryScheme(),
		CredentialTypeSchemeProvider:   pm.CredentialTypeRegistry,
		ConsumerIdentityTypeScheme:     pm.CredentialTypeRegistry.GetConsumerIdentityTypeScheme(),
	})
	r.NoError(err, "graph build must not fail with a missing credential plugin error for a valid registered direct credential type")

	resolvedOCI, err := graph.Resolve(ctx, ociIdentity)
	r.NoError(err)
	ociCreds, ok := resolvedOCI.(*ocicredsv1.OCICredentials)
	r.True(ok, "expected *OCICredentials, got %T", resolvedOCI)
	r.Equal("user1", ociCreds.Username)

	resolvedHelm, err := graph.Resolve(ctx, helmIdentity)
	r.NoError(err)
	helmCreds, ok := resolvedHelm.(*helmcredsv1.HelmHTTPCredentials)
	r.True(ok, "expected *HelmHTTPCredentials, got %T", resolvedHelm)
	r.Equal("helmuser", helmCreds.Username)
}
