package componentversion

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/repository"
	"ocm.software/open-component-model/bindings/go/runtime/versioning"
)

// A --constraint that matches no version of the readable components is a valid
// "no match" (an empty result, exit 0), as it is for a repository without any
// unreadable component. One unrelated unreadable component must not turn it
// into "all 1 components failed": collectComponentVersions documents that it
// "returns an error only when every component fails".
func TestReviewPR4392_F3_NoMatchWithUnrelatedUnreadableComponent(t *testing.T) {
	captureLogs(t)

	names := []string{"good/one", "good/two", "junk"}
	resolver := &fakeResolver{
		repos: map[string]repository.ComponentVersionRepository{
			"good/one": &fakeCVRepo{versions: []string{"1.0.0"}},
			"good/two": &fakeCVRepo{versions: []string{"2.0.0"}},
			// Lists no OCM version, like a non-OCM image under component-descriptors/.
			"junk": &fakeCVRepo{},
		},
	}
	params := Params{constraint: ">9.0.0", constraintSet: true}

	entries, err := collectComponentVersions(t.Context(), nil, resolver, names, params, versioning.Default())
	require.NoError(t, err)
	assert.Empty(t, entries)
}
