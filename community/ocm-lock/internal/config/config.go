// Package config reads the .ocm-lock.json file of a project and turns it into
// the ocm configuration that ocm-lock passes to the ocm CLI.
//
// The file names who may approve dependencies. ocm-lock never checks a
// signature itself: it translates the approvers into ocm verifiers (and, for
// approving, signers), so the ocm CLI stays the only place that decides
// whether a signature is trusted.
//
// Without a catalog, one signature approves the project's whole dependency
// set. With a catalog, two roles sign: the catalog approvers (security) sign
// each package once for the whole organisation, and the project approvers
// sign the project's set, which only references catalog packages.
package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// dnsHost matches a registry host that can start an OCM component name: a DNS
// name with an alphabetic top-level label and no port.
var dnsHost = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*\.[a-z]{2,}$`)

// FileName is the default name of the configuration file.
const FileName = ".ocm-lock.json"

const (
	// SignatureName is the signature of a project's approval.
	SignatureName = "ocm-lock"
	// CatalogSignatureName is the signature of catalog packages and of the
	// revocation list.
	CatalogSignatureName = "ocm-lock-catalog"
)

// DefaultMaxAge is how old the revocation list may be when the catalog does
// not set maxAge.
const DefaultMaxAge = 24 * time.Hour

// gitHubActionsIssuer is the OIDC issuer GitHub Actions tokens carry, which
// Fulcio records in the signing certificate.
const gitHubActionsIssuer = "https://token.actions.githubusercontent.com"

// Role selects which approvers sign.
type Role int

const (
	// RoleProject signs a project's dependency set.
	RoleProject Role = iota
	// RoleCatalog signs catalog packages and revocation lists.
	RoleCatalog
)

// Config is the content of .ocm-lock.json.
type Config struct {
	// Registry is the OCM repository that stores approvals, such as
	// "ghcr.io/acme/approved-deps" or a CTF path.
	Registry string `json:"registry"`
	// Component is the OCM component name of the approvals. It defaults to
	// the registry followed by the package name from package.json.
	Component string `json:"component,omitempty"`
	// Lockfile is the npm lockfile, relative to the configuration file.
	Lockfile string `json:"lockfile,omitempty"`
	// Approvers names who may approve the project's set. Exactly one kind must be set.
	Approvers Approvers `json:"approvers"`
	// Catalog, when set, makes the project's approval reference packages
	// that the catalog approvers signed once for the whole organisation.
	Catalog *Catalog `json:"catalog,omitempty"`

	// dir is the directory of the configuration file; relative paths are
	// resolved against it.
	dir string
}

// Catalog is the organisation-wide store of approved packages.
type Catalog struct {
	// Registry is the OCM repository of the catalog.
	Registry string `json:"registry"`
	// Prefix starts the component name of every catalog package, such as
	// "acme.org/npm"; "@acme/colors" becomes "acme.org/npm/acme/colors".
	Prefix string `json:"prefix"`
	// Approvers names who may approve packages and revoke them.
	Approvers Approvers `json:"approvers"`
	// MaxAge is how old the newest revocation list may be, such as "24h".
	// The catalog approvers re-publish the list within this time, so a
	// registry that hides newer lists cannot freeze revocations.
	MaxAge string `json:"maxAge,omitempty"`
}

// Approvers names the identity whose signature approves.
type Approvers struct {
	// GitHubWorkflow is a workflow file such as
	// "acme/approvals/.github/workflows/approve.yml"; approvals are signed
	// keyless by that workflow running on Ref.
	GitHubWorkflow string `json:"githubWorkflow,omitempty"`
	// Ref is the git ref the workflow must run on (default "refs/heads/main").
	Ref string `json:"ref,omitempty"`
	// Sigstore is any keyless signer identity, such as a person's e-mail.
	Sigstore *SigstoreIdentity `json:"sigstore,omitempty"`
	// PublicKey is a PEM RSA public key file; approvals are signed with the
	// matching private key.
	PublicKey string `json:"publicKey,omitempty"`
}

// SigstoreIdentity is the identity a Fulcio certificate must be issued for.
type SigstoreIdentity struct {
	Issuer   string `json:"issuer"`
	Identity string `json:"identity"`
}

// Load reads and validates the configuration file at path.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg, json.RejectUnknownMembers(true)); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	cfg.dir = filepath.Dir(path)
	if cfg.Lockfile == "" {
		cfg.Lockfile = "package-lock.json"
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if c.Registry == "" {
		return errors.New(`"registry" is required`)
	}
	if err := c.Approvers.validate("approvers"); err != nil {
		return err
	}
	if c.Catalog == nil {
		return nil
	}
	if c.Catalog.Registry == "" || c.Catalog.Prefix == "" {
		return errors.New(`catalog needs "registry" and "prefix"`)
	}
	if _, err := c.Catalog.maxAge(); err != nil {
		return err
	}
	return c.Catalog.Approvers.validate("catalog.approvers")
}

func (a *Approvers) validate(field string) error {
	kinds := 0
	if a.GitHubWorkflow != "" {
		kinds++
		if strings.Count(a.GitHubWorkflow, "/") < 2 {
			return fmt.Errorf(`%s.githubWorkflow %q must be "<owner>/<repo>/<path to workflow file>"`, field, a.GitHubWorkflow)
		}
	}
	if a.Sigstore != nil {
		kinds++
		if a.Sigstore.Issuer == "" || a.Sigstore.Identity == "" {
			return fmt.Errorf("%s.sigstore needs both issuer and identity", field)
		}
	}
	if a.PublicKey != "" {
		kinds++
	}
	// Without an approver, ocm would accept a keyless signature from anyone.
	if kinds != 1 {
		return fmt.Errorf(`set exactly one of %[1]s.githubWorkflow, %[1]s.sigstore or %[1]s.publicKey`, field)
	}
	return nil
}

func (c *Catalog) maxAge() (time.Duration, error) {
	if c.MaxAge == "" {
		return DefaultMaxAge, nil
	}
	d, err := time.ParseDuration(c.MaxAge)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf(`catalog.maxAge %q must be a positive duration such as "24h"`, c.MaxAge)
	}
	return d, nil
}

// MaxAgeDuration is how old the newest revocation list may be.
func (c *Catalog) MaxAgeDuration() time.Duration {
	d, _ := c.maxAge() // validated in Load
	return d
}

// PackageComponent is the catalog component name of an npm package.
func (c *Catalog) PackageComponent(packageName string) string {
	return strings.TrimSuffix(c.Prefix, "/") + "/" + sanitizePath(packageName)
}

// RevocationsComponent is the component name of the revocation list.
func (c *Catalog) RevocationsComponent() string {
	return strings.TrimSuffix(c.Prefix, "/") + "-revocations"
}

// Path resolves a path from the configuration against its directory.
func (c *Config) Path(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(c.dir, path)
}

// LockfilePath is the path of the npm lockfile.
func (c *Config) LockfilePath() string {
	return c.Path(c.Lockfile)
}

// ComponentName returns the configured component name, or derives one from the
// registry and the package name in the package.json next to the lockfile.
func (c *Config) ComponentName() (string, error) {
	if c.Component != "" {
		return c.Component, nil
	}
	host, _, _ := strings.Cut(c.Registry, "/")
	if strings.Contains(c.Registry, "::") || !dnsHost.MatchString(host) {
		return "", fmt.Errorf(`cannot derive a component name from registry %q: set "component", such as "acme.org/web-deps"`, c.Registry)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(c.LockfilePath()), "package.json"))
	if err != nil {
		return "", fmt.Errorf(`reading package.json to derive the component name (or set "component"): %w`, err)
	}
	var pkg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return "", fmt.Errorf("parsing package.json: %w", err)
	}
	if pkg.Name == "" {
		return "", errors.New(`package.json has no "name": set "component" in the configuration`)
	}
	return strings.TrimSuffix(c.Registry, "/") + "/" + sanitizePath(pkg.Name), nil
}

// sanitizePath turns an npm package name into OCM component path segments:
// "@acme/web" becomes "acme/web". Dots and underscores are kept, because OCM
// allows them inside a segment and npm names use them ("lodash.merge").
func sanitizePath(name string) string {
	segments := strings.Split(strings.TrimPrefix(strings.ToLower(name), "@"), "/")
	for i, segment := range segments {
		segments[i] = strings.Trim(strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
				return r
			}
			return '-'
		}, segment), "-._")
	}
	return strings.Join(segments, "/")
}

// Signing holds what approving needs beyond the configuration file.
type Signing struct {
	// Role selects whose signature is created.
	Role Role
	// PrivateKey is the PEM RSA private key file for a publicKey approver.
	PrivateKey string
}

// role is one signature name with its approvers.
type role struct {
	signature string
	approvers Approvers
	sign      bool
}

// OCMConfig renders the ocm configuration for verifying approvals, or with
// signing set, for creating the signature of that role. With a catalog it
// verifies both roles and lets ocm resolve catalog packages that a project
// approval references. It also lets ocm use the credentials of "docker login".
func (c *Config) OCMConfig(signing *Signing) ([]byte, error) {
	roles := []role{{signature: SignatureName, approvers: c.Approvers, sign: signing != nil && signing.Role == RoleProject}}
	if c.Catalog != nil {
		roles = append(roles, role{signature: CatalogSignatureName, approvers: c.Catalog.Approvers, sign: signing != nil && signing.Role == RoleCatalog})
	} else if signing != nil && signing.Role == RoleCatalog {
		return nil, errors.New(`the configuration has no "catalog"`)
	}

	var configurations []any
	var consumers []any
	for _, r := range roles {
		entry, consumer, err := c.roleConfig(r, signing)
		if err != nil {
			return nil, err
		}
		configurations = append(configurations, entry)
		if consumer != nil {
			consumers = append(consumers, consumer)
		}
	}

	if c.Catalog != nil {
		repository, err := c.repositorySpec(c.Catalog.Registry)
		if err != nil {
			return nil, err
		}
		configurations = append(configurations, map[string]any{
			"type": "resolvers.config.ocm.software/v1alpha1",
			"resolvers": []any{map[string]any{
				"repository":           repository,
				"componentNamePattern": strings.TrimSuffix(c.Catalog.Prefix, "/") + "/*",
			}},
		})
	}

	credentials := map[string]any{
		"type": "credentials.config.ocm.software",
		"repositories": []any{map[string]any{
			"repository": map[string]string{"type": "DockerConfig/v1", "dockerConfigFile": "~/.docker/config.json"},
		}},
	}
	if len(consumers) > 0 {
		credentials["consumers"] = consumers
	}
	configurations = append(configurations, credentials)

	data, err := json.Marshal(map[string]any{
		"type":           "generic.config.ocm.software/v1",
		"configurations": configurations,
	}, json.Deterministic(true))
	if err != nil {
		return nil, fmt.Errorf("encoding ocm configuration: %w", err)
	}
	return data, nil
}

// roleConfig returns the signing configuration entry of a role and, if it
// needs one, its credential consumer.
func (c *Config) roleConfig(r role, signing *Signing) (map[string]any, map[string]any, error) {
	entry := map[string]any{"type": "signing.config.ocm.software/v1alpha1", "signature": r.signature}
	if r.approvers.PublicKey != "" {
		credential := map[string]string{"type": "RSACredentials/v1", "publicKeyPEMFile": c.Path(r.approvers.PublicKey)}
		entry["verifier"] = map[string]string{"type": "RSASigningConfiguration/v1alpha1"}
		if r.sign {
			if signing.PrivateKey == "" {
				return nil, nil, errors.New("signing with a publicKey approver needs the private key (--private-key or OCM_LOCK_PRIVATE_KEY)")
			}
			credential["privateKeyPEMFile"] = signing.PrivateKey
			entry["signer"] = map[string]string{"type": "RSASigningConfiguration/v1alpha1"}
		}
		consumer := map[string]any{
			"identity":    map[string]string{"type": "RSA/v1alpha1", "algorithm": "RSASSA-PSS", "signature": r.signature},
			"credentials": []any{credential},
		}
		return entry, consumer, nil
	}

	issuer, identity := r.approvers.sigstoreIdentity()
	entry["verifier"] = map[string]string{
		"type":                  "SigstoreVerificationConfiguration/v1alpha1",
		"certificateOIDCIssuer": issuer,
		"certificateIdentity":   identity,
	}
	if !r.sign {
		return entry, nil, nil
	}
	entry["signer"] = map[string]string{"type": "SigstoreSigningConfiguration/v1alpha1"}
	// In GitHub Actions the signer picks up the workflow's OIDC token
	// itself; a person signs through the interactive OIDC flow.
	if r.approvers.Sigstore == nil {
		return entry, nil, nil
	}
	consumer := map[string]any{
		"identity":    map[string]string{"type": "SigstoreSigner/v1alpha1", "signature": r.signature},
		"credentials": []any{map[string]string{"type": "OIDCIdentityTokenProvider/v1alpha1"}},
	}
	return entry, consumer, nil
}

// repositorySpec turns a registry reference into the typed repository spec
// that ocm resolvers take: a CTF path or an OCI registry with a sub path.
func (c *Config) repositorySpec(registry string) (map[string]string, error) {
	registry = strings.TrimSuffix(registry, "/")
	if kind, rest, ok := strings.Cut(registry, "::"); ok {
		switch strings.ToLower(kind) {
		case "ctf", "commontransportformat":
			return map[string]string{"type": "CommonTransportFormat/v1", "filePath": c.Path(rest)}, nil
		case "oci", "ocirepository":
			registry = rest
		default:
			return nil, fmt.Errorf("unsupported repository type %q in %q", kind, registry)
		}
	}
	host, subPath, _ := strings.Cut(registry, "/")
	if dnsHost.MatchString(strings.Split(host, ":")[0]) || strings.HasPrefix(host, "localhost") {
		spec := map[string]string{"type": "OCIRepository/v1", "baseUrl": host}
		if subPath != "" {
			spec["subPath"] = subPath
		}
		return spec, nil
	}
	return map[string]string{"type": "CommonTransportFormat/v1", "filePath": c.Path(registry)}, nil
}

func (a *Approvers) sigstoreIdentity() (string, string) {
	if a.Sigstore != nil {
		return a.Sigstore.Issuer, a.Sigstore.Identity
	}
	ref := a.Ref
	if ref == "" {
		ref = "refs/heads/main"
	}
	return gitHubActionsIssuer, "https://github.com/" + a.GitHubWorkflow + "@" + ref
}
