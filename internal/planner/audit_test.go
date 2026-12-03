package planner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func TestAuditActualGraphNeverInheritsDeclarations(t *testing.T) {
	a := unitOnly("plugin-alpha", "alpha", "linux-debian")
	b := unitOnly("plugin-beta", "beta", "linux-debian")
	a.DependsOn = []string{b.ID}
	actual := &graphAudit{}
	report := compareAudit([]catalog.Unit{a, b}, actual)
	if len(report.Actual) != 0 || len(report.Findings) != 1 ||
		report.Findings[0].Kind != "no-real-basis" {
		t.Fatalf("descriptor forged actual edge: %+v", report)
	}
	a.DependsOn = nil
	actual.record(a.ID, b.ID, "alpha/tests/test.ts", "beta/input.json", "path-read")
	report = compareAudit([]catalog.Unit{a, b}, actual)
	if len(report.Findings) != 1 || report.Findings[0].Kind != "missing-edge" {
		t.Fatalf("missing actual edge accepted: %+v", report)
	}
	c := a.Checks["unit"]
	c.Inputs = []string{"beta/input.json"}
	a.Checks["unit"] = c
	report = compareAudit([]catalog.Unit{a, b}, actual)
	if !report.Complete || len(report.Findings) != 0 {
		t.Fatalf("declared input refused: %+v", report)
	}
}

func TestAuditUnresolvedIDsAndUnknownsRefuse(t *testing.T) {
	u := unitOnly("plugin-alpha", "alpha", "linux-debian")
	u.DependsOn = []string{"missing"}
	a := &graphAudit{}
	a.unresolved("alpha/test.ts", "dynamic fixture path")
	report := compareAudit([]catalog.Unit{u}, a)
	if report.Complete || len(report.Findings) != 2 {
		t.Fatalf("unknown lost: %+v", report)
	}
	kinds := map[string]bool{}
	for _, finding := range report.Findings {
		kinds[finding.Kind] = true
	}
	if !kinds["unresolved-id"] || !kinds["unknown"] {
		t.Fatal(kinds)
	}
}

func TestAuditMissingParserCannotClaimCompleteGraph(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "alpha/src/index.ts", []byte("export const value = 1;"))
	u := unitOnly("plugin-alpha", "alpha", "linux-debian")
	report := Audit(context.Background(), root, []catalog.Unit{u}, AuditOptions{})
	if report.Complete || len(report.Findings) == 0 {
		t.Fatalf("missing tool passed: %+v", report)
	}
}

func TestAuditUnknownInputBroadensPlannerProjection(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "rust-toolchain.toml", []byte("[toolchain]\nchannel='1.99.1'"))
	writeFixture(t, root, "alpha/src/lib.rs", []byte(`fn f() { std::env::var("INPUT"); }`))
	u := unitOnly("plugin-alpha", "alpha", "linux-debian")
	_, reason := projectWithAudit(context.Background(), root, []catalog.Unit{u},
		Options{Audit: &AuditOptions{}})
	if reason != "unresolved source inputs" {
		t.Fatalf("unknown did not broaden: %s", reason)
	}
}

func TestRustSyntaxDistinguishesInputsFromCommentsAndStrings(t *testing.T) {
	tool, err := exec.LookPath("ast-grep")
	if err != nil {
		t.Fatal("provision the reviewed Rust syntax parser", err)
	}
	bytes, err := os.ReadFile(tool)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	source := "// include_str!(\"comment.txt\")\n" +
		"const DECOY: &str = r#\"include_str!(\"string.txt\")\"#;\n" +
		"const REAL: &str = include_str!(\"../fixture.json\");\n" +
		"#[path=\"../module.rs\"] mod input_module;\n" +
		"fn f() { std::env::var(\"INPUT\"); }\n"
	writeFixture(t, root, "alpha/src/lib.rs", []byte(source))
	writeFixture(t, root, "alpha/fixture.json", []byte("{}"))
	writeFixture(t, root, "alpha/module.rs", []byte("pub fn value() {}"))
	a := &graphAudit{root: root, opts: AuditOptions{
		Executables:      map[string]string{"ast-grep": tool},
		RustParserSHA256: fmt.Sprintf("%x", sha256.Sum256(bytes)),
	}}
	ctx := context.WithValue(context.Background(), toolRegistryKey{}, a.opts.Executables)
	ctx = context.WithValue(ctx, sourceRootKey{}, root)
	ctx = context.WithValue(ctx, auditKey{}, a)
	auditRust(ctx, root, map[string]string{"alpha/src/lib.rs": ""},
		func(string) string { return "plugin-alpha" })
	if len(a.actual) != 2 || !slices.ContainsFunc(a.actual, func(edge SourceEdge) bool {
		return edge.Input == "alpha/fixture.json"
	}) || !slices.ContainsFunc(a.actual, func(edge SourceEdge) bool {
		return edge.Input == "alpha/module.rs"
	}) {
		t.Fatalf("syntax extraction failed or included a decoy: %+v / %+v", a.actual, a.unknown)
	}
	if len(a.unknown) != 1 || a.unknown[0].Reason != "runtime environment input" {
		t.Fatalf("environment input lost: %+v", a.unknown)
	}
}

func TestAuditDiagnosticLoadReportsIDsButCannotExecuteInvalidCatalogue(t *testing.T) {
	root := t.TempDir()
	u := unitOnly("plugin-alpha", "alpha", "linux-debian")
	u.DependsOn = []string{"missing"}
	raw, err := json.Marshal(u)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "alpha/ci-unit.json", raw)
	units, err := catalog.LoadForAudit(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Entries(units); err == nil {
		t.Fatal("invalid catalogue became executable")
	}
	report := Audit(context.Background(), root, units, AuditOptions{})
	if !slices.ContainsFunc(report.Findings, func(f AuditFinding) bool {
		return f.Kind == "unresolved-id" && f.Target == "missing"
	}) {
		t.Fatalf("missing ID concealed: %+v", report)
	}
}

func TestAuditRefusesAnInputWithNoRealBasis(t *testing.T) {
	u := unitOnly("plugin-alpha", "alpha", "linux-debian")
	u.Inputs = []string{"fixtures/not-used.json"}
	report := compareAudit([]catalog.Unit{u}, &graphAudit{})
	if len(report.Findings) != 1 || report.Findings[0].Kind != "no-real-input-basis" {
		t.Fatalf("unobserved declared input accepted: %+v", report)
	}
}

func TestAuditUnownedObservationNeverDisappears(t *testing.T) {
	u := unitOnly("plugin-alpha", "alpha", "linux-debian")
	a := &graphAudit{}
	a.record(u.ID, "", "alpha/tests/input.ts", "outside/data.json", "path-read")
	report := compareAudit([]catalog.Unit{u}, a)
	if report.Complete || !slices.ContainsFunc(report.Findings, func(f AuditFinding) bool {
		return f.Kind == "unknown" && f.Reason == "unowned observed input: outside/data.json"
	}) {
		t.Fatalf("unowned input vanished: %+v", report)
	}
}
