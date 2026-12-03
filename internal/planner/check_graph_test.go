package planner

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestCheckProjectionActualNx(t *testing.T) {
	tool := nxOptions(t).ToolDirectory
	root, cleanup, err := newAnalysisWorkspace()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	p := nxProjection{Scopes: map[string][]string{}}
	projectChecks(&p, []catalog.Unit{feature("plugin-alpha", "alpha")})
	data, _ := json.Marshal(p)
	writeFixture(t, root, "catalogue.json", data)
	data, _ = json.Marshal(map[string]any{"plugins": []string{tool + "/adapter.cjs"},
		"neverConnectToCloud": true, "useInferencePlugins": false})
	writeFixture(t, root, "nx.json", data)
	writeFixture(t, root, "package.json", []byte(`{"private":true}`))
	writeFixture(t, root, "alpha/src/one.ts", nil)
	changed, err := projectedChanges(root, p, []string{"alpha/src/one.ts"})
	if err != nil {
		t.Fatal(err)
	}
	gitFixture(t, root, "init", "--quiet")
	cmd := exec.Command("node", tool+"/adapter.cjs", "--prepare-workspace", root)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("prepare: %s %v", out, err)
	}
	cmd = exec.Command("node", tool+"/node_modules/nx/dist/bin/nx.js", "show", "projects",
		"--affected", "--files="+changed[0], "--json")
	cmd.Dir = root
	cmd.Env = cleanEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("graph: %s %v", out, err)
	}
	var got []string
	if json.Unmarshal(out, &got) != nil || !reflect.DeepEqual(got, []string{"plugin-alpha#unit"}) {
		t.Fatalf("unexpected exact check set: %s", out)
	}
}

func nxOptions(t *testing.T) Options {
	t.Helper()
	tool, err := filepath.Abs("../../planner")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(tool, "node_modules/nx/package.json")); err != nil {
		t.Skip("reviewed Nx is not provisioned; affected qualification remains disabled")
	}
	executables := map[string]string{}
	for _, name := range []string{"git", "node", "cargo"} {
		executables[name], _ = exec.LookPath(name)
	}
	return Options{ToolDirectory: tool, Executables: executables}
}

func unitOnly(id, root string, platforms ...string) catalog.Unit {
	u := feature(id, root)
	c := u.Checks["unit"]
	c.Platforms = platforms
	u.Platforms = platforms
	u.Checks = map[string]catalog.Check{"unit": c}
	return u
}

func expectSelection(t *testing.T, result Result, err error, expected ...string) {
	t.Helper()
	if err != nil || result.FullFallback || !reflect.DeepEqual(ids(result), expected) {
		t.Fatalf("selection got %v; fallback %v; reasons %v; error %v; want %v",
			ids(result), result.FullFallback, result.Reasons, err, expected)
	}
}

func TestCheckDependenciesUnionDeclaredAndInferredScopes(t *testing.T) {
	consumer := feature("plugin-consumer", "consumer")
	c := consumer.Checks["unit"]
	c.DependsOn = []string{"plugin-target"}
	consumer.Checks["integration"] = c
	p := nxProjection{Scopes: map[string][]string{
		"plugin-consumer\x00plugin-target": {"unit", "unit"}}}
	got := dependencyChecks(p, consumer, "plugin-target")
	if !reflect.DeepEqual(got, []string{"integration", "unit"}) {
		t.Fatalf("explicit/inferred union = %v", got)
	}
}
