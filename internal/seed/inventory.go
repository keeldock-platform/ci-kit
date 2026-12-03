package seed

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/keeldock-platform/ci-kit/internal/config"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
)

// Package is one independently reviewed public registry tuple, never a workspace/git source.
type Package struct {
	Registry string   `json:"registry"`
	Package  string   `json:"package"`
	Version  string   `json:"version"`
	Checksum string   `json:"checksum"`
	Features []string `json:"features"`
}

// File is an encrypted inventory member. Only checksum-named registry archives are permitted.
type File struct {
	Path     string   `json:"path"`
	Bytes    int64    `json:"bytes"`
	SHA256   string   `json:"sha256"`
	Registry string   `json:"registry"`
	Package  string   `json:"package"`
	Version  string   `json:"version"`
	Checksum string   `json:"checksum"`
	Features []string `json:"features"`
}

// Manifest is private and encrypted; never publish a raw identity or recipe digest.
type Manifest struct {
	Schema           string          `json:"schema"`
	Identity         json.RawMessage `json:"identity"`
	RecipeCommitment string          `json:"recipe_commitment"`
	Files            []File          `json:"files"`
}

// InventoryExpectation comes from current independently resolved locks/recipe and HMAC custody.
type InventoryExpectation struct {
	Identity         json.RawMessage
	RecipeCommitment string
	Packages         []Package
}

var packageName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
var versionName = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
var featureName = regexp.MustCompile(`^[A-Za-z0-9_+./:-]{1,128}$`)

func packageKey(value Package) string {
	return value.Registry + "\x00" + value.Package + "\x00" + value.Version
}

func validPackage(value Package) bool {
	if value.Registry != "crates.io" || !packageName.MatchString(value.Package) ||
		len(value.Version) > 128 || !versionName.MatchString(value.Version) ||
		!protocol.Digest(value.Checksum) || value.Features == nil || len(value.Features) > 64 ||
		!slices.IsSorted(value.Features) {
		return false
	}
	for index, feature := range value.Features {
		if !featureName.MatchString(feature) || index > 0 && value.Features[index-1] == feature {
			return false
		}
	}
	return true
}

// ValidateInventory binds every allowed member before any archive bytes are written.
func ValidateInventory(raw []byte, expected InventoryExpectation) (Manifest, error) {
	var manifest Manifest
	if config.Decode(raw, &manifest, MaxManifest) != nil || manifest.Schema != "seed-v1" ||
		len(manifest.Files) < 1 || len(manifest.Files) >= MaxMembers ||
		len(manifest.Files) != len(expected.Packages) ||
		!EqualCommitment(manifest.RecipeCommitment, expected.RecipeCommitment) {
		return Manifest{}, ErrSecurity
	}
	canonical, err := encode(manifest, MaxManifest)
	identity, identityError := Canonical(expected.Identity, MaxManifest)
	if err != nil || identityError != nil || !bytes.Equal(canonical, raw) ||
		!bytes.Equal(identity, expected.Identity) || !bytes.Equal(manifest.Identity, expected.Identity) {
		return Manifest{}, ErrSecurity
	}
	allowed := map[string]Package{}
	for _, value := range expected.Packages {
		key := packageKey(value)
		if !validPackage(value) {
			return Manifest{}, ErrSecurity
		}
		if _, exists := allowed[key]; exists {
			return Manifest{}, ErrSecurity
		}
		allowed[key] = value
	}
	seen := map[string]bool{}
	var total int64
	for index, file := range manifest.Files {
		value := Package{file.Registry, file.Package, file.Version, file.Checksum, file.Features}
		want, exists := allowed[packageKey(value)]
		if !exists || !validPackage(value) || seen[file.Path] || file.Bytes < 1 || file.Bytes > MaxCrate ||
			file.Path != "registry/"+file.Checksum+".crate" || file.SHA256 != file.Checksum ||
			value.Checksum != want.Checksum || !slices.Equal(value.Features, want.Features) ||
			index > 0 && manifest.Files[index-1].Path >= file.Path {
			return Manifest{}, ErrSecurity
		}
		seen[file.Path] = true
		total += file.Bytes
		if total > MaxExpanded {
			return Manifest{}, ErrSecurity
		}
	}
	return manifest, nil
}
