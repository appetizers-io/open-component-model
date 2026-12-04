// Package ocm runs the ocm CLI: it adds, signs and verifies component versions
// and reads the descriptor that was verified.
package ocm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
)

// verifiedMessage is the log message "ocm verify cv" writes on success. Its
// "reference" attribute pins the component version to the OCI digest of the
// artifact that was verified.
const verifiedMessage = "SIGNATURE VERIFICATION SUCCESSFUL"

// ErrNotPinned is returned when "ocm verify cv" succeeded without naming the
// artifact it verified, so the descriptor cannot be read race-free.
var ErrNotPinned = errors.New("ocm verify did not report a pinned reference")

// CLI runs an ocm binary.
type CLI struct {
	// Binary is the path or name of the ocm binary.
	Binary string
	// Configs are passed to every call as --config.
	Configs []string
	// Env is appended to the environment of every call.
	Env []string
	// Log receives the warnings and errors ocm logs, and the messages naming
	// the verifier it used, so that they reach the user even when ocm
	// succeeds. Nil discards them.
	Log io.Writer

	// logMu serialises writes to Log from concurrent ocm calls.
	logMu sync.Mutex
}

// Digest is a resource or reference digest.
type Digest struct {
	HashAlgorithm          string `json:"hashAlgorithm"`
	NormalisationAlgorithm string `json:"normalisationAlgorithm"`
	Value                  string `json:"value"`
}

// ComponentReference is a reference to another component version.
type ComponentReference struct {
	Name          string  `json:"name"`
	ComponentName string  `json:"componentName"`
	Version       string  `json:"version"`
	Digest        *Digest `json:"digest"`
}

// Label is a component label.
type Label struct {
	Name    string         `json:"name"`
	Value   jsontext.Value `json:"value"`
	Signing bool           `json:"signing"`
}

// Descriptor holds the parts of a component descriptor this tool reads.
type Descriptor struct {
	Component struct {
		Name      string  `json:"name"`
		Version   string  `json:"version"`
		Labels    []Label `json:"labels"`
		Resources []struct {
			Name   string  `json:"name"`
			Digest *Digest `json:"digest"`
		} `json:"resources"`
		References []ComponentReference `json:"componentReferences"`
	} `json:"component"`
}

// SignedLabel decodes the value of the named label into v. Only labels with
// signing set count: any other label can be changed without breaking a
// signature.
func (d *Descriptor) SignedLabel(name string, v any) error {
	for _, label := range d.Component.Labels {
		if label.Name != name {
			continue
		}
		if !label.Signing {
			return fmt.Errorf("label %s of %s:%s is not covered by the signature", name, d.Component.Name, d.Component.Version)
		}
		if err := json.Unmarshal(label.Value, v); err != nil {
			return fmt.Errorf("decoding label %s: %w", name, err)
		}
		return nil
	}
	return fmt.Errorf("%s:%s has no label %s", d.Component.Name, d.Component.Version, name)
}

// PinnedReference returns the reference of the component version that ref
// points to in repository, pinned to the digest ref records. ocm reads such a
// reference only if the component version still has that digest.
func PinnedReference(repository string, ref ComponentReference) (string, error) {
	if ref.Digest == nil || ref.Digest.Value == "" {
		return "", fmt.Errorf("reference %s to %s:%s has no digest", ref.Name, ref.ComponentName, ref.Version)
	}
	normalisation := strings.ReplaceAll(ref.Digest.NormalisationAlgorithm, "/", ".")
	hash := strings.ToLower(strings.ReplaceAll(ref.Digest.HashAlgorithm, "-", ""))
	return fmt.Sprintf("%s@%s+%s:%s", Reference(repository, ref.ComponentName, ref.Version), normalisation, hash, ref.Digest.Value), nil
}

// VerifiedDescriptors verifies each reference with the named signature and
// returns their descriptors and errors in the same order, running up to limit
// ocm calls at once.
func (c *CLI) VerifiedDescriptors(ctx context.Context, references []string, signature string, limit int) ([]*Descriptor, []error) {
	descriptors := make([]*Descriptor, len(references))
	errs := make([]error, len(references))
	slots := make(chan struct{}, limit)
	var wg sync.WaitGroup
	for i, reference := range references {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			descriptors[i], errs[i] = c.VerifiedDescriptor(ctx, reference, signature)
		}()
	}
	wg.Wait()
	return descriptors, errs
}

// Reference returns the ocm reference of a component version in a repository.
func Reference(repository, component, version string) string {
	return repository + "//" + component + ":" + version
}

// LatestVersion returns the highest version of component in repository.
func (c *CLI) LatestVersion(ctx context.Context, repository, component string) (string, error) {
	desc, err := c.descriptor(ctx, repository+"//"+component, "--latest")
	if err != nil {
		return "", fmt.Errorf("finding the latest approval of %s in %s: %w", component, repository, err)
	}
	return desc.Component.Version, nil
}

// Add constructs the component version described by constructor in repository.
func (c *CLI) Add(ctx context.Context, repository, constructor string) error {
	if _, _, err := c.run(ctx, "add", "component-version", "--repository", repository, "--constructor", constructor); err != nil {
		return fmt.Errorf("adding component version: %w", err)
	}
	return nil
}

// Sign signs the component version at reference with the named signature.
func (c *CLI) Sign(ctx context.Context, reference, signature string) error {
	if _, _, err := c.run(ctx, "sign", "component-version", reference, "--signature", signature); err != nil {
		return fmt.Errorf("signing %s: %w", reference, err)
	}
	return nil
}

// VerifiedDescriptor verifies the signatures of the component version at
// reference (all of them, or only the named one) and returns the descriptor
// read from the artifact that was verified. Reading it by the pinned OCI
// digest that verify reports means a tag moved in between cannot swap in an
// unverified descriptor.
func (c *CLI) VerifiedDescriptor(ctx context.Context, reference, signature string) (*Descriptor, error) {
	args := []string{"verify", "component-version", reference}
	if signature != "" {
		args = append(args, "--signature", signature)
	}
	_, stderr, err := c.run(ctx, args...)
	if err != nil {
		return nil, fmt.Errorf("verifying %s: %w", reference, err)
	}
	pinned, err := pinnedReference(stderr)
	if err != nil {
		return nil, err
	}
	desc, err := c.descriptor(ctx, pinned)
	if err != nil {
		return nil, fmt.Errorf("reading verified component version %s: %w", pinned, err)
	}
	return desc, nil
}

func (c *CLI) descriptor(ctx context.Context, reference string, flags ...string) (*Descriptor, error) {
	stdout, _, err := c.run(ctx, append([]string{"get", "component-version", reference, "--output", "json"}, flags...)...)
	if err != nil {
		return nil, err
	}
	var descriptors []Descriptor
	if err := json.Unmarshal(stdout, &descriptors); err != nil {
		return nil, fmt.Errorf("parsing component version %s: %w", reference, err)
	}
	if len(descriptors) != 1 {
		return nil, fmt.Errorf("expected one component version for %s, got %d", reference, len(descriptors))
	}
	return &descriptors[0], nil
}

type logRecord struct {
	Level     string `json:"level"`
	Msg       string `json:"msg"`
	Reference string `json:"reference"`
	Error     string `json:"error"`
}

func parseLogs(logs []byte, visit func(logRecord)) error {
	scanner := bufio.NewScanner(bytes.NewReader(logs))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		var record logRecord
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			continue
		}
		visit(record)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("reading ocm logs: %w", err)
	}
	return nil
}

func pinnedReference(logs []byte) (string, error) {
	var pinned string
	var found bool
	if err := parseLogs(logs, func(record logRecord) {
		if record.Msg == verifiedMessage {
			found, pinned = true, record.Reference
		}
	}); err != nil {
		return "", err
	}
	if found && pinned == "" {
		// Only OCI and CTF repositories report one.
		return "", fmt.Errorf("%w: use an OCI or CTF repository", ErrNotPinned)
	}
	if !found {
		return "", ErrNotPinned
	}
	return pinned, nil
}

// forward writes the log records the user must see to c.Log.
func (c *CLI) forward(logs []byte) {
	if c.Log == nil {
		return
	}
	c.logMu.Lock()
	defer c.logMu.Unlock()
	_ = parseLogs(logs, func(record logRecord) {
		show := record.Level == "WARN" || record.Level == "ERROR" ||
			strings.Contains(record.Msg, "verifier")
		if !show {
			return
		}
		line := "ocm: " + record.Level + " " + record.Msg
		if record.Error != "" {
			line += ": " + record.Error
		}
		_, _ = fmt.Fprintln(c.Log, line)
	})
}

func (c *CLI) run(ctx context.Context, args ...string) ([]byte, []byte, error) {
	full := make([]string, 0, len(args)+6+2*len(c.Configs))
	full = append(full, args...)
	for _, config := range c.Configs {
		full = append(full, "--config", config)
	}
	// Last, so that they win over anything in the configuration.
	full = append(full, "--logformat", "json", "--loglevel", "info", "--logoutput", "stderr")
	cmd := exec.CommandContext(ctx, c.Binary, full...) //nolint:gosec // G204: running the ocm binary the user named is the purpose
	cmd.Env = append(cmd.Environ(), c.Env...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	c.forward(stderr.Bytes())
	if err != nil {
		return nil, nil, fmt.Errorf("%s %s: %w: %s", c.Binary, args[0], err, lastLine(stderr.String()))
	}
	return stdout.Bytes(), stderr.Bytes(), nil
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return lines[len(lines)-1]
}

// SHA512Digests returns the hex SHA-512 digests of the descriptor's resources
// that were taken over the plain resource bytes (genericBlobDigest/v1).
func (d *Descriptor) SHA512Digests() map[string]struct{} {
	digests := make(map[string]struct{}, len(d.Component.Resources))
	for _, resource := range d.Component.Resources {
		digest := resource.Digest
		if digest == nil || digest.NormalisationAlgorithm != "genericBlobDigest/v1" {
			continue
		}
		// "sha512" is the legacy spelling older descriptors still carry.
		if !strings.EqualFold(digest.HashAlgorithm, "SHA-512") && !strings.EqualFold(digest.HashAlgorithm, "sha512") {
			continue
		}
		value := strings.ToLower(digest.Value)
		if _, encoded, ok := strings.Cut(value, ":"); ok {
			value = encoded
		}
		digests[value] = struct{}{}
	}
	return digests
}
