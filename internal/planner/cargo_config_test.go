package planner

import (
	"context"
	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"path/filepath"
	"slices"
	"testing"
)

func TestCargoConfigurationRefusesUnsupportedSyntax(t *testing.T) {
	for _, raw := range []string{
		`[build]` + "\n" + `"rustc" = "wrapper"`,
		`build.rustc-wrapper = "wrapper"`,
		`build."rustc-workspace-wrapper" = "wrapper"`,
		`build = { rustdoc = "wrapper" }`,
		`target.'cfg(unix)'.runner = "wrapper"`,
		`[target.x]` + "\n" + `linker = "wrapper"`,
		`registry.global-credential-providers = ["wrapper"]`,
		`paths = ["injected"]`, `[env]` + "\n" + `RUSTC = "wrapper"`,
		`[alias]` + "\n" + `check = "!wrapper"`, `invalid = [`,
		"# comment\x00", "# invalid\xff",
	} {
		if safeCargoConfiguration([]byte(raw), false) {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{
		"[toolchain]\npath = 'wrapper'", "toolchain.path = 'wrapper'",
		"[toolchain]\nchannel = \"1.99.1'", "[toolchain]\nchannel = 'nightly'",
		"[toolchain]\nchannel='1.99.1'\nchannel='1.99.1'",
	} {
		if safeCargoConfiguration([]byte(raw), true) {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"", "# inert\n"} {
		if !safeCargoConfiguration([]byte(raw), false) {
			t.Errorf("refused inert %q", raw)
		}
	}
	if !safeCargoConfiguration([]byte("[toolchain]\nchannel='1.99.1'"), true) {
		t.Fatal("refused pinned toolchain")
	}
}

func TestCargoConfigurationPathAliasesRefuseBeforeMetadata(t *testing.T) {
	for _, location := range []string{
		".CARGO/config.toml", ".cargo/CONFIG.TOML", ".cargo/Config",
		"alpha/NeStEd/.CaRgO/CoNfIg.ToMl", "café/.CARGO/config.toml",
		"cafe\u0301/nested/.cargo/config.toml", "cafe\u0301/.CaRgO/CONFIG",
		"one/.CARGO/two/.cargo/CONFIG.TOML", "RUST-TOOLCHAIN.TOML",
		"cafe\u0301/nested/RuSt-ToOlChAiN", "ruſt-toolchain.toml",
	} {
		t.Run(location, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, location, []byte("# inert content still has ambiguous spelling\n"))
			writeFixture(t, root, "alpha/Cargo.toml", []byte("[package]\nname='alpha'\nversion='0.1.0'"))
			a := &graphAudit{root: root}
			if err := a.configuration(filepath.Join(root, location), location); err != nil {
				t.Fatal(err)
			}
			if !a.cargoBlocked || len(a.unknown) == 0 {
				t.Fatalf("alias accepted: %s", location)
			}
			report := Audit(context.Background(), root,
				[]catalog.Unit{unitOnly("plugin-alpha", "alpha", "web-linux")}, AuditOptions{})
			if !slices.ContainsFunc(report.Findings, func(f AuditFinding) bool {
				return f.Source == "alpha/Cargo.toml" &&
					f.Reason == "Cargo configuration blocks safe extraction"
			}) {
				t.Fatalf("metadata was not blocked: %+v", report)
			}
		})
	}
}
