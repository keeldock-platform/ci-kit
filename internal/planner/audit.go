package planner

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"github.com/keeldock-platform/ci-kit/internal/planner/sourceinput"
)

//go:embed source-inputs.cjs
var sourceParser []byte

// AuditOptions binds provisioned tools, including an external immutable TypeScript compiler.
// CompilerSHA256 is trusted runner configuration, never inferred from source under inspection.
type AuditOptions struct {
	Executables              map[string]string
	Compiler, CompilerSHA256 string
	RustParserSHA256         string
}

// SourceEdge is an independently observed dependency or input, with private provenance.
type SourceEdge struct {
	From, To, Source, Input, Kind string
}

// AuditFinding identifies drift or an input whose reach cannot safely be resolved.
type AuditFinding struct {
	Kind, Unit, Check, Target, Source, Input, Reason string
}

// AuditReport is private evidence. Unknowns refuse audit success and require full planning.
type AuditReport struct {
	Complete bool
	Actual   []SourceEdge
	Findings []AuditFinding
}

type auditKey struct{}
type graphAudit struct {
	cargoBlocked bool
	planning     bool
	configs      []string
	root         string
	opts         AuditOptions
	actual       []SourceEdge
	unknown      []AuditFinding
}

func (a *graphAudit) record(from, to, source, input, kind string) {
	if from == "" || to == "" {
		a.unresolved(source, "unowned observed input: "+input)
	}
	if a.root != "" {
		stat, err := os.Stat(filepath.Join(a.root, filepath.FromSlash(input)))
		if err != nil || stat.IsDir() && kind != "directory-read" {
			a.unresolved(source, "unresolved generated or missing input: "+input)
			return
		}
	}
	a.actual = append(a.actual, SourceEdge{from, to, source, input, kind})
}

func (a *graphAudit) unresolved(source, reason string) {
	source = strings.TrimPrefix(source, a.root+string(filepath.Separator))
	a.unknown = append(a.unknown, AuditFinding{Kind: "unknown", Source: source, Reason: reason})
}

// Audit compares declarations with the same real-source extractor used by the Nx projection.
// The caller supplies a clean immutable snapshot; this function never evaluates source code.
func Audit(ctx context.Context, root string, units []catalog.Unit, opts AuditOptions) AuditReport {
	a := &graphAudit{root: root, opts: opts}
	ctx = context.WithValue(ctx, toolRegistryKey{}, opts.Executables)
	ctx = context.WithValue(ctx, sourceRootKey{}, root)
	ctx = context.WithValue(ctx, auditKey{}, a)
	_, reason := projectMetadata(ctx, root, units)
	if reason != "" {
		a.unresolved(".", reason)
	}
	return compareAudit(units, a)
}

func compareAudit(units []catalog.Unit, a *graphAudit) AuditReport {
	r := AuditReport{Complete: len(a.unknown) == 0, Actual: a.actual,
		Findings: slices.Clone(a.unknown)}
	ids, actual := map[string]bool{}, map[[2]string]bool{}
	for _, u := range units {
		ids[u.ID] = true
	}
	for _, edge := range a.actual {
		actual[[2]string{edge.From, edge.To}] = true
	}
	for _, u := range units {
		declared := append(slices.Clone(u.DependsOn), u.OptionalContracts...)
		r.declarations(u, "", declared, ids, actual)
		for name, check := range u.Checks {
			r.declarations(u, name, check.DependsOn, ids, actual)
			r.inputDeclarations(u, name, check.Inputs)
		}
		r.inputDeclarations(u, "", u.Inputs)
		for _, edge := range a.actual {
			if edge.From != u.ID {
				continue
			}
			r.observation(u, edge, declared)
		}
	}
	slices.SortFunc(r.Actual, func(a, b SourceEdge) int {
		return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
	})
	r.Actual = slices.Compact(r.Actual)
	slices.SortFunc(r.Findings, func(a, b AuditFinding) int {
		return strings.Compare(fmt.Sprint(a), fmt.Sprint(b))
	})
	r.Findings = slices.Compact(r.Findings)
	return r
}

func (r *AuditReport) observation(u catalog.Unit, edge SourceEdge, declared []string) {
	mapped := false
	covered := slices.Contains(declared, edge.To)
	for name, check := range u.Checks {
		if !matchAny(edge.Source, append(slices.Clone(check.Paths), check.TestPaths...)) {
			continue
		}
		mapped = true
		input := coversInput(edge, check.Inputs) || coversInput(edge, check.Paths) ||
			coversInput(edge, check.TestPaths)
		if covered || slices.Contains(check.DependsOn, edge.To) || input {
			continue
		}
		kind := "missing-input"
		if edge.To != "" && edge.To != u.ID {
			kind = "missing-edge"
		}
		r.Findings = append(r.Findings, AuditFinding{Kind: kind, Unit: u.ID,
			Check: name, Target: edge.To, Source: edge.Source, Input: edge.Input,
			Reason: edge.Kind})
	}
	if !mapped {
		r.Findings = append(r.Findings, AuditFinding{Kind: "uncovered-source",
			Unit: u.ID, Target: edge.To, Source: edge.Source, Input: edge.Input,
			Reason: "observed source has no check mapping"})
	}
}

func (r *AuditReport) inputDeclarations(u catalog.Unit, check string, inputs []string) {
	for _, pattern := range inputs {
		observed := slices.ContainsFunc(r.Actual, func(edge SourceEdge) bool {
			return edge.From == u.ID && coversInput(edge, []string{pattern})
		})
		if observed {
			continue
		}
		kind := "unproven-input-basis"
		if r.Complete {
			kind = "no-real-input-basis"
		}
		r.Findings = append(r.Findings, AuditFinding{Kind: kind, Unit: u.ID,
			Check: check, Input: pattern, Reason: "no independently observed input use"})
	}
}

func coversInput(edge SourceEdge, patterns []string) bool {
	return matchAny(edge.Input, patterns) ||
		edge.Kind == "directory-read" && matchAny(edge.Input+"/", patterns)
}

func (r *AuditReport) declarations(u catalog.Unit, check string, declared []string,
	ids map[string]bool, actual map[[2]string]bool) {
	for _, target := range declared {
		kind := ""
		if !ids[target] {
			kind = "unresolved-id"
		} else if !actual[[2]string{u.ID, target}] {
			kind = "no-real-basis"
			if !r.Complete {
				kind = "unproven-basis"
			}
		}
		if kind != "" {
			r.Findings = append(r.Findings, AuditFinding{Kind: kind, Unit: u.ID,
				Check: check, Target: target})
		}
	}
}

func auditJavaScript(ctx context.Context, root string, files map[string]string,
	owner func(string) string) {
	a := ctx.Value(auditKey{}).(*graphAudit)
	if !hasJavaScript(files) {
		return
	}
	compiler, err := approvedExecutable(root, "compiler", a.opts.Compiler)
	if err != nil || len(a.opts.CompilerSHA256) != 64 {
		a.unresolved(".", "missing trusted source parser")
		return
	}
	content, err := os.ReadFile(compiler)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(content)) != a.opts.CompilerSHA256 {
		a.unresolved(".", "source parser identity mismatch")
		return
	}
	dir, cleanup, err := newAnalysisWorkspace()
	if err != nil {
		a.unresolved(".", "parser workspace unavailable")
		return
	}
	defer cleanup()
	request := map[string]any{"root": root, "files": files, "compiler": compiler,
		"compilerHash": a.opts.CompilerSHA256}
	input := filepath.Join(dir, "input.json")
	parser := filepath.Join(dir, "source-inputs.cjs")
	if os.WriteFile(input, mustJSON(request), 0600) != nil ||
		os.WriteFile(parser, sourceParser, 0600) != nil {
		a.unresolved(".", "parser request unavailable")
		return
	}
	out, err := privateCommand(ctx, dir, "node", parser, input)
	var result struct {
		Facts   []struct{ Source, Input, Kind string }
		Unknown []struct{ Source, Reason string }
	}
	if err != nil || json.Unmarshal(out, &result) != nil {
		a.unresolved(".", "source parser unavailable")
		return
	}
	for _, fact := range result.Facts {
		a.record(owner(fact.Source), owner(fact.Input), fact.Source, fact.Input, fact.Kind)
	}
	for _, unknown := range result.Unknown {
		a.unresolved(unknown.Source, unknown.Reason)
	}
}

func hasJavaScript(files map[string]string) bool {
	for file := range files {
		if slices.Contains([]string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs",
			".mts", ".cts"}, filepath.Ext(file)) {
			return true
		}
	}
	return false
}

func (a *graphAudit) configuration(file, rel string) error {
	name := filepath.Base(file)
	cargo := filepath.Base(filepath.Dir(file)) == ".cargo" &&
		(name == "config" || name == "config.toml")
	toolchain := strings.HasPrefix(name, "rust-toolchain")
	if !cargo && !toolchain {
		return nil
	}
	a.configs = append(a.configs, rel)
	raw, err := readBounded(file, 1<<20)
	if err != nil {
		return err
	}
	// No TOML parser is vendored. Only empty/comment-only Cargo config is provably
	// inert; every other representation (including quoted/dotted keys) refuses.
	unsafe := !safeCargoConfiguration(raw, toolchain)
	if unsafe {
		a.unresolved(rel, "executable Cargo configuration is unclassified")
		a.cargoBlocked = true
	}
	return nil
}

func (a *graphAudit) workspaceInputs(workspace string) []string {
	rel, err := filepath.Rel(a.root, workspace)
	if err != nil || strings.HasPrefix(rel, "..") {
		return nil
	}
	rel = filepath.ToSlash(rel)
	inputs := []string{path.Join(rel, "Cargo.toml"), path.Join(rel, "Cargo.lock")}
	toolchain := ""
	for _, config := range a.configs {
		base := path.Dir(config)
		if path.Base(base) == ".cargo" {
			base = path.Dir(base)
		}
		if base != "." && rel != base && !strings.HasPrefix(rel, base+"/") {
			continue
		}
		if strings.HasPrefix(path.Base(config), "rust-toolchain") {
			if len(config) > len(toolchain) {
				toolchain = config
			}
		} else {
			inputs = append(inputs, config)
		}
	}
	if toolchain != "" {
		inputs = append(inputs, toolchain)
	}
	return inputs
}

func (a *graphAudit) source(file, rel string, files map[string]string,
	owner func(string) string) error {
	ext := filepath.Ext(file)
	if _, exists := files[rel]; !exists {
		files[rel] = ""
		if ext == ".json" {
			files[rel] = "{}"
		}
	}
	if ext == ".py" || ext == ".sh" || ext == ".go" ||
		ext == ".mts" || ext == ".cts" || strings.HasPrefix(filepath.Base(file), "tsconfig") {
		raw, err := readBounded(file, 1<<20)
		if err != nil {
			return err
		}
		for _, fact := range sourceinput.Reads(rel, string(raw)) {
			if fact.Unknown != "" {
				a.unresolved(rel, fact.Unknown)
			} else {
				a.record(owner(rel), owner(fact.Path), rel, fact.Path, fact.Kind)
			}
		}
		if ext == ".mts" || ext == ".cts" ||
			strings.HasPrefix(filepath.Base(file), "tsconfig") {
			files[rel] = string(raw)
		}
	}
	return nil
}
