package conformance

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	ocmv1HelmComponentName = "ocm.software/ocmv1-compat-signed-helm"
	helmChartMediaType     = "application/vnd.cncf.helm.chart.content.v1.tar+gzip"
)

// Test_Integration_OCMv1SignedHelmChartCopy copies a v1-signed component version whose Helm
// chart comes from an HTTP chart repository by value, with OCM v1 and with OCM v2, and checks
// that the v2 copy keeps the signed digest, matches the v1 copy and still verifies.
func Test_Integration_OCMv1SignedHelmChartCopy(t *testing.T) {
	r := require.New(t)

	v1Config := newCompatibilityConfig(t)
	chart, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "..", "bindings", "go", "helm", "testdata", "provenance", "mychart-0.1.0.tgz"))
	r.NoError(err)
	chartHash := sha256.Sum256(chart)
	chartDigest := hex.EncodeToString(chartHash[:])
	repository := serveHelmChartRepository(t, chart, chartDigest)

	sourcePath, publicKey := prepareOCMv1SignedHelmCTF(t, v1Config, repository)
	configPath := filepath.Join(t.TempDir(), "ocmconfig.yaml")
	r.NoError(os.WriteFile(configPath, fmt.Appendf(nil, `type: generic.config.ocm.software/v1
configurations:
- type: credentials.config.ocm.software
  consumers:
  - identity:
      type: RSA/v1alpha1
      algorithm: RSASSA-PKCS1-V1_5
      signature: default
    credentials:
    - type: Credentials/v1
      properties:
        public_key_pem_file: %q
- type: http.config.ocm.software/v1alpha1
  plainHTTP: true
`, publicKey), 0o600))

	cv := "//" + ocmv1HelmComponentName + ":" + ocmv1Version
	source := readCompatDescriptor(t, configPath, "ctf::"+sourcePath+cv)
	r.Len(source.Component.Resources, 1)
	r.Equal("helm", source.Component.Resources[0].Access["type"])
	r.Equal(map[string]any{"hashAlgorithm": "SHA-256", "normalisationAlgorithm": "genericBlobDigest/v1", "value": chartDigest},
		source.Component.Resources[0].Digest)
	runOCMv2Command(t, configPath, "verify", "cv", "ctf::"+sourcePath+cv)

	v1CopyPath := filepath.Join(t.TempDir(), "v1-copy")
	runCompatibilityTool(t, os.Getenv("OCM_V1_BIN"), "--config", v1Config,
		"transfer", "cv", "--copy-resources", sourcePath+cv, "ctf+directory::"+v1CopyPath)
	v1Copy := readCompatDescriptor(t, configPath, "ctf::"+v1CopyPath+cv)

	previous := "ctf::" + sourcePath
	hops := t.TempDir()
	for _, hop := range []string{"first-hop", "second-hop"} {
		t.Run(hop, func(t *testing.T) {
			r := require.New(t)
			target := "ctf::" + filepath.Join(hops, hop)
			runOCMv2Command(t, configPath, "transfer", "cv", previous+cv, target, "--copy-resources")
			runOCMv2Command(t, configPath, "verify", "cv", target+cv)

			copied := readCompatDescriptor(t, configPath, target+cv)
			r.Equal(source.Signatures, copied.Signatures)
			resource := copied.Component.Resources[0]
			r.Equal(source.Component.Resources[0].Digest, resource.Digest, "the copy keeps the signed digest")
			r.Equal(helmChartMediaType, resource.Access["mediaType"])
			r.Equal(v1Copy.Component.Resources[0].Access["mediaType"], resource.Access["mediaType"], "OCM v1 copies the chart the same way")
			r.Equal(v1Copy.Component.Resources[0].Digest, resource.Digest)

			output := filepath.Join(t.TempDir(), "mychart.tgz")
			runOCMv2Command(t, configPath, "download", "resource", target+cv,
				"--identity", "name=mychart", "--output", output, "--extraction-policy", "disable")
			got, err := os.ReadFile(output)
			r.NoError(err)
			r.Equal(chart, got, "the copy holds the chart archive byte for byte")
			previous = target
		})
	}

	// A copy made by OCM v1 transfers on with OCM v2 and still verifies.
	v1CopyTarget := "ctf::" + filepath.Join(t.TempDir(), "from-v1-copy")
	runOCMv2Command(t, configPath, "transfer", "cv", "ctf::"+v1CopyPath+cv, v1CopyTarget, "--copy-resources")
	runOCMv2Command(t, configPath, "verify", "cv", v1CopyTarget+cv)
}

func serveHelmChartRepository(t *testing.T, chart []byte, digest string) string {
	t.Helper()
	index := fmt.Sprintf(`apiVersion: v1
entries:
  mychart:
  - apiVersion: v2
    name: mychart
    version: 0.1.0
    digest: %s
    urls:
    - mychart-0.1.0.tgz
`, digest)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/index.yaml":
			_, _ = w.Write([]byte(index))
		case "/mychart-0.1.0.tgz":
			_, _ = w.Write(chart)
		default:
			http.NotFound(w, req)
		}
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func prepareOCMv1SignedHelmCTF(t *testing.T, v1Config, repository string) (string, string) {
	t.Helper()
	r := require.New(t)

	workingDirectory := t.TempDir()
	v1Binary := os.Getenv("OCM_V1_BIN")
	privateKey := filepath.Join(workingDirectory, "private.pem")
	publicKey := filepath.Join(workingDirectory, "public.pem")
	runCompatibilityTool(t, "openssl", "genpkey", "-algorithm", "RSA", "-pkeyopt", "rsa_keygen_bits:2048", "-out", privateKey)
	runCompatibilityTool(t, "openssl", "pkey", "-in", privateKey, "-pubout", "-out", publicKey)

	constructor := fmt.Sprintf(`name: %s
version: %s
provider:
  name: ocm.software
resources:
  - name: mychart
    version: 0.1.0
    type: helmChart
    access:
      type: helm
      helmRepository: %s
      helmChart: mychart:0.1.0
`, ocmv1HelmComponentName, ocmv1Version, repository)
	constructorPath := filepath.Join(workingDirectory, "helm-constructor.yaml")
	r.NoError(os.WriteFile(constructorPath, []byte(constructor), 0o600))
	sourcePath := filepath.Join(workingDirectory, "v1-helm-ctf")
	runCompatibilityTool(t, v1Binary, "--config", v1Config, "add", "cv", "--create", "--file", sourcePath, constructorPath)
	reference := sourcePath + "//" + ocmv1HelmComponentName + ":" + ocmv1Version
	runCompatibilityTool(t, v1Binary, "--config", v1Config, "sign", "cv", "--signature", "default", "--private-key", privateKey, reference)
	runCompatibilityTool(t, v1Binary, "--config", v1Config, "verify", "cv", "--signature", "default", "--public-key", publicKey, reference)

	return sourcePath, publicKey
}
