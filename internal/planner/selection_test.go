package planner

import (
	"slices"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestModuleImportsSelectBrowserCheckWithoutNativeConsumer(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	view := unitOnly("plugin-view", "view", "web-linux")
	shell := unitOnly("plugin-shell", "shell", "web-linux")
	native := []string{"linux-debian", "linux-arch", "macos-arm64", "macos-x64",
		"windows-x64", "windows-arm64"}
	c := shell.Checks["unit"]
	c.Paths = []string{"shell/src/web/**"}
	shell.Checks["unit"] = c
	c.Paths, c.Platforms = []string{"shell/src/native/**"}, native
	c.Reports = []string{"reports/native.xml"}
	shell.Checks["integration"] = c
	shell.Platforms = append(slices.Clone(native), "web-linux")
	writeFixture(t, root, "view/package.json",
		[]byte(`{"name":"@sample/view","main":"src/one.ts"}`))
	writeFixture(t, root, "view/src/one.ts", []byte("export const one = 1;"))
	writeFixture(t, root, "shell/package.json",
		[]byte(`{"name":"@sample/shell","dependencies":{"@sample/view":"*"}}`))
	writeFixture(t, root, "shell/src/web/one.ts", []byte(`import {one} from '@sample/view';`))
	writeFixture(t, root, "shell/src/native/one.rs", nil)
	units := []catalog.Unit{view, shell}
	result, err := Select(root, units, []string{"view/src/one.ts"}, opts)
	expectSelection(t, result, err, "plugin-shell-unit@web-linux", "plugin-view-unit@web-linux")
	if !slices.Contains(result.Reasons, "dependency: plugin-view#unit -> plugin-shell#unit") {
		t.Fatalf("missing private dependency reason chain: %v", result.Reasons)
	}
	result, err = Select(root, units, []string{"shell/src/native/one.rs"}, opts)
	expectSelection(t, result, err, "plugin-shell-integration@linux-arch",
		"plugin-shell-integration@linux-debian", "plugin-shell-integration@macos-arm64",
		"plugin-shell-integration@macos-x64", "plugin-shell-integration@windows-arm64",
		"plugin-shell-integration@windows-x64")
}

func TestPortableAndNestedOwnership(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	math := unitOnly("plugin-math", "math", "linux-debian")
	parent := unitOnly("plugin-parent", "view", "web-linux")
	child := unitOnly("plugin-child", "view/src/components/child", "web-linux")
	policy := unitOnly("policy-fixture", ".", "linux-debian")
	policy.Paths = []string{"policy/**"}
	c := policy.Checks["unit"]
	c.Paths = []string{"policy/**"}
	policy.Checks["unit"] = c
	writeFixture(t, root, "math/src/one.rs", nil)
	writeFixture(t, root, "view/src/one.ts", []byte("export const one = 1;"))
	writeFixture(t, root, "view/src/components/child/src/one.ts", []byte("export const one = 1;"))
	units := []catalog.Unit{math, parent, child, policy}
	result, err := Select(root, units, []string{"math/src/one.rs"}, opts)
	expectSelection(t, result, err, "plugin-math-unit@linux-debian")
	result, err = Select(root, units, []string{"view/src/components/child/src/one.ts"}, opts)
	expectSelection(t, result, err, "plugin-child-unit@web-linux")
}

func TestDependencyInputDoesNotNarrowConsumerPlatforms(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	a, b := feature("plugin-alpha", "alpha"), feature("plugin-beta", "beta")
	c := b.Checks["unit"]
	c.PlatformInputs = map[string][]string{"windows-arm64": {"beta/src/windows/**"}}
	c.DependsOn = []string{a.ID}
	b.Checks["unit"] = c
	writeFixture(t, root, "alpha/src/one.ts", []byte("export const one = 1;"))
	writeFixture(t, root, "beta/src/linux/one.ts", []byte("export const one = 1;"))
	result, err := Select(root, []catalog.Unit{a, b}, []string{"beta/src/linux/one.ts"}, opts)
	expectSelection(t, result, err, "plugin-beta-unit@linux-debian")
	result, err = Select(root, []catalog.Unit{a, b},
		[]string{"alpha/src/one.ts", "beta/src/linux/one.ts"}, opts)
	expectSelection(t, result, err, "plugin-alpha-unit@linux-debian",
		"plugin-alpha-unit@windows-arm64", "plugin-beta-unit@linux-debian",
		"plugin-beta-unit@windows-arm64")
}

func TestNestedSourceRunsParentTypesOnceWithoutParentTests(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	parent := unitOnly("plugin-parent", "view", "web-linux")
	child := unitOnly("plugin-child", "view/src/components/child", "web-linux")
	other := unitOnly("plugin-other", "view/src/components/other", "web-linux")
	c := parent.Checks["unit"]
	c.Paths = []string{"view/**"}
	c.Census, c.Reports = nil, nil
	parent.Checks["types"] = c
	for _, unit := range []catalog.Unit{parent, child, other} {
		writeFixture(t, root, unit.Root+"/src/one.ts", []byte("export const one = 1;"))
	}
	result, err := Select(root, []catalog.Unit{parent, child, other},
		[]string{"view/src/components/child/src/one.ts"}, opts)
	expectSelection(t, result, err, "plugin-child-unit@web-linux", "plugin-parent-types@web-linux")
}
