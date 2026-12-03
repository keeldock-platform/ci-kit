// Package sourceinput extracts explicit Rust input contracts without executing source.
package sourceinput

import (
	"path"
	"regexp"
	"strings"
)

// Read is a source-proven input or an explicit unresolved expression.
type Read struct {
	Path, Kind, Unknown string
}

var include = regexp.MustCompile(
	`(?s)^\s*(?:std::)?(include_str|include_bytes|include)!\s*\(\s*"([^"\n]+)"\s*\)\s*$`)
var environment = regexp.MustCompile(`\b(?:option_env|env)!\s*\(\s*"([^"\n]+)"`)
var rerun = regexp.MustCompile(`cargo(?::|::)rerun-if-changed=([^"\n{}]+)`)
var dynamic = regexp.MustCompile(`^\s*(?:std::)?(?:include_str|include_bytes|include)!\s*\(`)
var fsRead = regexp.MustCompile(`\b(?:fs::(?:read_to_string|read|read_dir)|File::open)\s*\(`)
var literalRead = regexp.MustCompile(
	`\b(?:fs::(?:read_to_string|read|read_dir)|File::open)\s*\(\s*"([^"\n]+)"`)
var envRead = regexp.MustCompile(`(?:std::)?env::(?:var|var_os)\s*\(`)
var modulePath = regexp.MustCompile(`^#\s*\[\s*path\s*=\s*"([^"\n]+)"\s*\]$`)

// Reads retains dynamic operations as unknowns; literal includes are relative to their source.
func Reads(file, source string) []Read {
	if !strings.HasSuffix(file, ".rs") {
		if strings.HasSuffix(file, ".py") || strings.HasSuffix(file, ".sh") ||
			strings.HasSuffix(file, ".go") {
			return []Read{{Unknown: "non-module executable input language requires classification"}}
		}
		return nil
	}
	result := []Read{}
	if match := modulePath.FindStringSubmatch(source); match != nil {
		input := path.Clean(path.Join(path.Dir(file), match[1]))
		if strings.HasPrefix(match[1], "/") || input == ".." || strings.HasPrefix(input, "../") {
			return []Read{{Unknown: "external Rust module input"}}
		}
		return []Read{{Path: input, Kind: "rust-module-file"}}
	}
	matches := include.FindAllStringSubmatch(source, -1)
	for _, match := range matches {
		input := path.Clean(path.Join(path.Dir(file), match[2]))
		if strings.HasPrefix(match[2], "/") || input == ".." || strings.HasPrefix(input, "../") {
			result = append(result, Read{Unknown: "external literal include"})
		} else {
			result = append(result, Read{Path: input, Kind: "rust-include"})
		}
	}
	if len(matches) != len(dynamic.FindAllStringIndex(source, -1)) {
		result = append(result, Read{Unknown: "dynamic Rust include/generated input"})
	}
	for _, match := range environment.FindAllStringSubmatch(source, -1) {
		if match[1] != "CARGO_MANIFEST_DIR" && !strings.HasPrefix(match[1], "CARGO_PKG_") {
			result = append(result, Read{Unknown: "environment input: " + match[1]})
		}
	}
	if envRead.MatchString(source) {
		result = append(result, Read{Unknown: "runtime environment input"})
	}
	if strings.Contains(source, "std::env") && !envRead.MatchString(source) {
		result = append(result, Read{Unknown: "environment import needs input classification"})
	}
	for _, match := range rerun.FindAllStringSubmatch(source, -1) {
		if path.Base(file) == "build.rs" {
			result = append(result, Read{Path: path.Join(path.Dir(file), match[1]),
				Kind: "cargo-rerun-input"})
		} else {
			result = append(result, Read{Unknown: "build input producer requires classification"})
		}
	}
	if strings.Contains(source, "rerun-if-env-changed=") {
		result = append(result, Read{Unknown: "build environment input"})
	}
	for _, match := range literalRead.FindAllStringSubmatch(source, -1) {
		result = append(result, Read{Unknown: "cwd-relative file input: " + match[1]})
	}
	if len(fsRead.FindAllStringIndex(source, -1)) > len(literalRead.FindAllStringIndex(source, -1)) {
		result = append(result, Read{Unknown: "dynamic Rust filesystem input"})
	}
	if strings.Contains(source, "::fs") && !fsRead.MatchString(source) {
		result = append(result, Read{Unknown: "filesystem import needs input classification"})
	}
	return result
}
