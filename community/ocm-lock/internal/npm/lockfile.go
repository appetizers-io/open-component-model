package npm

import (
	"cmp"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// supportedLockfileVersions are the package-lock.json formats with a flat
// "packages" map. Version 1 (npm 6 and older) nests dependencies and is not
// read.
var supportedLockfileVersions = []int{2, 3}

// ErrUnsupportedLockfile is returned for a lockfile in a format that cannot be
// read.
var ErrUnsupportedLockfile = errors.New("unsupported lockfile")

// Package is a package that an npm lockfile installs from a registry tarball.
type Package struct {
	// Name is the npm package name, such as "@babel/core". For an aliased
	// dependency it is the real package name, not the alias.
	Name string
	// Version is the npm version of the package.
	Version string
	// Resolved is the URL of the tarball.
	Resolved string
	// SHA512 is the hex-encoded SHA-512 digest of the tarball, taken from the
	// lockfile's integrity value.
	SHA512 string
}

func (p Package) String() string {
	return p.Name + "@" + p.Version
}

type packageLock struct {
	LockfileVersion int                     `json:"lockfileVersion"`
	Packages        map[string]packageEntry `json:"packages"`
}

type packageEntry struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Resolved  string `json:"resolved"`
	Integrity string `json:"integrity"`
	Link      bool   `json:"link"`
	InBundle  bool   `json:"inBundle"`
}

// ParsePackageLock reads the packages a package-lock.json (lockfile version 2
// or 3) installs from registry tarballs. The root project, workspace folders
// (entries outside node_modules) and workspace links are skipped because they
// are not downloaded. Bundled dependencies are
// skipped because they ship inside the tarball of the package that bundles
// them, so that package's integrity already covers them.
//
// Every other entry must resolve to an http(s) tarball and carry a SHA-512
// integrity, otherwise its bytes could not be pinned by a digest that OCM
// signs; all such entries are reported together. Packages that appear at
// several paths of the tree with the same tarball are returned once, sorted by
// name and version.
func ParsePackageLock(data []byte) ([]Package, error) {
	var lock packageLock
	// Unknown members are expected: lockfiles carry many fields this check does not need.
	if err := json.Unmarshal(data, &lock); err != nil {
		return nil, fmt.Errorf("parsing package-lock.json: %w", err)
	}
	if !slices.Contains(supportedLockfileVersions, lock.LockfileVersion) {
		return nil, fmt.Errorf("%w: lockfileVersion %d, expected one of %v (run npm install with npm 7 or newer to upgrade it)",
			ErrUnsupportedLockfile, lock.LockfileVersion, supportedLockfileVersions)
	}

	seen := make(map[string]Package, len(lock.Packages))
	byVersion := make(map[string]Package, len(lock.Packages))
	var errs []error
	for path, entry := range lock.Packages {
		if !strings.Contains(path, "node_modules/") || entry.Link || entry.InBundle {
			continue
		}
		pkg, err := toPackage(path, entry)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", path, err))
			continue
		}
		if existing, ok := seen[pkg.SHA512]; ok && (existing.Name != pkg.Name || existing.Version != pkg.Version) {
			errs = append(errs, fmt.Errorf("%s: %s has the same integrity as %s", path, pkg, existing))
			continue
		}
		if existing, ok := byVersion[pkg.String()]; ok && existing.SHA512 != pkg.SHA512 {
			errs = append(errs, fmt.Errorf("%s: %s is pinned to two different integrities", path, pkg))
			continue
		}
		seen[pkg.SHA512] = pkg
		byVersion[pkg.String()] = pkg
	}
	if len(errs) > 0 {
		slices.SortFunc(errs, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
		return nil, errors.Join(errs...)
	}

	packages := make([]Package, 0, len(seen))
	for _, pkg := range seen {
		packages = append(packages, pkg)
	}
	slices.SortFunc(packages, func(a, b Package) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Version, b.Version))
	})
	return packages, nil
}

func toPackage(path string, entry packageEntry) (Package, error) {
	name := entry.Name
	if name == "" {
		_, after, found := strings.Cut(path, "node_modules/")
		for found {
			name = after
			_, after, found = strings.Cut(after, "node_modules/")
		}
	}
	if name == "" {
		return Package{}, fmt.Errorf("cannot derive a package name from the path")
	}
	if entry.Version == "" {
		return Package{}, fmt.Errorf("no version")
	}
	if entry.Resolved == "" {
		return Package{}, fmt.Errorf("no resolved tarball URL")
	}
	resolved, err := url.Parse(entry.Resolved)
	if err != nil {
		return Package{}, fmt.Errorf("parsing resolved URL: %w", err)
	}
	if resolved.Scheme != "https" && resolved.Scheme != "http" {
		return Package{}, fmt.Errorf("resolved from %q, only registry tarballs over http(s) can be pinned", resolved.Scheme)
	}
	sha512, err := sha512FromIntegrity(entry.Integrity)
	if err != nil {
		return Package{}, err
	}
	return Package{Name: name, Version: entry.Version, Resolved: entry.Resolved, SHA512: sha512}, nil
}

// sha512FromIntegrity returns the hex SHA-512 digest of a Subresource
// Integrity value. A value may list several hashes separated by whitespace;
// only SHA-512 is accepted because SHA-1, which old packages still carry,
// would let a colliding tarball pass.
func sha512FromIntegrity(integrity string) (string, error) {
	if integrity == "" {
		return "", fmt.Errorf("no integrity")
	}
	for _, token := range strings.Fields(integrity) {
		algorithm, value, ok := strings.Cut(token, "-")
		if !ok || algorithm != "sha512" {
			continue
		}
		// An SRI hash may carry "?options" after the base64 value.
		value, _, _ = strings.Cut(value, "?")
		raw, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return "", fmt.Errorf("decoding sha512 integrity: %w", err)
		}
		if len(raw) != 64 {
			return "", fmt.Errorf("sha512 integrity has %d bytes, expected 64", len(raw))
		}
		return hex.EncodeToString(raw), nil
	}
	return "", fmt.Errorf("integrity %q has no sha512 hash", integrity)
}
