package catalog_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/oci/catalog"
)

// pagedCataloger serves fixed pages and ignores the cursor, like a registry
// whose catalog is not in lexical order.
type pagedCataloger struct{ pages [][]string }

func (p pagedCataloger) Repositories(_ context.Context, _ string, fn func([]string) error) error {
	for _, page := range p.pages {
		if err := fn(page); err != nil {
			return err
		}
	}
	return nil
}

// The ListComponents doc says: "If the block turns out not to be contiguous,
// early stopping is turned off and the whole catalog is scanned so no component
// is dropped." That only holds when the out-of-block match is on the same page.
func TestReviewPR4392_F2_NonContiguousBlockAcrossPages(t *testing.T) {
	tests := []struct {
		name  string
		pages [][]string
	}{
		{
			name: "same page (detected)",
			pages: [][]string{
				{"org/component-descriptors/a", "org/other", "org/component-descriptors/b"},
			},
		},
		{
			name: "next page (dropped)",
			pages: [][]string{
				{"org/component-descriptors/a", "org/other"},
				{"org/component-descriptors/b"},
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := require.New(t)
			l := catalog.NewComponentLister(pagedCataloger{pages: tc.pages}, "org")
			var got []string
			r.NoError(l.ListComponents(t.Context(), "", func(names []string) error {
				got = append(got, names...)
				return nil
			}))
			r.ElementsMatch([]string{"a", "b"}, got)
		})
	}
}
