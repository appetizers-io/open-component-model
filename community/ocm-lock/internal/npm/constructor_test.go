package npm_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/community/ocm-lock/internal/npm"
)

func TestConstructor(t *testing.T) {
	r := require.New(t)
	packages := []npm.Package{
		{Name: "@babel/core", Version: "7.26.0", Resolved: "https://registry.npmjs.org/@babel/core/-/core-7.26.0.tgz", SHA512: sha512Hex("babel-core")},
	}

	data, err := npm.Constructor(npm.ComponentMeta{Name: "acme.org/web-deps", Version: "1.0.0", Provider: "acme.org"}, packages)
	r.NoError(err)
	r.JSONEq(`{"components": [{
		"name": "acme.org/web-deps",
		"version": "1.0.0",
		"provider": {"name": "acme.org"},
		"resources": [{
			"name": "babel-core",
			"version": "7.26.0",
			"extraIdentity": {"package": "@babel/core"},
			"type": "npmPackage",
			"relation": "external",
			"digest": {"hashAlgorithm": "SHA-512", "normalisationAlgorithm": "genericBlobDigest/v1", "value": "`+sha512Hex("babel-core")+`"},
			"access": {"type": "Wget/v1", "url": "https://registry.npmjs.org/@babel/core/-/core-7.26.0.tgz"}
		}]
	}]}`, string(data))

	_, err = npm.Constructor(npm.ComponentMeta{Name: "acme.org/web-deps"}, packages)
	r.ErrorContains(err, "are required")
}

func TestResourceName(t *testing.T) {
	tests := []struct {
		pkg  string
		want string
	}{
		{pkg: "left-pad", want: "left-pad"},
		{pkg: "@babel/core", want: "babel-core"},
		{pkg: "lodash.merge", want: "lodash-merge"},
		{pkg: "JSONStream", want: "jsonstream"},
		{pkg: "q", want: "npm-q"},
		{pkg: "_private", want: "private"},
	}
	for _, tt := range tests {
		t.Run(tt.pkg, func(t *testing.T) {
			r := require.New(t)
			r.Equal(tt.want, npm.ResourceName(tt.pkg))
		})
	}
}

func TestUnapproved(t *testing.T) {
	r := require.New(t)
	leftPad := npm.Package{Name: "left-pad", Version: "1.3.0", SHA512: sha512Hex("left-pad")}
	babel := npm.Package{Name: "@babel/core", Version: "7.26.0", SHA512: sha512Hex("babel-core")}
	approved := map[string]struct{}{sha512Hex("left-pad"): {}}

	r.Equal([]npm.Package{babel}, npm.Unapproved([]npm.Package{leftPad, babel}, approved))
	r.Empty(npm.Unapproved([]npm.Package{leftPad}, approved))
}

func TestCatalogConstructors(t *testing.T) {
	r := require.New(t)
	name := func(pkg string) string { return "acme.org/npm/" + npm.ResourceName(pkg) }
	pkg := npm.Package{Name: "@babel/core", Version: "7.26.0", Resolved: "https://registry.npmjs.org/@babel/core/-/core-7.26.0.tgz", SHA512: sha512Hex("babel-core")}

	data, err := npm.CatalogConstructor([]npm.Package{pkg}, name, "ocm-lock")
	r.NoError(err)
	r.Contains(string(data), `"name":"acme.org/npm/babel-core","version":"7.26.0"`)
	r.Contains(string(data), `"value":"`+sha512Hex("babel-core")+`"`)

	data, err = npm.ProjectConstructor(npm.ComponentMeta{Name: "acme.org/web-deps", Version: "1.0.0", Provider: "ocm-lock"}, []npm.Package{pkg}, name)
	r.NoError(err)
	r.JSONEq(`{"components": [{"name": "acme.org/web-deps", "version": "1.0.0", "provider": {"name": "ocm-lock"}, "resources": [],
		"componentReferences": [{"name": "babel-core", "version": "7.26.0", "extraIdentity": {"package": "@babel/core"}, "componentName": "acme.org/npm/babel-core"}]}]}`, string(data))

	issued := time.Date(2026, 12, 3, 14, 30, 0, 0, time.UTC)
	data, err = npm.RevocationConstructor(npm.ComponentMeta{Name: "acme.org/npm-revocations", Version: "1.0.0", Provider: "ocm-lock"},
		[]npm.Revocation{{Package: "evil", Version: "1.0.0", SHA512: "ab", Reason: "malicious"}}, issued)
	r.NoError(err)
	r.JSONEq(`{"components": [{"name": "acme.org/npm-revocations", "version": "1.0.0", "provider": {"name": "ocm-lock"}, "resources": [],
		"labels": [
			{"name": "ocm-lock.ocm.software/revoked", "signing": true, "value": [{"package": "evil", "version": "1.0.0", "sha512": "ab", "reason": "malicious"}]},
			{"name": "ocm-lock.ocm.software/issued", "signing": true, "value": "2026-12-03T14:30:00Z"}]}]}`, string(data))
}
