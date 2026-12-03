package planner

import "testing"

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
