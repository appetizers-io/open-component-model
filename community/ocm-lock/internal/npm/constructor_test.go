package npm_test

import (
	"testing"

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
