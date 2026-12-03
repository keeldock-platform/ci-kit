package planner

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// safeCargoConfiguration recognises only an inert subset, never general TOML.
// Unknown syntax refuses extraction before Cargo can discover executable overrides.
func safeCargoConfiguration(raw []byte, toolchain bool) bool {
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return false
	}
	seen := map[string]bool{}
	table := false
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !toolchain {
			return false
		}
		if line == "[toolchain]" && !table {
			table = true
			continue
		}
		if !table {
			return false
		}
		key, _, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if !ok || seen[key] {
			return false
		}
		seen[key] = true
		switch key {
		case "channel":
			if !regexp.MustCompile(`^channel\s*=\s*(?:"[0-9]+\.[0-9]+\.[0-9]+"|'[0-9]+\.[0-9]+\.[0-9]+')$`).MatchString(line) {
				return false
			}
		case "profile":
			if !regexp.MustCompile(`^profile\s*=\s*(?:"minimal"|'minimal')$`).MatchString(line) {
				return false
			}
		case "components":
			if !regexp.MustCompile(`^components\s*=\s*\[\s*"rustfmt"\s*,\s*"clippy"\s*\]$`).MatchString(line) {
				return false
			}
		default:
			return false
		}
	}
	return !toolchain || seen["channel"]
}
