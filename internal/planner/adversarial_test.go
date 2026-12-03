package planner

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestAdversarialInputAPIRecall(t *testing.T) {
	for _, source := range []string{
		`import {createReadStream} from "node:fs"; ` +
			`createReadStream(new URL("../../beta/data.txt", import.meta.url));`,
		`import * as fs from "node:fs"; const read = fs.readFileSync; ` +
			`read(new URL("../../beta/data.txt", import.meta.url));`,
		`import {readFileSync} from "node:fs"; ` +
			`readFileSync(new URL("../../beta/data.txt", import.meta.url));`,
	} {
		root := t.TempDir()
		a, b := unitOnly("plugin-alpha", "alpha", "web-linux"), unitOnly("plugin-beta", "beta", "web-linux")
		writeFixture(t, root, "alpha/src/one.ts", []byte(source))
		writeFixture(t, root, "beta/data.txt", []byte("fixture"))
		opts := nxOptions(t)
		compiler := os.Getenv("CI_TYPESCRIPT_COMPILER")
		raw, err := os.ReadFile(compiler)
		if err != nil {
			t.Fatal(err)
		}
		opts.Audit = &AuditOptions{Executables: opts.Executables, Compiler: compiler,
			CompilerSHA256: fmt.Sprintf("%x", sha256.Sum256(raw))}
		units := []catalog.Unit{a, b}
		audit := Audit(context.Background(), root, units, *opts.Audit)
		result, err := Select(root, units, []string{"beta/data.txt"}, opts)
		t.Logf("complete=%v actual=%v findings=%v", audit.Complete, audit.Actual, audit.Findings)
		if err != nil {
			t.Fatal(err)
		}
		if !result.FullFallback && !slices.Contains(ids(result), "plugin-alpha-unit@web-linux") {
			t.Error("UNDER-SELECTION: real file reader omitted")
		}
	}
}
func TestAdversarialCargoExecutableConfigKeys(t *testing.T) {
	for _, config := range []string{
		"[build]\n\"rustc-wrapper\" = \"./wrapper\"\n",
		"build.rustc-wrapper = \"./wrapper\"\n",
		"[build]\nrustc-wrapper = \"./wrapper\"\n",
	} {
		root := t.TempDir()
		writeFixture(t, root, ".cargo/config.toml", []byte(config))
		a := &graphAudit{root: root}
		err := a.configuration(root+"/.cargo/config.toml", ".cargo/config.toml")
		t.Logf("config=%q blocked=%v unknowns=%v err=%v", config, a.cargoBlocked, a.unknown, err)
		if err == nil && !a.cargoBlocked {
			t.Error("executable Cargo override accepted")
		}
	}
}
func TestAdversarialAuditUnmatchedSource(t *testing.T) {
	a, b := unitOnly("plugin-alpha", "alpha", "web-linux"), unitOnly("plugin-beta", "beta", "web-linux")
	root := t.TempDir()
	writeFixture(t, root, "alpha/build.ts", []byte(`import {readFileSync} from "node:fs"; `+
		`readFileSync(new URL("../beta/data.txt",import.meta.url));`))
	writeFixture(t, root, "beta/data.txt", []byte("data"))
	compiler := os.Getenv("CI_TYPESCRIPT_COMPILER")
	raw, err := os.ReadFile(compiler)
	if err != nil {
		t.Fatal(err)
	}
	opts := nxOptions(t)
	report := Audit(context.Background(), root, []catalog.Unit{a, b}, AuditOptions{
		Executables: opts.Executables, Compiler: compiler,
		CompilerSHA256: fmt.Sprintf("%x", sha256.Sum256(raw))})
	t.Logf("unmatched source report=%+v", report)
	if report.Complete && len(report.Findings) == 0 {
		t.Error("audit green despite undeclared real source edge")
	}
}

func TestAdversarialUnknownFallsBackFull(t *testing.T) {
	root := t.TempDir()
	a, b := unitOnly("plugin-alpha", "alpha", "web-linux"), unitOnly("plugin-beta", "beta", "web-linux")
	writeFixture(t, root, "alpha/src/tool.py", []byte("read_unknown()"))
	writeFixture(t, root, "beta/data.txt", []byte("data"))
	opts := nxOptions(t)
	opts.Audit = &AuditOptions{Executables: opts.Executables}
	result, err := Select(root, []catalog.Unit{a, b}, []string{"beta/data.txt"}, opts)
	t.Logf("selected=%v fallback=%v reasons=%v err=%v", ids(result), result.FullFallback, result.Reasons, err)
	if err != nil || !result.FullFallback || len(result.Selected) != 2 {
		t.Fatal("unknown narrowed")
	}
}

func TestAdversarialUnsupportedDeclarationsBroaden(t *testing.T) {
	root := t.TempDir()
	a := unitOnly("plugin-alpha", "alpha", "web-linux")
	b := unitOnly("plugin-beta", "beta", "web-linux")
	a.Inputs, a.DependsOn = []string{"alpha/not-used.txt"}, []string{b.ID}
	writeFixture(t, root, "alpha/not-used.txt", []byte("data"))
	writeFixture(t, root, "beta/data.txt", []byte("data"))
	opts := nxOptions(t)
	opts.Audit = &AuditOptions{Executables: opts.Executables}
	units := []catalog.Unit{a, b}
	report := Audit(context.Background(), root, units, *opts.Audit)
	result, err := Select(root, units, []string{"alpha/not-used.txt"}, opts)
	t.Logf("audit=%+v selected=%v fallback=%v", report, ids(result), result.FullFallback)
	if err != nil {
		t.Fatal(err)
	}
	if !result.FullFallback {
		t.Fatal("unsupported declarations did not broaden FULL")
	}
}
