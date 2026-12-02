package credentials

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	cfgRuntime "ocm.software/open-component-model/bindings/go/credentials/spec/config/runtime"
	v1 "ocm.software/open-component-model/bindings/go/credentials/spec/config/v1"
	"ocm.software/open-component-model/bindings/go/runtime"
)

// An entry whose path is a brace pattern (the form a v1 pathprefix is converted to)
// is shadowed by an earlier, broader prefix entry: every lookup it matches selects the
// earlier entry. The warning must say so, as it does for plain globs.
func TestReviewPR4341_F7_ShadowWarningCoversBracePatterns(t *testing.T) {
	credsType := runtime.NewVersionedType(v1.CredentialsType, v1.Version)
	entry := func(attr, value string) cfgRuntime.Consumer {
		return cfgRuntime.Consumer{
			Identities: []runtime.Identity{{
				runtime.IdentityAttributeType:     "OCIRegistry",
				runtime.IdentityAttributeHostname: "ghcr.io",
				attr:                              value,
			}},
			Credentials: []runtime.Typed{&v1.DirectCredentials{Type: credsType, Properties: map[string]string{"username": value}}},
		}
	}

	for _, tc := range []struct {
		name      string
		consumers []cfgRuntime.Consumer
		shadowed  int
	}{
		{"v1 pathprefix, shorter prefix first", []cfgRuntime.Consumer{
			entry("pathprefix", "my-org"), entry("pathprefix", "my-org/team"),
		}, 1},
		{"converted brace path, shorter prefix first", []cfgRuntime.Consumer{
			entry(runtime.IdentityAttributePath, "{my-org,my-org/**}"), entry(runtime.IdentityAttributePath, "{my-org/team,my-org/team/**}"),
		}, 1},
		{"control: v1 pathprefix, longer prefix first", []cfgRuntime.Consumer{
			entry("pathprefix", "my-org/team"), entry("pathprefix", "my-org"),
		}, 0},
		{"control: converted brace path, longer prefix first", []cfgRuntime.Consumer{
			entry(runtime.IdentityAttributePath, "{my-org/team,my-org/team/**}"), entry(runtime.IdentityAttributePath, "{my-org,my-org/**}"),
		}, 0},
		{"control: plain any-depth globs, shorter first", []cfgRuntime.Consumer{
			entry(runtime.IdentityAttributePath, "my-org/**"), entry(runtime.IdentityAttributePath, "my-org/team/**"),
		}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			var logs bytes.Buffer
			defaultLogger := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
			t.Cleanup(func() { slog.SetDefault(defaultLogger) })

			graph, err := ToGraph(t.Context(), &cfgRuntime.Config{Consumers: tc.consumers}, Options{})
			r.NoError(err)

			// The resolution itself: the first entry wins for a repository below the longer prefix.
			typed, err := graph.Resolve(t.Context(), runtime.Identity{
				runtime.IdentityAttributeType: "OCIRegistry", runtime.IdentityAttributeHostname: "ghcr.io",
				runtime.IdentityAttributePath: "my-org/team/repo",
			})
			r.NoError(err)
			r.Equal(tc.consumers[0].Credentials[0], typed)

			r.Equal(tc.shadowed, strings.Count(logs.String(), "is shadowed by an earlier entry"), logs.String())
		})
	}
}
