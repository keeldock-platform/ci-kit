package planner

import (
	"reflect"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestNamedBarrelImportsRetainOnlyActualComponentConsumers(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	parent := unitOnly("plugin-parent", "view", "web-linux")
	first := unitOnly("plugin-first", "view/src/components/first", "web-linux")
	second := unitOnly("plugin-second", "view/src/components/second", "web-linux")
	alpha := unitOnly("plugin-alpha", "alpha", "web-linux")
	beta := unitOnly("plugin-beta", "beta", "web-linux")
	c := parent.Checks["unit"]
	c.Paths = []string{"view/**"}
	parent.Checks["unit"] = c
	c.Census, c.Reports = nil, nil
	parent.Checks["types"] = c
	writeFixture(t, root, "view/package.json",
		[]byte(`{"name":"@sample/view","exports":"./src/index.ts"}`))
	writeFixture(t, root, "view/src/index.ts", []byte(
		"export {First} from './components/first/src/one';\n"+
			"export {Second} from './components/second/src/one';\n"))
	writeFixture(t, root, first.Root+"/src/one.ts", []byte("export const First = 1;"))
	writeFixture(t, root, second.Root+"/src/one.ts", []byte("export const Second = 2;"))
	for _, u := range []catalog.Unit{alpha, beta} {
		writeFixture(t, root, u.Root+"/package.json", []byte(
			`{"name":"@sample/`+u.Root+`","dependencies":{"@sample/view":"*"}}`))
	}
	writeFixture(t, root, "alpha/src/one.ts", []byte(`import {First} from '@sample/view';`))
	writeFixture(t, root, "beta/src/one.ts", []byte(`import {Second} from '@sample/view';`))
	units := []catalog.Unit{parent, first, second, alpha, beta}
	result, err := Select(root, units, []string{second.Root + "/src/one.ts"}, opts)
	expectSelection(t, result, err, "plugin-beta-unit@web-linux", "plugin-parent-types@web-linux",
		"plugin-second-unit@web-linux")
}

func TestUnresolvedBarrelExportCannotProveNarrowGraph(t *testing.T) {
	request := packageImport{Specifier: "@sample/view", Root: "view",
		Source: `import {Unknown} from '@sample/view';`, Files: map[string]string{
			"view/package.json": `{"exports":"./src/index.ts"}`,
			"view/src/index.ts": `export * from './other';`,
		}}
	if _, reason := packageTargets(request); reason == "" {
		t.Fatal("unresolved barrel export became a complete dependency map")
	}
}

func TestPackageExportEntriesAndOpaqueImports(t *testing.T) {
	exports := `{"exports":{".":"./src/first.ts","./second":"./src/second.ts"}}`
	for _, test := range []struct{ name, specifier, source, target string }{
		{"root", "@sample/view", `import {Value} from '@sample/view';`, "view/src/first.ts"},
		{"subpath", "@sample/view/second", `import {Value} from '@sample/view/second';`,
			"view/src/second.ts"},
		{"namespace", "@sample/view", `import * as View from '@sample/view';`, "view/src/first.ts"},
		{"default", "@sample/view", `import View from '@sample/view';`, "view/src/first.ts"},
		{"side-effect", "@sample/view", `import '@sample/view';`, "view/src/first.ts"},
		{"subpath-namespace", "@sample/view/second", `import * as View from '@sample/view/second';`,
			"view/src/second.ts"},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := packageImport{Specifier: test.specifier, Source: test.source, Root: "view",
				Files: map[string]string{"view/package.json": exports,
					"view/src/first.ts":  "export const Value = 1;",
					"view/src/second.ts": "export const Value = 2;"}}
			got, reason := packageTargets(request)
			if reason != "" || !reflect.DeepEqual(got, []string{test.target}) {
				t.Fatalf("targets %v; reason %s; want %s", got, reason, test.target)
			}
		})
	}
}

func TestUncertainPackageExportsCannotFallBackToRootEntry(t *testing.T) {
	for _, exports := range []string{
		`{".":"./src/index.ts"}`, `{"./*":"./src/*.ts"}`, `null`,
		`{"./second":{"import":"./src/index.ts"}}`, `{"./second":"../outside.ts"}`,
		`{"./second":"./src/../index.ts"}`, `"./src/index.ts"`,
	} {
		request := packageImport{Specifier: "@sample/view/second", Root: "view",
			Source: `import {Value} from '@sample/view/second';`, Files: map[string]string{
				"view/package.json": `{"exports":` + exports + `}`,
				"view/src/index.ts": "export const Value = 1;"}}
		if targets, reason := packageTargets(request); reason == "" {
			t.Fatalf("uncertain export %s narrowed to %v", exports, targets)
		}
	}
}
