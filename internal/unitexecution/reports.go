package unitexecution

import (
	"context"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"time"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"github.com/keeldock-platform/ci-kit/internal/collector"
	"github.com/keeldock-platform/ci-kit/internal/config"
	provider "github.com/keeldock-platform/ci-kit/internal/github"
	"github.com/keeldock-platform/ci-kit/internal/planner"
)

// ReportRequest binds fresh observed files to the immutable catalogue, not source-printed verdicts.
type ReportRequest struct {
	Plan      PlanRequest        `json:"plan"`
	Entry     planner.Invocation `json:"entry"`
	StartedAt time.Time          `json:"started_at"`
}

type ReportResult struct {
	Tests int `json:"tests"`
}

func reportUnit(ctx context.Context, request ReportRequest) (catalog.Unit, string, error) {
	root, exists := request.Plan.Sources[request.Plan.RootAlias]
	if !exists || root.SHA != request.Plan.SourceSHA || request.StartedAt.IsZero() ||
		request.StartedAt.After(time.Now().Add(5*time.Second)) {
		return catalog.Unit{}, "", ErrBinding
	}
	git, err := provider.TrustedExecutable("git", root.Root)
	if err != nil || request.Plan.Executables["git"] != git {
		return catalog.Unit{}, "", ErrBinding
	}
	for _, source := range request.Plan.Sources {
		if verifyHead(ctx, source) != nil {
			return catalog.Unit{}, "", ErrBinding
		}
	}
	units, origins, err := catalog.LoadCompositionAt(ctx, request.Plan.Sources, git)
	if err != nil {
		return catalog.Unit{}, "", ErrBinding
	}
	expected, err := planner.Select(root.Root, units, nil, planner.Options{Mode: "full", Admission: true})
	if err != nil || !slices.ContainsFunc(expected.Selected, func(entry planner.Invocation) bool {
		return reflect.DeepEqual(entry, request.Entry)
	}) {
		return catalog.Unit{}, "", ErrBinding
	}
	for _, unit := range units {
		if unit.ID == request.Entry.Unit {
			return unit, origins[unit.ID], nil
		}
	}
	return catalog.Unit{}, "", ErrBinding
}

func freshReport(root, relative string, started time.Time) ([]byte, error) {
	path, err := config.SafePath(root, relative)
	if err != nil {
		return nil, ErrBinding
	}
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() || before.Size() > collector.MaxReport ||
		before.ModTime().Before(started) {
		return nil, ErrBinding
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrBinding
	}
	raw, readError := io.ReadAll(io.LimitReader(file, collector.MaxReport+1))
	after, statError := file.Stat()
	closeError := file.Close()
	if readError != nil || statError != nil || closeError != nil ||
		!os.SameFile(before, after) || before.Size() != after.Size() ||
		!before.ModTime().Equal(after.ModTime()) || int64(len(raw)) != after.Size() {
		return nil, ErrBinding
	}
	return raw, nil
}

// ObserveReports invokes the existing canonical JUnit census validator after original commands exit.
func ObserveReports(ctx context.Context, request ReportRequest) (ReportResult, error) {
	unit, root, err := reportUnit(ctx, request)
	if err != nil {
		return ReportResult{}, err
	}
	entry := request.Entry
	check := unit.Checks[entry.Check]
	if len(check.Reports) == 0 {
		if slices.Contains([]string{"format", "lint", "types"}, entry.Check) {
			return ReportResult{}, nil
		}
		return ReportResult{}, ErrBinding
	}
	shard, shards := 1, 1
	if entry.Shard != "" {
		if _, err = fmt.Sscanf(entry.Shard, "%d/%d", &shard, &shards); err != nil {
			return ReportResult{}, ErrBinding
		}
	}
	assertions := []string{}
	for _, name := range check.Assertions {
		if len(entry.Tests) == 0 || slices.Contains(entry.Tests, name) {
			assertions = append(assertions, name)
		}
	}
	expect := collector.ReportExpectation{Unit: entry.Unit, Check: entry.Check,
		Platform: entry.Platform, Variant: entry.Variant, Shard: shard, Shards: shards,
		Assertions: assertions, Reports: check.Reports}
	reports, count := []collector.Report{}, 0
	for _, name := range check.Reports {
		raw, readError := freshReport(root, name, request.StartedAt)
		passed, parseError := collector.PassedTests(raw)
		if readError != nil || parseError != nil {
			return ReportResult{}, ErrBinding
		}
		count += len(passed)
		reports = append(reports, collector.Report{Unit: entry.Unit, Check: entry.Check,
			Platform: entry.Platform, Variant: entry.Variant, Shard: shard, Shards: shards,
			Path: name, Format: "junit", Data: raw})
	}
	if collector.ValidateReports(collector.Census{Entries: []collector.ReportExpectation{expect},
		Feedback: true}, reports) != nil {
		return ReportResult{}, ErrBinding
	}
	return ReportResult{count}, nil
}
