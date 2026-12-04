package ocm_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/community/ocm-lock/internal/ocm"
)

const (
	fakeModeEnv = "OCM_LOCK_FAKE_OCM"
	pinned      = "CommonTransportFormat/v1::./approved//acme.org/web-deps:1.0.0@sha256:ef3b"
)

// TestMain lets the test binary stand in for the ocm CLI: when fakeModeEnv is
// set, it answers the ocm call in os.Args instead of running tests.
func TestMain(m *testing.M) {
	if mode := os.Getenv(fakeModeEnv); mode != "" {
		os.Exit(fakeOCM(mode, os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeOCM(mode string, args []string) int {
	switch {
	case args[0] == "verify" && mode == "verify-fails":
		fmt.Fprintln(os.Stderr, `{"level":"ERROR","msg":"SIGNATURE VERIFICATION FAILED"}`)
		return 1
	case args[0] == "verify" && mode == "unpinned":
		fmt.Fprintln(os.Stderr, `{"level":"INFO","msg":"SIGNATURE VERIFICATION SUCCESSFUL"}`)
		return 0
	case args[0] == "verify":
		fmt.Fprintln(os.Stderr, `{"level":"INFO","msg":"verifying signature","name":"security"}`)
		fmt.Fprintln(os.Stderr, `{"level":"WARN","msg":"no verifier configured, using default Sigstore verifier that accepts ANY signer identity and issuer"}`)
		fmt.Fprintf(os.Stderr, `{"level":"INFO","msg":"SIGNATURE VERIFICATION SUCCESSFUL","reference":%q}`+"\n", pinned)
		return 0
	case args[0] == "get" && args[2] == pinned && strings.Contains(strings.Join(args, " "), "--config ocmconfig.yaml"):
		fmt.Fprintln(os.Stdout, `[{"component": {"name": "acme.org/web-deps", "version": "1.0.0", "resources": [
			{"name": "a", "digest": {"hashAlgorithm": "SHA-512", "normalisationAlgorithm": "genericBlobDigest/v1", "value": "AA11"}},
			{"name": "b", "digest": {"hashAlgorithm": "sha512", "normalisationAlgorithm": "genericBlobDigest/v1", "value": "sha512:bb22"}},
			{"name": "c", "digest": {"hashAlgorithm": "SHA-256", "normalisationAlgorithm": "genericBlobDigest/v1", "value": "cc33"}},
			{"name": "d", "digest": {"hashAlgorithm": "SHA-512", "normalisationAlgorithm": "ociArtifactDigest/v1", "value": "dd44"}},
			{"name": "e"}
		]}}]`)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unexpected call: %v\n", args)
		return 3
	}
}

func TestVerifiedDescriptor(t *testing.T) {
	tests := []struct {
		name    string
		mode    string
		want    map[string]struct{}
		wantErr string
	}{
		{
			name: "reads the descriptor by the pinned reference",
			mode: "ok",
			want: map[string]struct{}{"aa11": {}, "bb22": {}},
		},
		{
			name:    "a failed verification stops before reading",
			mode:    "verify-fails",
			wantErr: "SIGNATURE VERIFICATION FAILED",
		},
		{
			name:    "a verification without pinned reference is rejected",
			mode:    "unpinned",
			wantErr: "did not report a pinned reference",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := require.New(t)
			var log strings.Builder
			cli := &ocm.CLI{Binary: os.Args[0], Configs: []string{"ocmconfig.yaml"}, Env: []string{fakeModeEnv + "=" + tt.mode}, Log: &log}
			desc, err := cli.VerifiedDescriptor(t.Context(), "./approved//acme.org/web-deps:1.0.0", "security")
			if tt.wantErr != "" {
				r.ErrorContains(err, tt.wantErr)
				return
			}
			r.NoError(err)
			r.Equal("acme.org/web-deps", desc.Component.Name)
			r.Equal(tt.want, desc.SHA512Digests(), "only SHA-512 digests over the plain bytes approve a tarball")
			r.Contains(log.String(), "ocm: WARN no verifier configured", "ocm warnings must reach the user on success")
			r.NotContains(log.String(), "verifying signature", "plain progress messages stay quiet")
		})
	}
}

func TestPinnedReference(t *testing.T) {
	r := require.New(t)
	got, err := ocm.PinnedReference("./catalog", ocm.ComponentReference{
		Name: "left-pad", ComponentName: "acme.org/npm/left-pad", Version: "1.3.0",
		Digest: &ocm.Digest{HashAlgorithm: "SHA-256", NormalisationAlgorithm: "jsonNormalisation/v4alpha3", Value: "3e1e"},
	})
	r.NoError(err)
	r.Equal("./catalog//acme.org/npm/left-pad:1.3.0@jsonNormalisation.v4alpha3+sha256:3e1e", got)

	_, err = ocm.PinnedReference("./catalog", ocm.ComponentReference{Name: "left-pad", ComponentName: "acme.org/npm/left-pad", Version: "1.3.0"})
	r.ErrorContains(err, "has no digest")
}

func TestSignedLabel(t *testing.T) {
	r := require.New(t)
	desc := &ocm.Descriptor{}
	desc.Component.Labels = []ocm.Label{
		{Name: "signed", Value: []byte(`"yes"`), Signing: true},
		{Name: "unsigned", Value: []byte(`"no"`)},
	}
	var value string
	r.NoError(desc.SignedLabel("signed", &value))
	r.Equal("yes", value)
	r.ErrorContains(desc.SignedLabel("unsigned", &value), "not covered by the signature")
	r.ErrorContains(desc.SignedLabel("missing", &value), "has no label")
}
