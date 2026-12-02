package docker

import (
	"encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ListComponents promises that a non-contiguous block turns early stopping off
// "so no component is dropped". When the block ends on one page and another
// match follows on the next page, the scan stops after the first page and the
// later component is dropped without an error. transfer cv uses the same
// lister, so a whole-registry transfer would then mirror an incomplete set with
// exit code 0.
func TestReviewPR4392_F2_NonContiguousBlockAcrossPages(t *testing.T) {
	cat := &fakeCatalog{pages: [][]string{
		{"component-descriptors/ocm.software/demo/a", "zzz/other"},
		{"component-descriptors/ocm.software/demo/b"},
	}}

	var got []string
	err := NewComponentLister(cat, "").ListComponents(t.Context(), "", func(names []string) error {
		got = append(got, names...)
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ocm.software/demo/a", "ocm.software/demo/b"}, got)
}

// distributionWithMaxEntries mimics the reference registry
// (distribution/distribution v3) with catalog.maxentries set: a request with n
// above the limit is rejected with 400 PAGINATION_NUMBER_INVALID (the exact body
// v3.1.2 returns), and without n it returns maxEntries names per page with a
// Link header.
func distributionWithMaxEntries(t *testing.T, maxEntries int, repos []string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/_catalog" {
			http.NotFound(w, r)
			return
		}
		n := maxEntries
		if v := r.URL.Query().Get("n"); v != "" {
			requested, err := strconv.Atoi(v)
			if err != nil || requested > maxEntries {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"errors":[{"code":"PAGINATION_NUMBER_INVALID","message":"invalid number of results requested","detail":{"n":` + v + `}}]}`))
				return
			}
			n = requested
		}
		last := r.URL.Query().Get("last")
		var page []string
		for _, repo := range repos {
			if repo > last && len(page) < n {
				page = append(page, repo)
			}
		}
		if len(page) == n && page[len(page)-1] != repos[len(repos)-1] {
			next := url.Values{"last": {page[len(page)-1]}}
			w.Header().Set("Link", `</v2/_catalog?`+next.Encode()+`>; rel="next"`)
		}
		body, err := json.Marshal(map[string][]string{"repositories": page})
		if !assert.NoError(t, err) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
	}))
}

// A reference registry configured with catalog.maxentries below 100 rejects
// every catalog request the lister makes, because the page size is pinned to
// n=100. The error then blames the cursor ("the registry rejected the catalog
// cursor"), which points the user at the wrong cause. Leaving n to the
// registry (ORAS omits it when RepositoryListPageSize is 0) lists fine.
func TestReviewPR4392_F4_RegistryWithSmallCatalogMaxEntries(t *testing.T) {
	srv := distributionWithMaxEntries(t, 2, []string{
		"aaa/other",
		"component-descriptors/ocm.software/demo/a",
		"component-descriptors/ocm.software/demo/b",
		"component-descriptors/ocm.software/demo/c",
		"zzz/other",
	})
	t.Cleanup(srv.Close)

	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	cat, err := NewDistributionCatalog(CatalogOptions{Host: u.Host, HTTPClient: srv.Client(), PlainHTTP: true})
	require.NoError(t, err)

	var got []string
	err = NewComponentLister(cat, "").ListComponents(t.Context(), "", func(names []string) error {
		got = append(got, names...)
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"ocm.software/demo/a", "ocm.software/demo/b", "ocm.software/demo/c"}, got)
}
