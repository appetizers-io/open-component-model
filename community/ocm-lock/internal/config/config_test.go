package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/community/ocm-lock/internal/config"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestLoad_Rejects(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "no registry", content: `{"approvers": {"publicKey": "pub.pem"}}`, wantErr: `"registry" is required`},
		{name: "no approver", content: `{"registry": "ghcr.io/acme/approved"}`, wantErr: "set exactly one of"},
		{name: "two approvers", content: `{"registry": "ghcr.io/acme/approved", "approvers": {"publicKey": "pub.pem", "githubWorkflow": "acme/a/.github/workflows/a.yml"}}`, wantErr: "set exactly one of"},
		{name: "incomplete sigstore identity", content: `{"registry": "ghcr.io/acme/approved", "approvers": {"sigstore": {"issuer": "https://accounts.google.com"}}}`, wantErr: "needs both issuer and identity"},
		{name: "workflow without repository", content: `{"registry": "ghcr.io/acme/approved", "approvers": {"githubWorkflow": "approve.yml"}}`, wantErr: "must be"},
		{name: "unknown field", content: `{"registry": "ghcr.io/acme/approved", "approver": {"publicKey": "pub.pem"}}`, wantErr: "unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := require.New(t)
			_, err := config.Load(write(t, t.TempDir(), config.FileName, tt.content))
			r.ErrorContains(err, tt.wantErr)
		})
	}
}

func TestComponentName(t *testing.T) {
	r := require.New(t)
	dir := t.TempDir()
	write(t, dir, "package.json", `{"name": "@acme/Web.App"}`)

	cfg, err := config.Load(write(t, dir, config.FileName, `{"registry": "ghcr.io/acme/approved", "approvers": {"publicKey": "pub.pem"}}`))
	r.NoError(err)
	name, err := cfg.ComponentName()
	r.NoError(err)
	r.Equal("ghcr.io/acme/approved/acme/web-app", name)

	cfg, err = config.Load(write(t, dir, config.FileName, `{"registry": "./approved", "approvers": {"publicKey": "pub.pem"}}`))
	r.NoError(err)
	_, err = cfg.ComponentName()
	r.ErrorContains(err, `set "component"`)
}

func TestOCMConfig(t *testing.T) {
	dir := t.TempDir()
	dockerConfig := `{"type": "credentials.config.ocm.software", "repositories": [{"repository": {"type": "DockerConfig/v1", "dockerConfigFile": "~/.docker/config.json"}}]`
	tests := []struct {
		name      string
		approvers string
		signing   *config.Signing
		want      string
		wantErr   string
	}{
		{
			name:      "github workflow verifies the workflow identity on main",
			approvers: `{"githubWorkflow": "acme/approvals/.github/workflows/approve.yml"}`,
			want: `{"type": "generic.config.ocm.software/v1", "configurations": [
				{"type": "signing.config.ocm.software/v1alpha1", "signature": "ocm-lock", "verifier": {
					"type": "SigstoreVerificationConfiguration/v1alpha1",
					"certificateOIDCIssuer": "https://token.actions.githubusercontent.com",
					"certificateIdentity": "https://github.com/acme/approvals/.github/workflows/approve.yml@refs/heads/main"}},
				` + dockerConfig + `}]}`,
		},
		{
			name:      "github workflow signs keyless with the ambient token",
			approvers: `{"githubWorkflow": "acme/approvals/.github/workflows/approve.yml", "ref": "refs/tags/v1"}`,
			signing:   &config.Signing{},
			want: `{"type": "generic.config.ocm.software/v1", "configurations": [
				{"type": "signing.config.ocm.software/v1alpha1", "signature": "ocm-lock",
					"signer": {"type": "SigstoreSigningConfiguration/v1alpha1"},
					"verifier": {
						"type": "SigstoreVerificationConfiguration/v1alpha1",
						"certificateOIDCIssuer": "https://token.actions.githubusercontent.com",
						"certificateIdentity": "https://github.com/acme/approvals/.github/workflows/approve.yml@refs/tags/v1"}},
				` + dockerConfig + `}]}`,
		},
		{
			name:      "a person signs through the interactive OIDC flow",
			approvers: `{"sigstore": {"issuer": "https://accounts.google.com", "identity": "sec@acme.org"}}`,
			signing:   &config.Signing{},
			want: `{"type": "generic.config.ocm.software/v1", "configurations": [
				{"type": "signing.config.ocm.software/v1alpha1", "signature": "ocm-lock",
					"signer": {"type": "SigstoreSigningConfiguration/v1alpha1"},
					"verifier": {
						"type": "SigstoreVerificationConfiguration/v1alpha1",
						"certificateOIDCIssuer": "https://accounts.google.com",
						"certificateIdentity": "sec@acme.org"}},
				{"type": "credentials.config.ocm.software",
					"repositories": [{"repository": {"type": "DockerConfig/v1", "dockerConfigFile": "~/.docker/config.json"}}],
					"consumers": [{"identity": {"type": "SigstoreSigner/v1alpha1", "signature": "ocm-lock"},
						"credentials": [{"type": "OIDCIdentityTokenProvider/v1alpha1"}]}]}]}`,
		},
		{
			name:      "public key verifies with the key relative to the configuration",
			approvers: `{"publicKey": "keys/pub.pem"}`,
			want: `{"type": "generic.config.ocm.software/v1", "configurations": [
				{"type": "signing.config.ocm.software/v1alpha1", "signature": "ocm-lock", "verifier": {"type": "RSASigningConfiguration/v1alpha1"}},
				{"type": "credentials.config.ocm.software",
					"repositories": [{"repository": {"type": "DockerConfig/v1", "dockerConfigFile": "~/.docker/config.json"}}],
					"consumers": [{"identity": {"type": "RSA/v1alpha1", "algorithm": "RSASSA-PSS", "signature": "ocm-lock"},
						"credentials": [{"type": "RSACredentials/v1", "publicKeyPEMFile": "` + filepath.Join(dir, "keys", "pub.pem") + `"}]}]}]}`,
		},
		{
			name:      "public key approval needs the private key",
			approvers: `{"publicKey": "keys/pub.pem"}`,
			signing:   &config.Signing{},
			wantErr:   "needs the private key",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := require.New(t)
			cfg, err := config.Load(write(t, dir, config.FileName, `{"registry": "ghcr.io/acme/approved", "approvers": `+tt.approvers+`}`))
			r.NoError(err)
			got, err := cfg.OCMConfig(tt.signing)
			if tt.wantErr != "" {
				r.ErrorContains(err, tt.wantErr)
				return
			}
			r.NoError(err)
			r.JSONEq(tt.want, string(got))
		})
	}
}
