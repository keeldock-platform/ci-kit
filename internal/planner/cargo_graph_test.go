package planner

import (
	"context"
	"os/exec"
	"reflect"
	"sort"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestResolvedCargoKindsFeaturesAndCrossWorkspacePaths(t *testing.T) {
	opts := nxOptions(t)
	root := t.TempDir()
	writeFixture(t, root, "Cargo.toml", []byte("[workspace]\nresolver='3'\n"+
		"members=['alpha','beta','delta','epsilon','zeta']\nexclude=['runtime']\n"))
	writeFixture(t, root, "runtime/Cargo.toml",
		[]byte("[workspace]\nresolver='3'\nmembers=['gamma']\n"))
	manifests := map[string]string{
		"alpha":         "",
		"beta":          "[dev-dependencies]\nalpha={path='../alpha'}\n",
		"runtime/gamma": "[build-dependencies]\nalpha={path='../../alpha'}\n",
		"delta": "[dependencies]\nalpha={path='../alpha',optional=true}\n" +
			"[features]\nextra=['dep:alpha']\n",
		"epsilon": "[target.'cfg(windows)'.dependencies]\nalpha={path='../alpha'}\n",
		"zeta":    "[dependencies]\nalpha={path='../alpha'}\n",
	}
	units := []catalog.Unit{}
	for path, dependencies := range manifests {
		name := path
		if path == "runtime/gamma" {
			name = "gamma"
		}
		manifest := "[package]\nname='" + name + "'\nversion='0.1.0'\nedition='2024'\n"
		writeFixture(t, root, path+"/Cargo.toml", []byte(manifest+dependencies))
		writeFixture(t, root, path+"/src/lib.rs", []byte("pub fn value() -> u8 { 1 }\n"))
		units = append(units, unitOnly("plugin-"+name, path, "linux-debian"))
	}
	for _, manifest := range []string{"Cargo.toml", "runtime/Cargo.toml"} {
		cmd := exec.Command(opts.Executables["cargo"], "generate-lockfile", "--offline",
			"--manifest-path", root+"/"+manifest)
		cmd.Dir, cmd.Env = root, cleanEnv()
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("synthetic lock: %s %v", out, err)
		}
	}
	ctx := context.WithValue(context.Background(), toolRegistryKey{}, opts.Executables)
	p, reason := projectMetadata(ctx, root, units)
	if reason != "" {
		t.Fatalf("resolved metadata unavailable: %s", reason)
	}
	want := [][2]string{{"plugin-beta", "plugin-alpha"}, {"plugin-delta", "plugin-alpha"},
		{"plugin-epsilon", "plugin-alpha"}, {"plugin-gamma", "plugin-alpha"},
		{"plugin-zeta", "plugin-alpha"}}
	if !reflect.DeepEqual(p.Edges, want) {
		t.Fatalf("resolved edges %v; want %v", p.Edges, want)
	}
	result, err := Select(root, units, []string{"alpha/src/lib.rs"}, opts)
	expected := []string{}
	for _, u := range units {
		expected = append(expected, u.ID+"-unit@linux-debian")
	}
	sort.Strings(expected)
	expectSelection(t, result, err, expected...)
}

func TestNoDepsAndPartialCargoMetadataCannotQualify(t *testing.T) {
	for _, data := range []string{
		`{"workspace_root":"/workspace","packages":[],"resolve":null}`,
		`{"workspace_root":"/workspace","packages":[{"id":"alpha",` +
			`"manifest_path":"/workspace/alpha/Cargo.toml"}],"resolve":{"nodes":[]}}`,
	} {
		_, _, reason := cargoEdges([]byte(data), "/workspace", func(string) string { return "alpha" })
		if reason == "" {
			t.Fatal("ownership-only or partial metadata became a resolved graph")
		}
	}
}
