package telemetry

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

func TestReviewPR4605_F1_EnvOverridesServiceResource(t *testing.T) {
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() {
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
	})

	tests := []struct {
		name            string
		envServiceName  string
		envResourceAttr string
		argServiceName  string
		argServiceVer   string
		wantServiceName string
		wantServiceVer  string
		wantNotEmpty    bool
	}{
		{
			name:            "OTEL_SERVICE_NAME overrides serviceName argument",
			envServiceName:  "operator-override-service",
			argServiceName:  "ocm-cli",
			argServiceVer:   "1.2.3",
			wantServiceName: "operator-override-service",
			wantServiceVer:  "1.2.3",
		},
		{
			name:            "OTEL_RESOURCE_ATTRIBUTES overrides service.name and service.version",
			envResourceAttr: "service.name=from-resource-attrs,service.version=9.9.9",
			argServiceName:  "ocm-cli",
			argServiceVer:   "1.2.3",
			wantServiceName: "from-resource-attrs",
			wantServiceVer:  "9.9.9",
		},
		{
			name:           "empty serviceName preserves SDK unknown_service fallback",
			argServiceName: "",
			argServiceVer:  "1.2.3",
			wantNotEmpty:   true,
			wantServiceVer: "1.2.3",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := require.New(t)
			t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "http://127.0.0.1:4318/v1/traces")
			t.Setenv("OTEL_TRACES_SAMPLER", "always_on")
			t.Setenv("OTEL_SERVICE_NAME", tt.envServiceName)
			t.Setenv("OTEL_RESOURCE_ATTRIBUTES", tt.envResourceAttr)

			shutdown, err := Init(t.Context(), tt.argServiceName, tt.argServiceVer)
			r.NoError(err)
			t.Cleanup(func() { _ = shutdown(context.Background()) })

			_, span := otel.Tracer("test").Start(t.Context(), "span")
			defer span.End()

			ro, ok := span.(sdktrace.ReadOnlySpan)
			r.True(ok, "expected ReadOnlySpan from SDK TracerProvider")

			res := ro.Resource().Set()
			gotName, okName := res.Value("service.name")
			r.True(okName, "service.name resource attribute should be set")
			if tt.wantNotEmpty {
				r.True(strings.HasPrefix(gotName.AsString(), "unknown_service:"),
					"empty serviceName should preserve SDK unknown_service:<executable> fallback, got %q", gotName.AsString())
			} else {
				r.Equal(tt.wantServiceName, gotName.AsString())
			}

			gotVer, okVer := res.Value("service.version")
			r.True(okVer, "service.version resource attribute should be set")
			r.Equal(tt.wantServiceVer, gotVer.AsString())
		})
	}
}

func TestReviewPR4605_F3_RedactTextApostropheInURL(t *testing.T) {
	r := require.New(t)
	in := `GET https://storage.example.com/o/a'b?X-Amz-Signature=topsecret&X-Amz-Security-Token=tok123 failed`
	got := RedactText(in)
	r.NotContains(got, "topsecret", "query credential after apostrophe in URL path must be redacted")
	r.NotContains(got, "tok123", "security token after apostrophe in URL path must be redacted")
	r.Equal(`GET https://storage.example.com/o/a'b failed`, got)
}

func TestReviewPR4605_F4_SetupShutdownStopsOwnProvider(t *testing.T) {
	r := require.New(t)
	prevTP, prevProp := otel.GetTracerProvider(), otel.GetTextMapPropagator()
	t.Cleanup(func() {
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
	})

	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "http://127.0.0.1:4318/v1/traces")
	t.Setenv("OTEL_TRACES_SAMPLER", "always_on")

	shutdown, err := Setup(t.Context(), "test", "1.0.0")
	r.NoError(err)

	createdTP, ok := otel.GetTracerProvider().(*sdktrace.TracerProvider)
	r.True(ok)
	t.Cleanup(func() { _ = createdTP.Shutdown(context.Background()) })

	// Simulate another component wrapping or replacing the global TracerProvider
	// before Setup's returned shutdown closure runs.
	otel.SetTracerProvider(tracenoop.NewTracerProvider())

	shutdown()

	// The provider created by Setup must have been shut down (no longer recording).
	parent := trace.ContextWithSpanContext(t.Context(), trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{1},
		SpanID:     trace.SpanID{1},
		TraceFlags: trace.FlagsSampled,
	}))
	_, span := createdTP.Tracer("test").Start(parent, "after-shutdown")
	defer span.End()
	r.False(span.IsRecording(), "Setup's returned shutdown func must stop the TracerProvider it created even if the global provider changed")
}
