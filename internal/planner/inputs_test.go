package planner

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestNulDiffEndpointsAndMalformedRecords(t *testing.T) {
	raw := "A\x00alpha/space name.ts\x00R100\x00alpha/old.ts\x00beta/new.ts\x00"
	raw += "D\x00gamma/deleted.ts\x00M\x00alpha/λ.ts\x00C75\x00beta/one.ts\x00beta/two.ts\x00"
	got, err := DiffPaths([]byte(raw))
	want := []string{"alpha/old.ts", "alpha/space name.ts", "alpha/λ.ts", "beta/new.ts",
		"beta/one.ts", "beta/two.ts", "gamma/deleted.ts"}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("%v %v", got, err)
	}
	for _, raw := range []string{"Mgarbage\x00alpha/file\x00", "R101\x00a\x00b\x00",
		"R\x00a\x00", "D\x00../outside\x00", "M\x00alpha/a\nfile\x00",
		"M\x00alpha/a\tfile\x00", "M\x00alpha/file", "M\x00\x00"} {
		if _, err := DiffPaths([]byte(raw)); err == nil {
			t.Fatalf("accepted malformed diff %q", raw)
		}
	}
}

func TestFullFallbackNeverTruncatesLargeExecutionSet(t *testing.T) {
	units := []catalog.Unit{}
	for index := 0; index < 70; index++ {
		units = append(units, feature(fmt.Sprintf("plugin-%d", index), fmt.Sprintf("unit-%d", index)))
	}
	result, err := Select("", units, []string{"Cargo.lock"}, Options{})
	if err != nil || !result.FullFallback || len(result.Selected) != 280 {
		t.Fatalf("full fallback lost work: %d entries; error %v", len(result.Selected), err)
	}
}

func TestUnknownReachIgnoresCheckAndQuickRestrictionsButKeepsPlatforms(t *testing.T) {
	units := []catalog.Unit{feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")}
	opts := Options{Checks: []string{"unit"}, Platforms: []string{"linux-debian"}, Quick: true}
	for _, paths := range [][]string{nil, {"unknown/input"}, {"Cargo.lock"}, {"runtime/Cargo.lock"},
		{"package-lock.json"}, {"runtime/package-lock.json"}, {"rust-toolchain.toml"},
		{".github/workflows/check.yml"}, {"ci/recipe.json"}, {"nx.json"}, {"alpha/bad,name"}} {
		result, err := Select("", units, paths, opts)
		if err != nil || !result.FullFallback || len(result.Selected) != 4 {
			t.Fatalf("incomplete fallback for %v: %v %v", paths, ids(result), err)
		}
		seen := map[string]bool{}
		for _, item := range result.Selected {
			if item.Platform != "linux-debian" {
				t.Fatalf("fallback left the requested platform for %v: %v", paths, ids(result))
			}
			seen[item.Unit+"/"+item.Check] = true
		}
		for _, unit := range []string{"plugin-alpha", "plugin-beta"} {
			for _, check := range []string{"lint", "unit"} {
				if !seen[unit+"/"+check] {
					t.Fatalf("fallback dropped %s %s for %v: %v", unit, check, paths, ids(result))
				}
			}
		}
	}
	units[0].Checks["unit"] = catalog.Check{}
	if _, err := Select("", units, []string{"unknown/input"}, opts); err == nil {
		t.Fatal("unsafe descriptor became executable full fallback")
	}
}

func TestDeclaredGeneratedEnvironmentAndSharedInputs(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	a := unitOnly("plugin-alpha", "alpha", "linux-debian")
	b := unitOnly("plugin-beta", "beta", "web-linux")
	c := a.Checks["unit"]
	c.Inputs = []string{"alpha/build.rs", "config/build.env",
		"generated/api.json", "fixtures/shared/**"}
	a.Checks["unit"] = c
	c = b.Checks["unit"]
	c.Inputs = []string{"fixtures/shared/**"}
	b.Checks["unit"] = c
	writeFixture(t, root, "alpha/src/one.ts", []byte("export const one = 1;"))
	writeFixture(t, root, "beta/src/one.ts", []byte("export const one = 1;"))
	for _, path := range []string{"alpha/build.rs", "config/build.env", "generated/api.json"} {
		result, err := Select(root, []catalog.Unit{a, b}, []string{path}, opts)
		expectSelection(t, result, err, "plugin-alpha-unit@linux-debian")
	}
	result, err := Select(root, []catalog.Unit{a, b}, []string{"fixtures/shared/vector.json"}, opts)
	expectSelection(t, result, err, "plugin-alpha-unit@linux-debian", "plugin-beta-unit@web-linux")
}
