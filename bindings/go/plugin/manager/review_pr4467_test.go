package manager

import (
	"encoding/json/v2"
	"testing"

	"github.com/stretchr/testify/require"

	blobtransformerv1 "ocm.software/open-component-model/bindings/go/plugin/manager/contracts/blobtransformer/v1"
	toiconfigtransformv1 "ocm.software/open-component-model/bindings/go/plugin/manager/contracts/toiconfigtransform/v1"
	pluginruntime "ocm.software/open-component-model/bindings/go/plugin/manager/types/runtime"
	"ocm.software/open-component-model/bindings/go/plugin/manager/types/spec"
)

// TestReviewPR4467_F1_ToiConfigTransformCapabilityLoads checks that the plugin manager
// accepts a plugin whose capabilities output declares the new toiConfigTransform
// capability, as ADR 0034 ("discovered from the plugin directory ... selected at runtime
// by the transform spec type") and the toi concepts page ("plugins are discovered and run
// exactly as other OCM plugins") describe. blobTransformer is the positive control.
func TestReviewPR4467_F1_ToiConfigTransformCapabilityLoads(t *testing.T) {
	tests := []struct {
		name         string
		capabilities string
		want         any
	}{
		{
			name:         "control: blobTransformer",
			capabilities: `{"capabilities":[{"type":"blobTransformer","supportedTransformerSpecTypes":[{"type":"x"}]}]}`,
			want:         &blobtransformerv1.CapabilitySpec{},
		},
		{
			name:         "toiConfigTransform",
			capabilities: `{"capabilities":[{"type":"toiConfigTransform","supportedTransformSpecTypes":[{"type":"x"}]}]}`,
			want:         &toiconfigtransformv1.CapabilitySpec{},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)

			raw := spec.PluginSpec{}
			r.NoError(json.Unmarshal([]byte(tc.capabilities), &raw))

			// Same call addPlugin makes on a plugin's capabilities output.
			converted, err := pluginruntime.ConvertFromSpec(scheme, &raw)
			r.NoError(err)
			r.Len(converted.CapabilitySpecs, 1)
			r.IsType(tc.want, converted.CapabilitySpecs[0])
		})
	}
}
