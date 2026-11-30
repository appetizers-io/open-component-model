package cmd_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/cli/cmd/internal/test"
)

// The website guides run these repository-listing commands and show their
// output. Each subtest runs the command exactly as documented.
//   - website/content/docs/guides/pack/add-sboms.md:201
//   - website/content/docs/getting-started/create-component-version.md:377
func TestReviewPR4392_F1_WebsiteGuideRepositoryListing(t *testing.T) {
	r := require.New(t)
	tmp := t.TempDir()

	constructor := `
components:
- name: github.com/acme.org/helloworld
  version: 1.0.0
  provider:
    name: acme.org
  labels:
  - name: ocm.software/artifact-references
    signing: true
    value:
    - identity:
        name: ocm-cli
  resources:
  - name: text
    version: 1.0.0
    type: plainText
    input:
      type: UTF8/v1
      text: hello
`
	constructorPath := filepath.Join(tmp, "component-constructor.yaml")
	r.NoError(os.WriteFile(constructorPath, []byte(constructor), 0o600))
	archive := filepath.Join(tmp, "transport-archive")

	_, err := test.OCM(t, test.WithArgs("add", "cv", "--constructor", constructorPath, "--repository", archive))
	r.NoError(err)

	t.Run("add-sboms.md:201 -o yaml shows the artifact-references label", func(t *testing.T) {
		r := require.New(t)
		out := new(bytes.Buffer)
		_, err := test.OCM(t, test.WithArgs("get", "cv", archive+"/", "-o", "yaml"), test.WithOutput(out))
		r.NoError(err)
		r.Contains(out.String(), "ocm.software/artifact-references", "output was:\n%s", out.String())
	})

	t.Run("create-component-version.md:377 table shows version and provider", func(t *testing.T) {
		r := require.New(t)
		out := new(bytes.Buffer)
		_, err := test.OCM(t, test.WithArgs("get", "cv", archive), test.WithOutput(out))
		r.NoError(err)
		r.Contains(out.String(), "VERSION", "output was:\n%s", out.String())
		r.Contains(out.String(), "PROVIDER", "output was:\n%s", out.String())
		r.Contains(out.String(), "1.0.0", "output was:\n%s", out.String())
	})
}
