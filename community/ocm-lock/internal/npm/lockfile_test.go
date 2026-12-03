package npm_test

import (
	"crypto/sha512"
	"encoding/hex"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/community/ocm-lock/internal/npm"
)

func sha512Hex(s string) string {
	sum := sha512.Sum512([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestParsePackageLock(t *testing.T) {
	r := require.New(t)
	data, err := os.ReadFile("testdata/package-lock.json")
	r.NoError(err)

	packages, err := npm.ParsePackageLock(data)
	r.NoError(err)
	r.Equal([]npm.Package{
		{Name: "@babel/core", Version: "7.26.0", Resolved: "https://registry.npmjs.org/@babel/core/-/core-7.26.0.tgz", SHA512: sha512Hex("babel-core")},
		{Name: "bundler", Version: "2.0.0", Resolved: "https://registry.npmjs.org/bundler/-/bundler-2.0.0.tgz", SHA512: sha512Hex("bundler")},
		{Name: "left-pad", Version: "1.1.0", Resolved: "https://registry.npmjs.org/left-pad/-/left-pad-1.1.0.tgz", SHA512: sha512Hex("left-pad-old")},
		{Name: "left-pad", Version: "1.3.0", Resolved: "https://registry.npmjs.org/left-pad/-/left-pad-1.3.0.tgz", SHA512: sha512Hex("left-pad")},
	}, packages, "root, links and bundled entries are skipped, aliases use the real name, duplicate paths collapse")
}

func TestParsePackageLock_Rejects(t *testing.T) {
	const integrity = `"integrity": "sha512-` + `XRcglhh3p2lHAu4gFg75i5owZ3/uttIZh11iKj+W2fqc4Iu8OvwIHkDSftaw4gURo0WA2fT2ogC7BNrgcKEvAn=="`
	tests := []struct {
		name    string
		lock    string
		wantErr string
	}{
		{
			name:    "lockfile version 1",
			lock:    `{"lockfileVersion": 1, "dependencies": {}}`,
			wantErr: "lockfileVersion 1",
		},
		{
			name:    "sha1 only integrity",
			lock:    `{"lockfileVersion": 3, "packages": {"node_modules/a": {"version": "1.0.0", "resolved": "https://r/a.tgz", "integrity": "sha1-AAAAAAAAAAAAAAAAAAAAAAAAAAA="}}}`,
			wantErr: "has no sha512 hash",
		},
		{
			name:    "missing integrity",
			lock:    `{"lockfileVersion": 3, "packages": {"node_modules/a": {"version": "1.0.0", "resolved": "https://r/a.tgz"}}}`,
			wantErr: "no integrity",
		},
		{
			name:    "git dependency",
			lock:    `{"lockfileVersion": 3, "packages": {"node_modules/a": {"version": "1.0.0", "resolved": "git+ssh://git@github.com/a/a.git#abc", ` + integrity + `}}}`,
			wantErr: `resolved from "git+ssh"`,
		},
		{
			name:    "same version with two integrities",
			lock:    `{"lockfileVersion": 3, "packages": {"node_modules/a": {"version": "1.0.0", "resolved": "https://r/a.tgz", ` + integrity + `}, "node_modules/b/node_modules/a": {"version": "1.0.0", "resolved": "https://r/a.tgz", "integrity": "sha512-` + `fXvDDAvi5GD1KagXpZFe2izmQTzYbxS5ARwZlN5+165RpYbmy+KI46Zsz9I87j04sADxs18pFRLjs1ty7Hv4LQ=="}}}`,
			wantErr: "pinned to two different integrities",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := require.New(t)
			_, err := npm.ParsePackageLock([]byte(tt.lock))
			r.ErrorContains(err, tt.wantErr)
		})
	}
}
