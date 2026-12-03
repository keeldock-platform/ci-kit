package unitexecution

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReportOwnerReadsFreshCanonicalBoundJUnit(t *testing.T) {
	task := sourceFixture(t)
	snapshot, err := FullSnapshot(context.Background(), task)
	if err != nil {
		t.Fatal("plan fixture")
	}
	request := ReportRequest{Plan: task, StartedAt: time.Now().Add(-time.Second)}
	for _, entry := range snapshot.Plan.Selected {
		if entry.Unit == "rust" {
			request.Entry = entry
			break
		}
	}
	report := filepath.Join(task.Sources["sample"].Root, "rust", "reports", "unit.xml")
	valid := `<testsuite><testcase classname="rust" name="locked unit"/></testsuite>`
	write := func(raw string) {
		if os.WriteFile(report, []byte(raw), 0o600) != nil {
			t.Fatal("private fixture report")
		}
	}
	write(valid)
	result, err := ObserveReports(context.Background(), request)
	if err != nil || result.Tests != 1 {
		t.Fatal("fresh canonical report refused")
	}
	for _, raw := range []string{`<testsuite/>`,
		`<testsuite><testcase classname="rust" name="locked unit"><skipped/></testcase></testsuite>`,
		`<testsuite><testcase classname="rust" name="locked unit"><failure/></testcase></testsuite>`,
		`<testsuite><testcase name="different invariant"/></testsuite>`} {
		write(raw)
		if _, err = ObserveReports(context.Background(), request); err == nil {
			t.Fatal("zero, skipped, failed or missing invariant accepted")
		}
	}
	write(valid)
	old := time.Now().Add(-time.Hour)
	if os.Chtimes(report, old, old) != nil {
		t.Fatal("stale fixture")
	}
	if _, err = ObserveReports(context.Background(), request); err == nil {
		t.Fatal("stale report accepted")
	}
	write(valid)
	request.Entry.Commands[0].Argv = []string{"different-command"}
	if _, err = ObserveReports(context.Background(), request); err == nil {
		t.Fatal("different canonical command accepted")
	}
}
