// Command ocm-lock approves the npm dependencies of a project with a signature
// and checks in CI that the lockfile installs only approved packages.
//
// A project describes the approval in .ocm-lock.json next to its
// package-lock.json:
//
//	{
//	  "registry": "ghcr.io/acme/approved-deps",
//	  "approvers": {"githubWorkflow": "acme/dependency-approvals/.github/workflows/approve.yml"}
//	}
//
// Approve the current lockfile (for example in that workflow):
//
//	ocm-lock approve
//
// Check the lockfile, for example in CI before npm ci:
//
//	ocm-lock check
//
// For an organisation with its own registry, a "catalog" in the
// configuration splits approval in two: the catalog approvers (security)
// approve each package once with "ocm-lock catalog approve", and a project's
// approval only references catalog packages by digest. "ocm-lock catalog
// revoke" revokes a package for every project at once through a signed
// revocation list, which only ever gets new versions and must be re-issued
// within maxAge ("ocm-lock catalog refresh"), so nothing published is ever
// modified.
//
// Every approval is an OCM component version in the registry. Each package
// the lockfile installs is a resource whose digest is the SHA-512 integrity
// npm checks on install, and the approval signature covers those digests.
// ocm-lock runs the ocm CLI for all of it: it never checks a signature itself,
// but turns the approver into the ocm verifier configuration. Approving needs
// an ocm CLI whose wget digest processor verifies pinned SHA-512 digests.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"ocm.software/open-component-model/community/ocm-lock/internal/config"
	"ocm.software/open-component-model/community/ocm-lock/internal/npm"
	"ocm.software/open-component-model/community/ocm-lock/internal/ocm"
)

const usage = `Usage:
  ocm-lock check   [--config-file .ocm-lock.json] [--ocm ocm]
  ocm-lock approve [--config-file .ocm-lock.json] [--ocm ocm] [--private-key key.pem] [--version v]

With a catalog in the configuration (for the catalog approvers):
  ocm-lock catalog approve [flags]                      add the lockfile's new packages to the catalog
  ocm-lock catalog revoke  [flags] --reason r <name@version>
  ocm-lock catalog refresh [flags]                      re-issue the revocation list before maxAge runs out
`

// errUsage marks errors that are answered with the usage text.
var errUsage = errors.New("invalid usage")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		if errors.Is(err, errUsage) {
			fmt.Fprint(os.Stderr, usage)
			os.Exit(2)
		}
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: expected a command", errUsage)
	}
	switch args[0] {
	case "check":
		return runCheck(ctx, args[1:], stdout, stderr)
	case "approve":
		return runApprove(ctx, args[1:], stdout, stderr)
	case "catalog":
		return runCatalog(ctx, args[1:], stdout, stderr)
	default:
		return fmt.Errorf("%w: unknown command %q", errUsage, args[0])
	}
}

// commonFlags are the flags every command takes.
type commonFlags struct {
	configFile string
	binary     string
}

func (f *commonFlags) register(flags *flag.FlagSet) {
	flags.StringVar(&f.configFile, "config-file", config.FileName, "ocm-lock configuration file")
	flags.StringVar(&f.binary, "ocm", "ocm", "ocm binary to run")
}

// session is a loaded configuration with the ocm CLI configured for it.
type session struct {
	cfg       *config.Config
	cli       *ocm.CLI
	component string
	packages  []npm.Package
	cleanup   func()
}

func newSession(common commonFlags, signing *config.Signing, stderr io.Writer) (*session, error) {
	cfg, err := config.Load(common.configFile)
	if err != nil {
		return nil, err
	}
	// Parse the lockfile before contacting the registry, so a malformed one fails fast.
	packages, err := readLockfile(cfg.LockfilePath())
	if err != nil {
		return nil, err
	}
	component, err := cfg.ComponentName()
	if err != nil {
		return nil, err
	}
	ocmConfig, err := cfg.OCMConfig(signing)
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "ocm-lock-")
	if err != nil {
		return nil, fmt.Errorf("creating temporary directory: %w", err)
	}
	cleanup := func() {
		if err := os.RemoveAll(dir); err != nil {
			_, _ = fmt.Fprintln(stderr, "warning: removing", dir, "failed:", err)
		}
	}
	configPath := filepath.Join(dir, "ocmconfig.json")
	if err := os.WriteFile(configPath, ocmConfig, 0o600); err != nil {
		cleanup()
		return nil, fmt.Errorf("writing ocm configuration: %w", err)
	}
	return &session{
		cfg:       cfg,
		cli:       &ocm.CLI{Binary: common.binary, Configs: []string{configPath}, Log: stderr},
		component: component,
		packages:  packages,
		cleanup:   cleanup,
	}, nil
}

func runCheck(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var common commonFlags
	common.register(flags)
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("%w: check takes no arguments", errUsage)
	}

	s, err := newSession(common, nil, stderr)
	if err != nil {
		return err
	}
	defer s.cleanup()
	if s.cfg.Catalog != nil {
		return s.checkCatalog(ctx, stdout)
	}
	return s.checkFlat(ctx, stdout)
}

// latestApproval verifies the newest approval of the project.
func (s *session) latestApproval(ctx context.Context) (string, *ocm.Descriptor, error) {
	version, err := s.cli.LatestVersion(ctx, s.cfg.Registry, s.component)
	if err != nil {
		return "", nil, fmt.Errorf("%w (run \"ocm-lock approve\" to create the first approval)", err)
	}
	desc, err := s.cli.VerifiedDescriptor(ctx, ocm.Reference(s.cfg.Registry, s.component, version), config.SignatureName)
	if err != nil {
		return "", nil, err
	}
	return version, desc, nil
}

func (s *session) checkFlat(ctx context.Context, stdout io.Writer) error {
	version, desc, err := s.latestApproval(ctx)
	if err != nil {
		return err
	}
	return s.report(stdout, version, npm.Unapproved(s.packages, desc.SHA512Digests()))
}

// report fails with the packages that are missing from an approval, or
// confirms that all are approved.
func (s *session) report(stdout io.Writer, version string, missing []npm.Package) error {
	if len(missing) > 0 {
		var list strings.Builder
		for _, pkg := range missing {
			list.WriteString("\n  " + pkg.String())
		}
		return fmt.Errorf("%d of %d packages in %s are not approved (latest approval: %s):%s\nrun \"ocm-lock approve\" after review to approve them",
			len(missing), len(s.packages), s.cfg.Lockfile, version, list.String())
	}
	if _, err := fmt.Fprintf(stdout, "all %d packages in %s are approved (approval %s)\n", len(s.packages), s.cfg.Lockfile, version); err != nil {
		return fmt.Errorf("writing result: %w", err)
	}
	return nil
}

func runApprove(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("approve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var common commonFlags
	common.register(flags)
	privateKey := flags.String("private-key", os.Getenv("OCM_LOCK_PRIVATE_KEY"), "PEM RSA private key for a publicKey approver (default $OCM_LOCK_PRIVATE_KEY)")
	version := flags.String("version", "", "version of the approval (default: derived from the current UTC time)")
	if err := flags.Parse(args); err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("%w: approve takes no arguments", errUsage)
	}
	if *version == "" {
		*version = timeVersion(time.Now())
	}

	s, err := newSession(common, &config.Signing{Role: config.RoleProject, PrivateKey: *privateKey}, stderr)
	if err != nil {
		return err
	}
	defer s.cleanup()

	var data []byte
	if s.cfg.Catalog != nil {
		data, err = s.projectConstructor(ctx, *version)
	} else {
		data, err = npm.Constructor(npm.ComponentMeta{Name: s.component, Version: *version, Provider: "ocm-lock"}, s.packages)
	}
	if err != nil {
		return err
	}
	// ocm downloads every tarball, or resolves every catalog reference, here
	// and fails unless it matches the lockfile.
	if err := s.add(ctx, s.cfg.Registry, data); err != nil {
		return err
	}
	reference := ocm.Reference(s.cfg.Registry, s.component, *version)
	if err := s.cli.Sign(ctx, reference, config.SignatureName); err != nil {
		return err
	}
	// Signing does not know who the approvers are, so a wrong key or OIDC
	// identity would still produce a signature; check right away so that
	// mistake surfaces here instead of in every later check.
	verify := s.checkFlat
	if s.cfg.Catalog != nil {
		verify = s.checkCatalog
	}
	if err := verify(ctx, io.Discard); err != nil {
		return fmt.Errorf("%s was created, but check rejects it: %w", reference, err)
	}
	if _, err := fmt.Fprintf(stdout, "approved %d packages in %s as %s\n", len(s.packages), s.cfg.Lockfile, reference); err != nil {
		return fmt.Errorf("writing result: %w", err)
	}
	return nil
}

// add writes a constructor to a temporary file and adds its component
// versions to repository.
func (s *session) add(ctx context.Context, repository string, constructor []byte) error {
	dir, err := os.MkdirTemp("", "ocm-lock-constructor-")
	if err != nil {
		return fmt.Errorf("creating temporary directory: %w", err)
	}
	defer func() {
		if err := os.RemoveAll(dir); err != nil {
			_, _ = fmt.Fprintln(s.cli.Log, "warning: removing", dir, "failed:", err)
		}
	}()
	path := filepath.Join(dir, "component-constructor.yaml")
	if err := os.WriteFile(path, constructor, 0o600); err != nil {
		return fmt.Errorf("writing constructor: %w", err)
	}
	return s.cli.Add(ctx, repository, path)
}

// timeVersion derives an approval version from t: the UTC date and the second
// of the day, such as 20261203.52200.0. Later approvals sort higher, which is
// what "check" relies on to find the latest one.
func timeVersion(t time.Time) string {
	t = t.UTC()
	seconds := t.Hour()*3600 + t.Minute()*60 + t.Second()
	return fmt.Sprintf("%s.%d.0", t.Format("20060102"), seconds)
}

func readLockfile(path string) ([]npm.Package, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading lockfile: %w", err)
	}
	packages, err := npm.ParsePackageLock(data)
	if err != nil {
		return nil, fmt.Errorf("parsing lockfile %s: %w", path, err)
	}
	return packages, nil
}
