//go:build !windows

package planner

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

// proxiedCargo returns a symlink named cargo that resolves to a differently named
// multi-call file, the layout a rustup installation uses.
func proxiedCargo(t *testing.T, realCargo string) string {
	t.Helper()
	dir, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	self, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	binary, e := os.ReadFile(self)
	if e != nil {
		t.Fatal(e)
	}
	target := filepath.Join(dir, "rustup")
	if e = os.WriteFile(target, binary, 0o755); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(target+".real", []byte(realCargo), 0o600); e != nil {
		t.Fatal(e)
	}
	if e = os.Mkdir(filepath.Join(dir, "bin"), 0o755); e != nil {
		t.Fatal(e)
	}
	link := filepath.Join(dir, "bin", "cargo")
	if e = os.Symlink(filepath.Join("..", "rustup"), link); e != nil {
		t.Fatal(e)
	}
	return link
}

func TestRustAnalysisThroughMultiCallProxyKeepsGraphAndDoesNotFallBack(t *testing.T) {
	opts := nxOptions(t)
	realCargo := opts.Executables["cargo"]
	if realCargo == "" || !filepath.IsAbs(realCargo) {
		t.Skip("cargo is not on PATH")
	}
	root := t.TempDir()
	writeFixture(t, root, "Cargo.toml", []byte("[workspace]\nresolver='3'\nmembers=['alpha','beta']\n"))
	manifest := "[package]\nname='%s'\nversion='0.1.0'\nedition='2024'\n"
	writeFixture(t, root, "alpha/Cargo.toml", []byte(fmt.Sprintf(manifest, "alpha")))
	writeFixture(t, root, "beta/Cargo.toml",
		[]byte(fmt.Sprintf(manifest, "beta")+"[dependencies]\nalpha={path='../alpha'}\n"))
	for _, name := range []string{"alpha", "beta"} {
		writeFixture(t, root, name+"/src/lib.rs", []byte("pub fn value() -> u8 { 1 }\n"))
	}
	lock := exec.Command(realCargo, "generate-lockfile", "--offline", "--manifest-path", root+"/Cargo.toml")
	lock.Dir, lock.Env = root, cleanEnv()
	if out, err := lock.CombinedOutput(); err != nil {
		t.Fatalf("synthetic lock: %s %v", out, err)
	}
	units := []catalog.Unit{unitOnly("plugin-alpha", "alpha", "linux-debian"),
		unitOnly("plugin-beta", "beta", "linux-debian")}

	link := proxiedCargo(t, realCargo)
	opts.Executables = map[string]string{"git": opts.Executables["git"],
		"node": opts.Executables["node"], "cargo": link}
	ctx := context.WithValue(context.Background(), toolRegistryKey{}, opts.Executables)
	p, reason := projectMetadata(ctx, root, units)
	if reason != "" {
		t.Fatalf("metadata through a proxy symlink unavailable: %s", reason)
	}
	if want := [][2]string{{"plugin-beta", "plugin-alpha"}}; !reflect.DeepEqual(p.Edges, want) {
		t.Fatalf("proxy edges %v; want %v", p.Edges, want)
	}
	result, err := Select(root, units, []string{"alpha/src/lib.rs"}, opts)
	expectSelection(t, result, err, "plugin-alpha-unit@linux-debian", "plugin-beta-unit@linux-debian")
}
