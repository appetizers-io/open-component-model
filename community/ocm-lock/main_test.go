package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha512"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// ocmBinaryEnv names the ocm binary the end-to-end test runs. The test is
// skipped without it, because approving needs an ocm CLI that verifies pinned
// SHA-512 digests.
const ocmBinaryEnv = "OCM_LOCK_TEST_OCM"

func TestTimeVersion(t *testing.T) {
	r := require.New(t)
	r.Equal("20261203.52200.0", timeVersion(time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC)))
	r.Equal("20260101.0.0", timeVersion(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
}

// Test_EndToEnd approves the lockfile of a project with a real ocm binary and
// checks the lockfile against the latest approval while it changes.
func Test_EndToEnd(t *testing.T) {
	ocmBinary := os.Getenv(ocmBinaryEnv)
	if ocmBinary == "" {
		t.Skipf("set %s to an ocm binary to run the end-to-end test", ocmBinaryEnv)
	}
	r := require.New(t)
	project := t.TempDir()
	keys := t.TempDir()

	tarballs := map[string][]byte{
		"/left-pad/-/left-pad-1.3.0.tgz": []byte("left-pad 1.3.0 tarball"),
		"/@babel/core/-/core-7.26.0.tgz": []byte("@babel/core 7.26.0 tarball"),
		"/evil/-/evil-1.0.0.tgz":         []byte("evil tarball"),
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		data, ok := tarballs[req.URL.Path]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(data)
	}))
	t.Cleanup(server.Close)

	type entry struct{ path, version, tarball string }
	writeLockfile := func(entries ...entry) {
		packages := `"": {"name": "web", "version": "1.0.0"}`
		for _, e := range entries {
			sum := sha512.Sum512(tarballs[e.tarball])
			packages += fmt.Sprintf(`, %q: {"version": %q, "resolved": %q, "integrity": %q}`,
				e.path, e.version, server.URL+e.tarball, "sha512-"+base64.StdEncoding.EncodeToString(sum[:]))
		}
		r.NoError(os.WriteFile(filepath.Join(project, "package-lock.json"),
			[]byte(`{"name": "web", "lockfileVersion": 3, "packages": {`+packages+`}}`), 0o600))
	}
	leftPad := entry{path: "node_modules/left-pad", version: "1.3.0", tarball: "/left-pad/-/left-pad-1.3.0.tgz"}
	babel := entry{path: "node_modules/@babel/core", version: "7.26.0", tarball: "/@babel/core/-/core-7.26.0.tgz"}
	evil := entry{path: "node_modules/evil", version: "1.0.0", tarball: "/evil/-/evil-1.0.0.tgz"}

	trustedKey, trustedPub := writeKeyPair(t, keys, "trusted")
	otherKey, _ := writeKeyPair(t, keys, "other")
	configFile := filepath.Join(project, ".ocm-lock.json")
	r.NoError(os.WriteFile(configFile, fmt.Appendf(nil,
		`{"registry": %q, "component": "acme.org/web-deps", "approvers": {"publicKey": %q}}`,
		filepath.Join(t.TempDir(), "approved"), trustedPub), 0o600))

	command := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), append(args, "--config-file", configFile, "--ocm", ocmBinary), &out, os.Stderr)
		return out.String(), err
	}

	writeLockfile(leftPad, babel)
	_, err := command("check")
	r.ErrorContains(err, `run "ocm-lock approve" to create the first approval`)

	out, err := command("approve", "--private-key", trustedKey, "--version", "1.0.0")
	r.NoError(err)
	r.Contains(out, "approved 2 packages")

	out, err = command("check")
	r.NoError(err)
	r.Contains(out, "all 2 packages in package-lock.json are approved (approval 1.0.0)")

	writeLockfile(leftPad, babel, evil)
	_, err = command("check")
	r.ErrorContains(err, "1 of 3 packages")
	r.ErrorContains(err, "evil@1.0.0")

	_, err = command("approve", "--private-key", otherKey, "--version", "2.0.0")
	r.Error(err, "signing with a key that is not the approver's must not produce an approval")
	_, err = command("check")
	r.ErrorContains(err, "verifying", "the latest version is not signed by the approver, so nothing is approved")

	_, err = command("approve", "--private-key", trustedKey, "--version", "3.0.0")
	r.NoError(err)
	out, err = command("check")
	r.NoError(err)
	r.Contains(out, "approval 3.0.0")
}

// writeKeyPair writes an RSA key pair as PEM files and returns their paths.
func writeKeyPair(t *testing.T, dir, name string) (string, string) {
	t.Helper()
	r := require.New(t)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	r.NoError(err)
	privateDER, err := x509.MarshalPKCS8PrivateKey(key)
	r.NoError(err)
	publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	r.NoError(err)
	privatePath, publicPath := filepath.Join(dir, name+".pem"), filepath.Join(dir, name+".pub.pem")
	r.NoError(os.WriteFile(privatePath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}), 0o600))
	r.NoError(os.WriteFile(publicPath, pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}), 0o600))
	return privatePath, publicPath
}
