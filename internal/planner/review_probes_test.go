package planner

import (
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestReviewPackageSubpath(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	parent := unitOnly("plugin-parent", "view", "web-linux")
	first := unitOnly("plugin-first", "view/src/first", "web-linux")
	second := unitOnly("plugin-second", "view/src/second", "web-linux")
	consumer := unitOnly("plugin-consumer", "consumer", "web-linux")
	writeFixture(t, root, "view/package.json", []byte(`{"name":"@sample/view","exports":`+
		`{".":"./src/first/src/one.ts","./second":"./src/second/src/one.ts"}}`))
	writeFixture(t, root, first.Root+"/src/one.ts", []byte(`export const Value = 1;`))
	writeFixture(t, root, second.Root+"/src/one.ts", []byte(`export const Value = 2;`))
	writeFixture(t, root, "consumer/package.json",
		[]byte(`{"name":"@sample/consumer","dependencies":{"@sample/view":"*"}}`))
	writeFixture(t, root, "consumer/src/one.ts", []byte(`import {Value} from '@sample/view/second';`))
	result, err := Select(root, []catalog.Unit{parent, first, second, consumer},
		[]string{second.Root + "/src/one.ts"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("selected=%v fallback=%v reasons=%v", ids(result), result.FullFallback, result.Reasons)
	for _, i := range result.Selected {
		if i.Unit == consumer.ID {
			return
		}
	}
	t.Fatal("UNDER-SELECTION: exported subpath consumer omitted")
}

func TestReviewNamespacePackageNestedOwner(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	parent := unitOnly("plugin-parent", "view", "web-linux")
	child := unitOnly("plugin-child", "view/src/child", "web-linux")
	consumer := unitOnly("plugin-consumer", "consumer", "web-linux")
	writeFixture(t, root, "view/package.json",
		[]byte(`{"name":"@sample/view","exports":"./src/child/src/one.ts"}`))
	writeFixture(t, root, child.Root+"/src/one.ts", []byte(`export const Value = 1;`))
	writeFixture(t, root, "consumer/package.json",
		[]byte(`{"name":"@sample/consumer","dependencies":{"@sample/view":"*"}}`))
	writeFixture(t, root, "consumer/src/one.ts",
		[]byte(`import * as View from '@sample/view'; const value = View.Value;`))
	result, err := Select(root, []catalog.Unit{parent, child, consumer},
		[]string{child.Root + "/src/one.ts"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("selected=%v fallback=%v reasons=%v", ids(result), result.FullFallback, result.Reasons)
	for _, i := range result.Selected {
		if i.Unit == consumer.ID {
			return
		}
	}
	t.Fatal("UNDER-SELECTION: namespace consumer of nested package export omitted")
}

func TestReviewExplicitAndInferredChecks(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	target := unitOnly("plugin-target", "alpha", "web-linux")
	consumer := unitOnly("plugin-consumer", "consumer", "web-linux")
	c := consumer.Checks["unit"]
	c.Paths = []string{"consumer/src/web/**"}
	consumer.Checks["unit"] = c
	c.Paths = []string{"consumer/src/native/**"}
	c.DependsOn = []string{target.ID}
	c.Reports = []string{"reports/integration.xml"}
	consumer.Checks["integration"] = c
	writeFixture(t, root, "alpha/src/one.ts", []byte(`export const Value = 1;`))
	writeFixture(t, root, "consumer/src/web/one.ts",
		[]byte(`import {Value} from '../../../alpha/src/one';`))
	result, err := Select(root, []catalog.Unit{target, consumer}, []string{"alpha/src/one.ts"}, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("selected=%v fallback=%v reasons=%v", ids(result), result.FullFallback, result.Reasons)
	for _, i := range result.Selected {
		if i.Unit == consumer.ID && i.Check == "unit" {
			return
		}
	}
	t.Fatal("UNDER-SELECTION: explicit integration edge suppressed inferred unit edge")
}
