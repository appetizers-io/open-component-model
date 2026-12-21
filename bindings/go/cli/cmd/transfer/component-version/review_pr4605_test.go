package component_version

import (
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

func TestReviewPR4605_F2_TransferSpanRedactsCredentialsWithoutScheme(t *testing.T) {
	r := require.New(t)
	prevTP := otel.GetTracerProvider()
	t.Cleanup(func() { otel.SetTracerProvider(prevTP) })

	rec := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(rec),
	)
	otel.SetTracerProvider(tp)
	t.Cleanup(func() { _ = tp.Shutdown(t.Context()) })

	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())

	args := []string{
		"oci::user:topsecret@registry.example/repo//example.org/app:1.0.0",
		"user:targetsecret@target.example/repo",
	}

	_, span := startTransferSpan(cmd, args)
	span.End()

	ended := rec.Ended()
	r.Len(ended, 1)
	for _, attr := range ended[0].Attributes() {
		r.NotContains(attr.Value.Emit(), "topsecret", "source credential leaked in span attribute %s", attr.Key)
		r.NotContains(attr.Value.Emit(), "targetsecret", "target credential leaked in span attribute %s", attr.Key)
	}
}
