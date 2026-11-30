package functions_test

import (
	"reflect"
	"testing"

	"cel.dev/cel-go/common/types"
	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/oci/cel/functions"
)

// TestReviewPR4393_Q3_ToOCIResolvesChartLayerAccess feeds toOCI() the ociBlob/v1 access that
// `ocm transfer cv --recursive --copy-resources --upload-as ociArtifact` writes on the PR head for
// a Helm chart whose digest is kept (copied from a real CLI run, host replaced). A deployer
// template calls toOCI() on it to find the Helm image; it must resolve to the image named in
// manifestReference.
func TestReviewPR4393_Q3_ToOCIResolvesChartLayerAccess(t *testing.T) {
	r := require.New(t)

	access := map[string]any{
		"type":              "ociBlob/v1",
		"ref":               "ghcr.io/acme/ocm/mychart",
		"mediaType":         "application/vnd.cncf.helm.chart.content.v1.tar+gzip",
		"digest":            "sha256:c68fb36429431f1bf40e539e52d93e49d41b7ab9a6eaceba43e103ca7043bfcb",
		"size":              int64(467),
		"manifestReference": "ghcr.io/acme/ocm/mychart:0.1.0@sha256:dc00ae5f883d9bd73d71aa1162d6eec062e4f26a5adf1e34db08ba76fb2ea829",
	}
	out := functions.BindingToOCI()(types.DefaultTypeAdapter.NativeToValue(access))
	r.False(types.IsError(out), "toOCI() failed: %v", out)

	native, err := out.ConvertToNative(reflect.TypeFor[map[string]string]())
	r.NoError(err)
	got := native.(map[string]string)
	r.Equal("sha256:dc00ae5f883d9bd73d71aa1162d6eec062e4f26a5adf1e34db08ba76fb2ea829", got["digest"], "toOCI() must name the Helm image manifest")
}
