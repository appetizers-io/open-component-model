// Package config reads the .ocm-lock.json file of a project and turns it into
// the ocm configuration that ocm-lock passes to the ocm CLI.
//
// The file names who may approve dependencies. ocm-lock never checks a
// signature itself: it translates the approver into an ocm verifier (and, for
// approving, a signer), so the ocm CLI stays the only place that decides
// whether a signature is trusted.
package config

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// dnsHost matches a registry host that can start an OCM component name: a DNS
// name with an alphabetic top-level label and no port.
var dnsHost = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*\.[a-z]{2,}$`)

// FileName is the default name of the configuration file.
const FileName = ".ocm-lock.json"

// SignatureName is the name of the signature ocm-lock creates and verifies.
const SignatureName = "ocm-lock"

// gitHubActionsIssuer is the OIDC issuer GitHub Actions tokens carry, which
// Fulcio records in the signing certificate.
const gitHubActionsIssuer = "https://token.actions.githubusercontent.com"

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
	// Approvers names who may approve. Exactly one kind must be set.
	Approvers Approvers `json:"approvers"`

	// dir is the directory of the configuration file; relative paths are
	// resolved against it.
	dir string
}

// Approvers names the identity whose signature approves a dependency set.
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
	kinds := 0
	if c.Approvers.GitHubWorkflow != "" {
		kinds++
		if strings.Count(c.Approvers.GitHubWorkflow, "/") < 2 {
			return fmt.Errorf(`approvers.githubWorkflow %q must be "<owner>/<repo>/<path to workflow file>"`, c.Approvers.GitHubWorkflow)
		}
	}
	if c.Approvers.Sigstore != nil {
		kinds++
		if c.Approvers.Sigstore.Issuer == "" || c.Approvers.Sigstore.Identity == "" {
			return errors.New("approvers.sigstore needs both issuer and identity")
		}
	}
	if c.Approvers.PublicKey != "" {
		kinds++
	}
	// Without an approver, ocm would accept a keyless signature from anyone.
	if kinds != 1 {
		return errors.New(`set exactly one of approvers.githubWorkflow, approvers.sigstore or approvers.publicKey`)
	}
	return nil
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
// "@acme/web" becomes "acme/web".
func sanitizePath(name string) string {
	segments := strings.Split(strings.TrimPrefix(strings.ToLower(name), "@"), "/")
	for i, segment := range segments {
		segments[i] = strings.Trim(strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return '-'
		}, segment), "-")
	}
	return strings.Join(segments, "/")
}

// Signing holds what approving needs beyond the configuration file.
type Signing struct {
	// PrivateKey is the PEM RSA private key file for a publicKey approver.
	PrivateKey string
}

// OCMConfig renders the ocm configuration for verifying approvals, or with
// signing set, for creating them. It also lets ocm use the credentials of
// "docker login" for the registry.
func (c *Config) OCMConfig(signing *Signing) ([]byte, error) {
	var configurations []any
	var consumers []any

	switch {
	case c.Approvers.PublicKey != "":
		credential := map[string]string{"type": "RSACredentials/v1", "publicKeyPEMFile": c.Path(c.Approvers.PublicKey)}
		if signing != nil {
			if signing.PrivateKey == "" {
				return nil, errors.New("approving with a publicKey approver needs the private key (--private-key or OCM_LOCK_PRIVATE_KEY)")
			}
			credential["privateKeyPEMFile"] = signing.PrivateKey
		}
		consumers = append(consumers, map[string]any{
			"identity":    map[string]string{"type": "RSA/v1alpha1", "algorithm": "RSASSA-PSS", "signature": SignatureName},
			"credentials": []any{credential},
		})
		entry := map[string]any{
			"type":      "signing.config.ocm.software/v1alpha1",
			"signature": SignatureName,
			"verifier":  map[string]string{"type": "RSASigningConfiguration/v1alpha1"},
		}
		if signing != nil {
			entry["signer"] = map[string]string{"type": "RSASigningConfiguration/v1alpha1"}
		}
		configurations = append(configurations, entry)
	default:
		issuer, identity := c.sigstoreIdentity()
		entry := map[string]any{
			"type":      "signing.config.ocm.software/v1alpha1",
			"signature": SignatureName,
			"verifier": map[string]string{
				"type":                  "SigstoreVerificationConfiguration/v1alpha1",
				"certificateOIDCIssuer": issuer,
				"certificateIdentity":   identity,
			},
		}
		if signing != nil {
			entry["signer"] = map[string]string{"type": "SigstoreSigningConfiguration/v1alpha1"}
			// In GitHub Actions the signer picks up the workflow's OIDC token
			// itself; a person signs through the interactive OIDC flow.
			if c.Approvers.Sigstore != nil {
				consumers = append(consumers, map[string]any{
					"identity":    map[string]string{"type": "SigstoreSigner/v1alpha1", "signature": SignatureName},
					"credentials": []any{map[string]string{"type": "OIDCIdentityTokenProvider/v1alpha1"}},
				})
			}
		}
		configurations = append(configurations, entry)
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

func (c *Config) sigstoreIdentity() (string, string) {
	if c.Approvers.Sigstore != nil {
		return c.Approvers.Sigstore.Issuer, c.Approvers.Sigstore.Identity
	}
	ref := c.Approvers.Ref
	if ref == "" {
		ref = "refs/heads/main"
	}
	return gitHubActionsIssuer, "https://github.com/" + c.Approvers.GitHubWorkflow + "@" + ref
}
