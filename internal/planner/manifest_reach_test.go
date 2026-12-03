package planner

import (
	"reflect"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestRound2NearbyPackageChanges(t *testing.T) {
	for _, tc := range []struct{ name, source, changed string }{
		{"default-subpath-source", `import View from 'view/child';`, "view/src/child/src/one.ts"},
		{"namespace-package-manifest", `import * as View from 'view';`, "view/package.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := nxOptions(t)
			root := t.TempDir()
			parent := unitOnly("plugin-parent", "view", "web-linux")
			child := unitOnly("plugin-child", "view/src/child", "web-linux")
			consumer := unitOnly("plugin-consumer", "consumer", "web-linux")
			writeFixture(t, root, "view/package.json", []byte(`{"name":"view","exports":`+
				`{".":"./src/child/src/one.ts","./child":"./src/child/src/one.ts"}}`))
			writeFixture(t, root, "view/src/child/src/one.ts", []byte(`export default 1;`))
			writeFixture(t, root, "consumer/package.json",
				[]byte(`{"name":"consumer","dependencies":{"view":"*"}}`))
			writeFixture(t, root, "consumer/src/one.ts", []byte(tc.source))
			result, err := Select(root, []catalog.Unit{parent, child, consumer},
				[]string{tc.changed}, opts)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("selected=%v fallback=%v reasons=%v", ids(result), result.FullFallback, result.Reasons)
			if tc.name == "namespace-package-manifest" &&
				(!result.FullFallback || !reflect.DeepEqual(ids(result), []string{
					"plugin-child-unit@web-linux", "plugin-consumer-unit@web-linux",
					"plugin-parent-unit@web-linux"})) {
				t.Fatal("package manifest did not retain the full execution set")
			}
			if tc.name == "default-subpath-source" && result.FullFallback {
				t.Fatal("ordinary source edit lost precise selection")
			}
			for _, i := range result.Selected {
				if i.Unit == consumer.ID {
					return
				}
			}
			t.Fatal("consumer omitted")
		})
	}
}

func TestCargoManifestMaintainsNestedExportReach(t *testing.T) {
	root := t.TempDir()
	parent := unitOnly("plugin-parent", "view", "linux-debian")
	child := unitOnly("plugin-child", "view/src/child", "linux-debian")
	consumer := unitOnly("plugin-consumer", "consumer", "linux-debian")
	other := unitOnly("plugin-other", "other", "linux-debian")
	writeFixture(t, root, "view/Cargo.toml", []byte(
		"[package]\nname='view'\nversion='0.1.0'\n[lib]\npath='src/child/lib.rs'\n"))
	writeFixture(t, root, "view/src/child/lib.rs", []byte("pub fn value() -> u8 { 1 }\n"))
	writeFixture(t, root, "consumer/Cargo.toml", []byte(
		"[package]\nname='consumer'\nversion='0.1.0'\n[dependencies]\nview={path='../view'}\n"))
	writeFixture(t, root, "consumer/src/lib.rs",
		[]byte("pub fn value() -> u8 { view::value() }\n"))
	result, err := Select(root, []catalog.Unit{parent, child, consumer, other},
		[]string{"view/Cargo.toml"}, Options{})
	if err != nil || !result.FullFallback || !reflect.DeepEqual(ids(result), []string{
		"plugin-child-unit@linux-debian", "plugin-consumer-unit@linux-debian",
		"plugin-other-unit@linux-debian", "plugin-parent-unit@linux-debian"}) {
		t.Fatalf("Cargo manifest omitted work: %v fallback=%v error=%v",
			ids(result), result.FullFallback, err)
	}
	t.Logf("selected=%v fallback=%v reasons=%v", ids(result), result.FullFallback, result.Reasons)
}
