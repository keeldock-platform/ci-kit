package planner

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/planner/sourceinput"
)

func auditRust(ctx context.Context, root string, files map[string]string,
	owner func(string) string) {
	a := ctx.Value(auditKey{}).(*graphAudit)
	hasSource := false
	for file := range files {
		hasSource = hasSource || strings.HasSuffix(file, ".rs")
	}
	if !hasSource {
		return
	}
	parser, err := approvedExecutable(root, "ast-grep", a.opts.Executables["ast-grep"])
	if err != nil {
		a.unresolved(".", "missing trusted Rust syntax parser")
		return
	}
	raw, err := os.ReadFile(parser)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != a.opts.RustParserSHA256 {
		a.unresolved(".", "Rust syntax parser identity mismatch")
		return
	}
	dir, cleanup, err := newAnalysisWorkspace()
	if err != nil {
		a.unresolved(".", "Rust parser workspace unavailable")
		return
	}
	defer cleanup()
	config := filepath.Join(dir, "sgconfig.yml")
	if os.WriteFile(config, []byte("ruleDirs: []\n"), 0600) != nil {
		a.unresolved(".", "Rust parser configuration unavailable")
		return
	}
	rules := rustInputRules()
	out, err := privateCommand(ctx, dir, "ast-grep", "scan", "--inline-rules", rules,
		"--config", config, "--custom-languages", "ignore", "--threads", "2",
		"--no-ignore", "hidden", "--no-ignore", "dot", "--no-ignore", "vcs",
		"--no-ignore", "global", "--no-ignore", "parent", "--no-ignore", "exclude",
		"--json=compact", root)
	var matches []struct{ File, Text, RuleID string }
	if err != nil || json.Unmarshal(out, &matches) != nil {
		a.unresolved(".", "Rust syntax parser unavailable")
		return
	}
	for _, match := range matches {
		rel, err := filepath.Rel(root, match.File)
		if err != nil || strings.HasPrefix(rel, "..") {
			a.unresolved(".", "external Rust parser input")
			continue
		}
		rel = filepath.ToSlash(rel)
		if match.RuleID == "syntax-unknown" {
			a.unresolved(rel, "Rust syntax or macro shadowing requires classification")
			continue
		}
		for _, input := range sourceinput.Reads(rel, match.Text) {
			if input.Unknown != "" {
				a.unresolved(rel, input.Unknown)
			} else {
				a.record(owner(rel), owner(input.Path), rel, input.Path, input.Kind)
			}
		}
	}
}

func rustInputRules() string {
	macro := map[string]any{"all": []any{
		map[string]any{"kind": "macro_invocation"},
		map[string]any{"has": map[string]any{"field": "macro",
			"regex": `^(?:std::)?(?:include_str|include_bytes|include|env|option_env|` +
				`println|print|writeln)$`}},
	}}
	call := map[string]any{"all": []any{
		map[string]any{"kind": "call_expression"},
		map[string]any{"has": map[string]any{"field": "function",
			"regex": `(?:fs::(?:read|read_to_string|read_dir)|File::open|env::(?:var|var_os))$`}},
	}}
	imports := map[string]any{"all": []any{
		map[string]any{"kind": "use_declaration"}, map[string]any{"regex": `(?:std|tokio)::(?:fs|env)`},
	}}
	modulePath := map[string]any{"all": []any{
		map[string]any{"kind": "attribute_item"},
		map[string]any{"regex": `^#\s*\[\s*path\s*=`},
	}}
	rules := []map[string]any{
		{"id": "input-observation", "language": "Rust", "severity": "hint",
			"rule": map[string]any{"any": []any{macro, call, imports, modulePath}}},
		{"id": "syntax-unknown", "language": "Rust", "severity": "hint",
			"rule": map[string]any{"any": []any{map[string]any{"kind": "ERROR"},
				map[string]any{"all": []any{map[string]any{"kind": "macro_definition"},
					map[string]any{"regex": `macro_rules!\s*(?:include_str|include_bytes|include|env)`}}}}}},
	}
	return string(mustJSON(rules[0])) + "\n---\n" + string(mustJSON(rules[1]))
}
