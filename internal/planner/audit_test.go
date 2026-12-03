package planner

import (
	"context"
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
