package planner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func commitSynthetic(t *testing.T, root string, paths ...string) string {
	t.Helper()
	gitFixture(t, root, append([]string{"add", "--"}, paths...)...)
	gitFixture(t, root, "-c", "user.name=Synthetic", "-c", "user.email=synthetic@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "Update synthetic graph")
	return gitFixture(t, root, "rev-parse", "HEAD")
}

func writeUnit(t *testing.T, root string, unit catalog.Unit) {
	t.Helper()
	data, err := json.Marshal(unit)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, unit.Root+"/ci-unit.json", data)
}

func TestOldNewGraphUnionRetainsRemovedModuleEdge(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	a, b := feature("plugin-alpha", "alpha"), feature("plugin-beta", "runtime/beta")
	c, d := feature("plugin-gamma", "gamma"), feature("plugin-delta", "delta")
	units := []catalog.Unit{a, b, c, d}
	for _, u := range units {
		writeUnit(t, root, u)
	}
	writeFixture(t, root, "alpha/src/one.ts", []byte("export const one = 1;"))
	writeFixture(t, root, "runtime/beta/src/one.ts",
		[]byte(`import {one} from '../../../alpha/src/one'; export const two = one;`))
	writeFixture(t, root, "gamma/src/one.ts",
		[]byte(`import {two} from '../../runtime/beta/src/one';`))
	writeFixture(t, root, "delta/src/one.ts", []byte("export const one = 1;"))
	gitFixture(t, root, "init", "--quiet")
	opts.Base = commitSynthetic(t, root, "alpha", "runtime", "gamma", "delta")
	writeFixture(t, root, "alpha/src/one.ts", []byte("export const one = 2;"))
	writeFixture(t, root, "runtime/beta/src/one.ts", []byte("export const two = 1;"))
	opts.SHA = commitSynthetic(t, root, "alpha/src/one.ts", "runtime/beta/src/one.ts")
	writeFixture(t, root, "delta/src/one.ts", []byte("const dirty = import(variable);"))
	result, err := Plan(root, units, opts)
	expectSelection(t, result, err, "plugin-alpha-unit@linux-debian",
		"plugin-alpha-unit@windows-arm64", "plugin-beta-unit@linux-debian",
		"plugin-beta-unit@windows-arm64", "plugin-gamma-unit@linux-debian",
		"plugin-gamma-unit@windows-arm64")
	if !slices.Contains(result.Reasons, "dependency: plugin-alpha#unit -> plugin-beta#unit") {
		t.Fatalf("removed historical edge missing: %v", result.Reasons)
	}
}

func TestRenameSelectsBothRevisionOwners(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
	for _, u := range units {
		writeUnit(t, root, u)
	}
	writeFixture(t, root, "alpha/src/old.ts", []byte("export const one = 1;"))
	writeFixture(t, root, "beta/src/one.ts", []byte("export const two = 2;"))
	gitFixture(t, root, "init", "--quiet")
	opts.Base = commitSynthetic(t, root, "alpha", "beta")
	if err := os.Rename(filepath.Join(root, "alpha/src/old.ts"),
		filepath.Join(root, "beta/src/new.ts")); err != nil {
		t.Fatal(err)
	}
	opts.SHA = commitSynthetic(t, root, "alpha/src/old.ts", "beta/src/new.ts")
	result, err := Plan(root, units, opts)
	expectSelection(t, result, err, "plugin-alpha-unit@linux-debian",
		"plugin-alpha-unit@windows-arm64", "plugin-beta-unit@linux-debian",
		"plugin-beta-unit@windows-arm64")
}

func TestDeletedFeatureStillSelectsOldConsumers(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	a, b := feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")
	b.DependsOn = []string{a.ID}
	for _, u := range []catalog.Unit{a, b} {
		writeUnit(t, root, u)
		writeFixture(t, root, u.Root+"/src/one.ts", []byte("export const one = 1;"))
	}
	gitFixture(t, root, "init", "--quiet")
	opts.Base = commitSynthetic(t, root, "alpha", "beta")
	if err := os.RemoveAll(filepath.Join(root, "alpha")); err != nil {
		t.Fatal(err)
	}
	b.DependsOn = []string{}
	writeUnit(t, root, b)
	opts.SHA = commitSynthetic(t, root, "alpha", "beta/ci-unit.json")
	result, err := Plan(root, []catalog.Unit{b}, opts)
	expectSelection(t, result, err, "plugin-beta-lint@linux-debian",
		"plugin-beta-lint@windows-arm64", "plugin-beta-unit@linux-debian",
		"plugin-beta-unit@windows-arm64")
}

func TestShallowAndMissingHistorySelectFull(t *testing.T) {
	root := t.TempDir()
	u := feature("plugin-alpha", "alpha")
	writeUnit(t, root, u)
	writeFixture(t, root, "alpha/src/one.ts", nil)
	gitFixture(t, root, "init", "--quiet")
	sha := commitSynthetic(t, root, "alpha")
	clone := filepath.Join(t.TempDir(), "shallow")
	gitFixture(t, root, "clone", "--quiet", "--depth", "1", "file://"+root, clone)
	for _, opts := range []Options{{Base: sha, SHA: sha}, {Base: strings.Repeat("a", 40), SHA: sha}} {
		result, err := Plan(clone, []catalog.Unit{u}, opts)
		if err != nil || !result.FullFallback || len(result.Selected) != 4 {
			t.Fatalf("history uncertainty did not expand: %v %v", result.Reasons, err)
		}
	}
}

func TestMalformedHistoricalDescriptorRefusesEvenWithSafeCandidate(t *testing.T) {
	root := t.TempDir()
	u := feature("plugin-alpha", "alpha")
	writeFixture(t, root, "alpha/ci-unit.json", []byte(`{"schema":999}`))
	gitFixture(t, root, "init", "--quiet")
	base := commitSynthetic(t, root, "alpha")
	writeUnit(t, root, u)
	sha := commitSynthetic(t, root, "alpha/ci-unit.json")
	result, err := Plan(root, []catalog.Unit{u}, Options{Base: base, SHA: sha})
	if err == nil || result.FullFallback {
		t.Fatal("unsafe historical descriptor became full work")
	}
}
