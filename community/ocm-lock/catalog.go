package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"ocm.software/open-component-model/community/ocm-lock/internal/config"
	"ocm.software/open-component-model/community/ocm-lock/internal/npm"
	"ocm.software/open-component-model/community/ocm-lock/internal/ocm"
)

// parallelism is how many ocm calls run at once for catalog packages.
const parallelism = 8

var (
	// errNoRevocationList marks a catalog that has no revocation list yet.
	errNoRevocationList = errors.New("the catalog has no revocation list")
	// errRevocationsExpired marks a revocation list older than maxAge.
	errRevocationsExpired = errors.New("the revocation list has expired")
)

// checkCatalog checks the lockfile against the newest project approval in
// catalog mode. The project signature pins each catalog package by digest;
// every package must also carry the catalog signature and must not be on a
// revocation list that is younger than maxAge.
func (s *session) checkCatalog(ctx context.Context, stdout io.Writer) error {
	version, desc, err := s.latestApproval(ctx)
	if err != nil {
		return err
	}
	revoked, err := s.revocations(ctx, true)
	if err != nil {
		return err
	}

	prefix := strings.TrimSuffix(s.cfg.Catalog.Prefix, "/") + "/"
	references := make([]string, 0, len(desc.Component.References))
	for _, ref := range desc.Component.References {
		// The project signer may only point into the catalog.
		if !strings.HasPrefix(ref.ComponentName, prefix) {
			return fmt.Errorf("approval %s references %s outside the catalog %s", version, ref.ComponentName, prefix)
		}
		pinned, err := ocm.PinnedReference(s.cfg.Catalog.Registry, ref)
		if err != nil {
			return err
		}
		references = append(references, pinned)
	}
	descriptors, errs := s.cli.VerifiedDescriptors(ctx, references, config.CatalogSignatureName, parallelism)
	approved := map[string]struct{}{}
	for i, d := range descriptors {
		if errs[i] != nil {
			return fmt.Errorf("catalog package of approval %s: %w", version, errs[i])
		}
		for digest := range d.SHA512Digests() {
			approved[digest] = struct{}{}
		}
	}

	if hits := revokedPackages(s.packages, revoked); len(hits) > 0 {
		return fmt.Errorf("%d of %d packages in %s are revoked in the catalog:\n  %s\nremove or upgrade them, then run \"ocm-lock approve\"",
			len(hits), len(s.packages), s.cfg.Lockfile, strings.Join(hits, "\n  "))
	}
	return s.report(stdout, version, npm.Unapproved(s.packages, approved))
}

// revokedPackages lists the packages that are revoked, with the reason.
func revokedPackages(packages []npm.Package, revoked map[string]npm.Revocation) []string {
	var hits []string
	for _, pkg := range packages {
		if r, ok := revoked[pkg.SHA512]; ok {
			hits = append(hits, fmt.Sprintf("%s: %s", pkg, r.Reason))
		}
	}
	return hits
}

// revocations returns the revoked packages by SHA-512 from the newest
// revocation list, which must carry the catalog signature and be younger than
// maxAge. Without required, a catalog without any list yet counts as empty.
func (s *session) revocations(ctx context.Context, required bool) (map[string]npm.Revocation, error) {
	list, _, err := s.revocationList(ctx)
	switch {
	case err == nil:
	case !required && (errors.Is(err, errNoRevocationList) || errors.Is(err, errRevocationsExpired)):
		// Adding packages to the catalog still honours an expired list.
	default:
		return nil, err
	}
	revoked := make(map[string]npm.Revocation, len(list))
	for _, r := range list {
		revoked[r.SHA512] = r
	}
	return revoked, nil
}

// revocationList reads and checks the newest revocation list.
func (s *session) revocationList(ctx context.Context) ([]npm.Revocation, time.Time, error) {
	catalog := s.cfg.Catalog
	component := catalog.RevocationsComponent()
	version, err := s.cli.LatestVersion(ctx, catalog.Registry, component)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("%w: %w (the catalog approvers create it with \"ocm-lock catalog refresh\")", errNoRevocationList, err)
	}
	desc, err := s.cli.VerifiedDescriptor(ctx, ocm.Reference(catalog.Registry, component, version), config.CatalogSignatureName)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("revocation list: %w", err)
	}
	var issuedText string
	if err := desc.SignedLabel(npm.LabelIssued, &issuedText); err != nil {
		return nil, time.Time{}, err
	}
	issued, err := time.Parse(time.RFC3339, issuedText)
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("revocation list %s: parsing issue time: %w", version, err)
	}
	var list []npm.Revocation
	if err := desc.SignedLabel(npm.LabelRevoked, &list); err != nil {
		return nil, time.Time{}, err
	}
	// A registry that hides newer lists can only serve old ones, so an old list
	// does not count. Its entries are still returned for refresh and revoke,
	// which re-issue it.
	if age := time.Since(issued); age > catalog.MaxAgeDuration() {
		return list, issued, fmt.Errorf("%w: %s was issued %s ago, longer than maxAge %s; the catalog approvers must run \"ocm-lock catalog refresh\"",
			errRevocationsExpired, version, age.Round(time.Minute), catalog.MaxAgeDuration())
	}
	return list, issued, nil
}

// currentRevocations returns the entries of the newest list for re-issuing:
// an expired list still counts, a missing one is empty.
func (s *session) currentRevocations(ctx context.Context) ([]npm.Revocation, error) {
	list, _, err := s.revocationList(ctx)
	if err != nil && !errors.Is(err, errNoRevocationList) && !errors.Is(err, errRevocationsExpired) {
		return nil, err
	}
	return list, nil
}

// catalogPackages reads the catalog component version of every package,
// verified with the catalog signature. A package missing from the catalog has
// a nil descriptor and its error.
func (s *session) catalogPackages(ctx context.Context, packages []npm.Package) ([]*ocm.Descriptor, []error) {
	references := make([]string, 0, len(packages))
	for _, pkg := range packages {
		references = append(references, ocm.Reference(s.cfg.Catalog.Registry, s.cfg.Catalog.PackageComponent(pkg.Name), pkg.Version))
	}
	return s.cli.VerifiedDescriptors(ctx, references, config.CatalogSignatureName, parallelism)
}

// projectConstructor renders the project's approval in catalog mode. Every
// package must already be in the catalog with the bytes the lockfile pins and
// must not be revoked.
func (s *session) projectConstructor(ctx context.Context, version string) ([]byte, error) {
	revoked, err := s.revocations(ctx, true)
	if err != nil {
		return nil, err
	}
	if hits := revokedPackages(s.packages, revoked); len(hits) > 0 {
		return nil, fmt.Errorf("the lockfile uses revoked packages:\n  %s", strings.Join(hits, "\n  "))
	}
	descriptors, errs := s.catalogPackages(ctx, s.packages)
	var missing, conflicting []string
	for i, pkg := range s.packages {
		switch {
		case errs[i] != nil:
			missing = append(missing, pkg.String())
		case !hasDigest(descriptors[i], pkg.SHA512):
			conflicting = append(conflicting, pkg.String())
		}
	}
	if len(conflicting) > 0 {
		return nil, fmt.Errorf("the lockfile pins other bytes than the catalog for:\n  %s", strings.Join(conflicting, "\n  "))
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%d packages are not approved in the catalog yet (the catalog approvers add them with \"ocm-lock catalog approve\"):\n  %s",
			len(missing), strings.Join(missing, "\n  "))
	}
	return npm.ProjectConstructor(npm.ComponentMeta{Name: s.component, Version: version, Provider: "ocm-lock"}, s.packages, s.cfg.Catalog.PackageComponent)
}

func hasDigest(d *ocm.Descriptor, sha512 string) bool {
	_, ok := d.SHA512Digests()[sha512]
	return ok
}

func runCatalog(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: expected \"catalog approve\", \"catalog revoke\" or \"catalog refresh\"", errUsage)
	}
	flags := flag.NewFlagSet("catalog "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	var common commonFlags
	common.register(flags)
	privateKey := flags.String("private-key", os.Getenv("OCM_LOCK_PRIVATE_KEY"), "PEM RSA private key for a publicKey catalog approver (default $OCM_LOCK_PRIVATE_KEY)")
	reason := flags.String("reason", "", "why the package is revoked (catalog revoke)")
	positional, err := parseInterspersed(flags, args[1:])
	if err != nil {
		return fmt.Errorf("%w: %w", errUsage, err)
	}

	s, err := newSession(common, &config.Signing{Role: config.RoleCatalog, PrivateKey: *privateKey}, stderr)
	if err != nil {
		return err
	}
	defer s.cleanup()
	if s.cfg.Catalog == nil {
		return fmt.Errorf(`%s has no "catalog"`, common.configFile)
	}

	switch args[0] {
	case "approve":
		if len(positional) != 0 {
			return fmt.Errorf("%w: catalog approve takes no arguments", errUsage)
		}
		return s.catalogApprove(ctx, stdout)
	case "revoke":
		if len(positional) != 1 || *reason == "" {
			return fmt.Errorf("%w: catalog revoke takes one <name@version> and --reason", errUsage)
		}
		return s.catalogRevoke(ctx, positional[0], *reason, stdout)
	case "refresh":
		if len(positional) != 0 {
			return fmt.Errorf("%w: catalog refresh takes no arguments", errUsage)
		}
		list, err := s.currentRevocations(ctx)
		if err != nil {
			return err
		}
		return s.publishRevocations(ctx, list, stdout)
	default:
		return fmt.Errorf("%w: unknown catalog command %q", errUsage, args[0])
	}
}

// parseInterspersed parses flags that may come before or after positional
// arguments, as in "catalog revoke evil@1.0.0 --reason ...", and returns the
// positional ones.
func parseInterspersed(flags *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := flags.Parse(args); err != nil {
			return nil, err
		}
		if flags.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, flags.Arg(0))
		args = flags.Args()[1:]
	}
}

// catalogApprove adds every package of the lockfile that is not in the
// catalog yet, signed by the catalog approvers.
func (s *session) catalogApprove(ctx context.Context, stdout io.Writer) error {
	revoked, err := s.revocations(ctx, false)
	if err != nil {
		return err
	}
	if hits := revokedPackages(s.packages, revoked); len(hits) > 0 {
		return fmt.Errorf("refusing to approve revoked packages:\n  %s", strings.Join(hits, "\n  "))
	}
	descriptors, errs := s.catalogPackages(ctx, s.packages)
	var added []npm.Package
	for i, pkg := range s.packages {
		if errs[i] == nil {
			if !hasDigest(descriptors[i], pkg.SHA512) {
				return fmt.Errorf("the catalog already has %s with other bytes than the lockfile pins", pkg)
			}
			continue
		}
		added = append(added, pkg)
	}
	if len(added) > 0 {
		data, err := npm.CatalogConstructor(added, s.cfg.Catalog.PackageComponent, "ocm-lock")
		if err != nil {
			return err
		}
		// ocm downloads every tarball here and fails unless it matches the lockfile's integrity.
		if err := s.add(ctx, s.cfg.Catalog.Registry, data); err != nil {
			return err
		}
		// One at a time: a CTF catalog is a single archive.
		for _, pkg := range added {
			if err := s.cli.Sign(ctx, ocm.Reference(s.cfg.Catalog.Registry, s.cfg.Catalog.PackageComponent(pkg.Name), pkg.Version), config.CatalogSignatureName); err != nil {
				return err
			}
		}
		_, errs := s.catalogPackages(ctx, added)
		if err := errors.Join(errs...); err != nil {
			return fmt.Errorf("packages were added, but do not verify with the catalog approvers: %w", err)
		}
	}
	if _, err := fmt.Fprintf(stdout, "added %d packages to the catalog, %d were approved already\n", len(added), len(s.packages)-len(added)); err != nil {
		return fmt.Errorf("writing result: %w", err)
	}
	return nil
}

// catalogRevoke publishes a new revocation list that adds name@version.
func (s *session) catalogRevoke(ctx context.Context, nameVersion, reason string, stdout io.Writer) error {
	at := strings.LastIndex(nameVersion, "@")
	if at <= 0 {
		return fmt.Errorf("%w: %q is not <name@version>", errUsage, nameVersion)
	}
	pkg := npm.Package{Name: nameVersion[:at], Version: nameVersion[at+1:]}
	descriptors, errs := s.catalogPackages(ctx, []npm.Package{pkg})
	if errs[0] != nil {
		return fmt.Errorf("reading %s from the catalog: %w", pkg, errs[0])
	}
	list, err := s.currentRevocations(ctx)
	if err != nil {
		return err
	}
	for digest := range descriptors[0].SHA512Digests() {
		if !slices.ContainsFunc(list, func(r npm.Revocation) bool { return r.SHA512 == digest }) {
			list = append(list, npm.Revocation{Package: pkg.Name, Version: pkg.Version, SHA512: digest, Reason: reason})
		}
	}
	return s.publishRevocations(ctx, list, stdout)
}

// publishRevocations issues a new, signed version of the revocation list.
func (s *session) publishRevocations(ctx context.Context, list []npm.Revocation, stdout io.Writer) error {
	now := time.Now()
	catalog := s.cfg.Catalog
	version := timeVersion(now)
	data, err := npm.RevocationConstructor(npm.ComponentMeta{Name: catalog.RevocationsComponent(), Version: version, Provider: "ocm-lock"}, list, now)
	if err != nil {
		return err
	}
	if err := s.add(ctx, catalog.Registry, data); err != nil {
		return err
	}
	if err := s.cli.Sign(ctx, ocm.Reference(catalog.Registry, catalog.RevocationsComponent(), version), config.CatalogSignatureName); err != nil {
		return err
	}
	if _, _, err := s.revocationList(ctx); err != nil {
		return fmt.Errorf("revocation list %s was published, but check rejects it: %w", version, err)
	}
	if _, err := fmt.Fprintf(stdout, "issued revocation list %s with %d revoked packages, valid for %s\n", version, len(list), catalog.MaxAgeDuration()); err != nil {
		return fmt.Errorf("writing result: %w", err)
	}
	return nil
}
