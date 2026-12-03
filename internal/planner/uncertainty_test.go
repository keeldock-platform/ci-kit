package planner

import (
	"context"
	"reflect"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestPartialImportAndCargoGraphsBroadenToFull(t *testing.T) {
	opts := nxOptions(t)
	for _, source := range []string{`const module = import(variable);`,
		`import {one} from '../absent';`, `import {one} from '@sample/undeclared';`} {
		root := t.TempDir()
		units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
		writeFixture(t, root, "alpha/src/one.ts", []byte(source))
		result, err := Select(root, units, []string{"alpha/src/one.ts"}, opts)
		if err != nil || !result.FullFallback || len(result.Selected) != 8 {
			t.Fatalf("partial graph became narrow: %v %v", result.Reasons, err)
		}
	}
	root := t.TempDir()
	writeFixture(t, root, "alpha/Cargo.toml",
		[]byte("[package]\nname='alpha'\nversion='0.1.0'\n[dependencies]\nabsent={path='../absent'}\n"))
	writeFixture(t, root, "alpha/src/lib.rs", nil)
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
	result, err := Select(root, units, []string{"alpha/src/lib.rs"}, opts)
	if err != nil || !result.FullFallback || len(result.Selected) != 8 {
		t.Fatalf("unresolved locked Cargo graph became narrow: %v %v", result.Reasons, err)
	}
}

func TestPeerRootCollisionIsNotNestedOwnership(t *testing.T) {
	root := t.TempDir()
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "alpha")}
	_, reason := projectMetadata(context.Background(), root, units)
	if reason != "overlapping feature roots" {
		t.Fatalf("peer collision accepted: %s", reason)
	}
	if _, err := Select(root, units, []string{"alpha/src/one.ts"}, Options{}); err == nil {
		t.Fatal("peer root collision became duplicate full execution")
	}
	units[1].Root = "beta"
	if _, err := Select(root, units, []string{"alpha/src/one.ts"}, Options{}); err == nil {
		t.Fatal("peer path overlap became duplicate execution")
	}
}

func TestExactDirectAndDependencyReasonChains(t *testing.T) {
	p := nxProjection{Scopes: map[string][]string{},
		Edges: [][2]string{{"plugin-beta", "plugin-alpha"}}}
	a, b := feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")
	c := b.Checks["unit"]
	c.DependsOn = []string{a.ID}
	b.Checks["unit"] = c
	projectChecks(&p, []catalog.Unit{a, b})
	deps := map[string][]string{"plugin-beta#unit": {"plugin-alpha#unit"}}
	paths := []string{"alpha/src/one.ts"}
	recordInputReasons(p, paths, deps)
	got := selectionReasons(paths, []string{"plugin-alpha#unit", "plugin-beta#unit"}, deps)
	want := []string{"affected check: plugin-alpha#unit", "affected check: plugin-beta#unit",
		"dependency: plugin-alpha#unit -> plugin-beta#unit",
		"input: alpha/src/one.ts -> plugin-alpha#unit"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reasons %v; want %v", got, want)
	}
}
