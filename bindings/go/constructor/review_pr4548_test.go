package constructor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"

	constructorruntime "ocm.software/open-component-model/bindings/go/constructor/runtime"
	constructorv1 "ocm.software/open-component-model/bindings/go/constructor/spec/v1"
)

// TestReviewPR4548_F1_InvalidCreationTimeWritesNoComponentVersion covers a
// constructor file with two components where the second one references the
// first and carries a malformed creationTime. The creationTime is static
// input, so the file can be rejected before any component version is written.
func TestReviewPR4548_F1_InvalidCreationTimeWritesNoComponentVersion(t *testing.T) {
	const yamlData = `
components:
  - name: ocm.software/review-4548-a
    version: v1.0.0
    provider:
      name: test-provider
  - name: ocm.software/review-4548-b
    version: v1.0.0
    creationTime: not-a-time
    provider:
      name: test-provider
    componentReferences:
      - name: comp-a
        version: v1.0.0
        componentName: ocm.software/review-4548-a
`
	var spec constructorv1.ComponentConstructor
	require.NoError(t, yaml.Unmarshal([]byte(yamlData), &spec))
	converted := constructorruntime.ConvertToRuntimeConstructor(&spec)

	repo := newMockTargetRepository()
	opts := Options{TargetRepositoryProvider: &mockTargetRepositoryProvider{repo: repo}}
	err := NewDefaultConstructor(converted, opts).Construct(t.Context())

	require.ErrorContains(t, err, "creationTime")
	names := make([]string, 0, len(repo.addedVersions))
	for _, added := range repo.addedVersions {
		names = append(names, added.Component.Name)
	}
	assert.Empty(t, names, "no component version may be written when the constructor file has an invalid creationTime")
}

// TestReviewPR4548_F2_NonRFC3339CreationTimeIsRejected uses the three values
// named in the resolved review thread on construct.go. None of them is valid
// RFC 3339 (section 5.6): the hour needs two digits, the fraction separator is
// a dot, and the offset hour ends at 23.
func TestReviewPR4548_F2_NonRFC3339CreationTimeIsRejected(t *testing.T) {
	tests := []struct {
		name         string
		creationTime string
	}{
		{name: "single digit hour", creationTime: "2020-01-02T3:04:05Z"},
		{name: "comma as fraction separator", creationTime: "2020-01-02T03:04:05,123Z"},
		{name: "offset hour out of range", creationTime: "2020-01-02T03:04:05+24:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			converted := constructorruntime.ConvertToRuntimeConstructor(&constructorv1.ComponentConstructor{
				Components: []constructorv1.Component{{
					ComponentMeta: constructorv1.ComponentMeta{
						ObjectMeta:   constructorv1.ObjectMeta{Name: "ocm.software/review-4548", Version: "v1.0.0"},
						CreationTime: tt.creationTime,
					},
					Provider: constructorv1.Provider{Name: "test-provider"},
				}},
			})
			repo := newMockTargetRepository()
			opts := Options{TargetRepositoryProvider: &mockTargetRepositoryProvider{repo: repo}}
			err := NewDefaultConstructor(converted, opts).Construct(t.Context())

			require.ErrorContains(t, err, "creationTime")
			assert.Empty(t, repo.addedVersions)
		})
	}
}
