package npm

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"time"
)

const (
	// ResourceType is the OCM artifact type of an npm package tarball.
	ResourceType = "npmPackage"
	// IdentityAttributePackage holds the npm package name in a resource's
	// extra identity. OCM resource names only allow [a-z0-9-_+], so scoped and
	// dotted npm names are sanitized and the exact name is kept here, which
	// also keeps two npm names that sanitize alike apart.
	IdentityAttributePackage = "package"

	// HashAlgorithmSHA512 and NormalisationGenericBlob describe a digest over
	// the plain tarball bytes, which is what an npm integrity value is.
	HashAlgorithmSHA512      = "SHA-512"
	NormalisationGenericBlob = "genericBlobDigest/v1"
)

// The constructor types cover only what this tool writes. They follow the OCM
// component constructor schema (bindings/go/constructor/spec/v1 in the OCM
// repository).
type constructor struct {
	Components []component `json:"components"`
}

type component struct {
	Name       string      `json:"name"`
	Version    string      `json:"version"`
	Provider   provider    `json:"provider"`
	Labels     []label     `json:"labels,omitempty"`
	Resources  []resource  `json:"resources"`
	References []reference `json:"componentReferences,omitempty"`
}

type label struct {
	Name    string `json:"name"`
	Value   any    `json:"value"`
	Signing bool   `json:"signing"`
}

type reference struct {
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	ExtraIdentity map[string]string `json:"extraIdentity"`
	ComponentName string            `json:"componentName"`
}

type provider struct {
	Name string `json:"name"`
}

type resource struct {
	Name          string            `json:"name"`
	Version       string            `json:"version"`
	ExtraIdentity map[string]string `json:"extraIdentity"`
	Type          string            `json:"type"`
	Relation      string            `json:"relation"`
	Digest        digest            `json:"digest"`
	Access        wgetAccess        `json:"access"`
}

type digest struct {
	HashAlgorithm          string `json:"hashAlgorithm"`
	NormalisationAlgorithm string `json:"normalisationAlgorithm"`
	Value                  string `json:"value"`
}

type wgetAccess struct {
	Type string `json:"type"`
	URL  string `json:"url"`
}

// ComponentMeta names the component version the constructor describes.
type ComponentMeta struct {
	Name     string
	Version  string
	Provider string
}

// Constructor renders a component constructor with one resource per package.
// Each resource keeps the tarball by reference through a Wget/v1 access on
// the resolved URL and pins its digest to the lockfile's SHA-512 integrity, so
// "ocm add cv" downloads every tarball and fails unless its bytes match.
//
// The output is JSON, which every YAML parser reads, so it can be saved as
// component-constructor.yaml.
func Constructor(meta ComponentMeta, packages []Package) ([]byte, error) {
	if err := meta.validate(); err != nil {
		return nil, err
	}
	resources := make([]resource, 0, len(packages))
	for _, pkg := range packages {
		resources = append(resources, packageResource(pkg))
	}
	return encode(component{
		Name:      meta.Name,
		Version:   meta.Version,
		Provider:  provider{Name: meta.Provider},
		Resources: resources,
	})
}

// CatalogConstructor renders one component version per package, named by
// componentName and versioned like the package, with the tarball as its only
// resource. The catalog approvers sign each of them once; projects reference
// them instead of carrying the tarballs themselves.
func CatalogConstructor(packages []Package, componentName func(string) string, providerName string) ([]byte, error) {
	components := make([]component, 0, len(packages))
	for _, pkg := range packages {
		components = append(components, component{
			Name:      componentName(pkg.Name),
			Version:   pkg.Version,
			Provider:  provider{Name: providerName},
			Resources: []resource{packageResource(pkg)},
		})
	}
	return encode(components...)
}

// ProjectConstructor renders a project's approval in catalog mode: no
// resources, only references to the catalog component version of each
// package. ocm records the digest of every referenced component version, so
// the project signature pins exactly the catalog packages it was given.
func ProjectConstructor(meta ComponentMeta, packages []Package, componentName func(string) string) ([]byte, error) {
	if err := meta.validate(); err != nil {
		return nil, err
	}
	references := make([]reference, 0, len(packages))
	for _, pkg := range packages {
		references = append(references, reference{
			Name:          ResourceName(pkg.Name),
			Version:       pkg.Version,
			ExtraIdentity: map[string]string{IdentityAttributePackage: pkg.Name},
			ComponentName: componentName(pkg.Name),
		})
	}
	return encode(component{
		Name:       meta.Name,
		Version:    meta.Version,
		Provider:   provider{Name: meta.Provider},
		Resources:  []resource{},
		References: references,
	})
}

// Revocation is one revoked package version.
type Revocation struct {
	Package string `json:"package"`
	Version string `json:"version"`
	SHA512  string `json:"sha512"`
	Reason  string `json:"reason"`
}

const (
	// LabelRevoked holds the revoked packages of a revocation list.
	LabelRevoked = "ocm-lock.ocm.software/revoked"
	// LabelIssued holds when a revocation list was issued (RFC 3339).
	LabelIssued = "ocm-lock.ocm.software/issued"
)

// RevocationConstructor renders a revocation list: a component version
// without resources whose signed labels carry the revoked packages and the
// time it was issued. Every change, and every refresh, is a new version, so
// nothing that was published is ever modified.
func RevocationConstructor(meta ComponentMeta, revoked []Revocation, issued time.Time) ([]byte, error) {
	if err := meta.validate(); err != nil {
		return nil, err
	}
	if revoked == nil {
		revoked = []Revocation{}
	}
	return encode(component{
		Name:     meta.Name,
		Version:  meta.Version,
		Provider: provider{Name: meta.Provider},
		Labels: []label{
			{Name: LabelRevoked, Value: revoked, Signing: true},
			{Name: LabelIssued, Value: issued.UTC().Format(time.RFC3339), Signing: true},
		},
		Resources: []resource{},
	})
}

func (m ComponentMeta) validate() error {
	if m.Name == "" || m.Version == "" || m.Provider == "" {
		return fmt.Errorf("component name, version and provider are required")
	}
	return nil
}

func packageResource(pkg Package) resource {
	return resource{
		Name:          ResourceName(pkg.Name),
		Version:       pkg.Version,
		ExtraIdentity: map[string]string{IdentityAttributePackage: pkg.Name},
		Type:          ResourceType,
		Relation:      "external",
		Digest: digest{
			HashAlgorithm:          HashAlgorithmSHA512,
			NormalisationAlgorithm: NormalisationGenericBlob,
			Value:                  pkg.SHA512,
		},
		Access: wgetAccess{Type: "Wget/v1", URL: pkg.Resolved},
	}
}

func encode(components ...component) ([]byte, error) {
	data, err := json.Marshal(constructor{Components: components}, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encoding constructor: %w", err)
	}
	return data, nil
}

// ResourceName maps an npm package name to a valid OCM resource name:
// "@babel/core" becomes "babel-core", "lodash.merge" becomes "lodash-merge".
func ResourceName(packageName string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		case r >= 'A' && r <= 'Z':
			return r + ('a' - 'A')
		default:
			return '-'
		}
	}, strings.TrimPrefix(packageName, "@"))
	name = strings.Trim(name, "-_")
	// Resource names need at least two characters.
	if len(name) < 2 {
		name = "npm-" + name
	}
	return name
}

// Unapproved returns the packages whose SHA-512 is not in approved. Only the
// digest is compared: npm installs a tarball only if it matches the
// integrity, so the digest alone decides which bytes get installed.
func Unapproved(packages []Package, approved map[string]struct{}) []Package {
	var missing []Package
	for _, pkg := range packages {
		if _, ok := approved[pkg.SHA512]; !ok {
			missing = append(missing, pkg)
		}
	}
	return missing
}
