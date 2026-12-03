package planner

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

func relativeTargets(root, name, source, spec string, files map[string]string) ([]string, string) {
	if entry, ok := resolveSource(name, files); ok {
		return moduleTargets(source, spec, entry, files)
	}
	stat, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name)))
	if err == nil && stat.Mode().IsRegular() {
		return []string{name}, ""
	}
	return nil, "unresolved TypeScript input"
}

type packageImport struct {
	Specifier, Source, Root string
	Files                   map[string]string
}

var namedImport = regexp.MustCompile(
	`(?:import|export)\s+(?:type\s+)?\{([^}]+)\}\s+from\s*['"]([^'"]+)['"]`)
var localExport = regexp.MustCompile(
	`\bexport\s+(?:declare\s+)?(?:const|let|var|function|class|interface|type|enum)\s+(\w+)`)
var barrelExport = regexp.MustCompile(
	`export\s+(?:type\s+)?(?:\{[^}]+\}|\*)\s+from\s*['"][^'"]+['"]\s*;?`)

func exportOnly(source string) bool {
	return strings.TrimSpace(barrelExport.ReplaceAllString(source, "")) == ""
}

func moduleTargets(source, specifier, entry string, files map[string]string) ([]string, string) {
	names := importedNames(source, specifier)
	if len(names) == 0 {
		if exportOnly(files[entry]) {
			return nil, "unclassified barrel import"
		}
		return []string{entry}, ""
	}
	targets := []string{}
	for _, name := range names {
		target, ok := exportedTarget(entry, files[entry], name, files)
		if !ok {
			return nil, "unresolved module export"
		}
		targets = append(targets, target)
	}
	return targets, ""
}

func importedNames(source, specifier string) []string {
	names := []string{}
	for _, match := range namedImport.FindAllStringSubmatch(source, -1) {
		if match[2] != specifier {
			continue
		}
		for _, item := range strings.Split(match[1], ",") {
			parts := strings.Fields(strings.TrimSpace(item))
			if len(parts) > 0 && parts[0] == "type" {
				parts = parts[1:]
			}
			if len(parts) > 0 {
				names = append(names, parts[0])
			}
		}
	}
	return names
}

func packageTargets(request packageImport) ([]string, string) {
	entry, ok := packageEntry(request.Root, request.Specifier, request.Files)
	if !ok {
		return nil, "unresolved package export"
	}
	targets, reason := moduleTargets(request.Source, request.Specifier, entry, request.Files)
	slices.Sort(targets)
	return slices.Compact(targets), reason
}

func packageEntry(root, specifier string, files map[string]string) (string, bool) {
	key, ok := packageSubpath(specifier)
	if !ok {
		return "", false
	}
	var pkg struct {
		Main, Module, Types string
		Exports             json.RawMessage
	}
	if json.Unmarshal([]byte(files[root+"/package.json"]), &pkg) != nil {
		return "", false
	}
	if len(pkg.Exports) > 0 {
		target, ok := exactPackageExport(pkg.Exports, key)
		if !ok {
			return "", false
		}
		return resolveSource(path.Join(root, target), files)
	}
	if key != "." {
		return resolveSource(path.Join(root, key[2:]), files)
	}
	entry := pkg.Module
	if entry == "" {
		entry = pkg.Main
	}
	if entry == "" {
		entry = pkg.Types
	}
	if entry != "" {
		if !safePackageEntry(strings.TrimPrefix(entry, "./")) {
			return "", false
		}
		return resolveSource(path.Join(root, entry), files)
	}
	for _, candidate := range []string{root + "/src/index", root + "/index"} {
		if file, ok := resolveSource(candidate, files); ok {
			return file, true
		}
	}
	return "", false
}

func packageSubpath(specifier string) (string, bool) {
	parts := strings.Split(specifier, "/")
	count := 1
	if strings.HasPrefix(specifier, "@") {
		count = 2
	}
	if len(parts) < count || !safePackageEntry(specifier) {
		return "", false
	}
	if len(parts) == count {
		return ".", true
	}
	return "./" + strings.Join(parts[count:], "/"), true
}

func exactPackageExport(data json.RawMessage, key string) (string, bool) {
	var target string
	if json.Unmarshal(data, &target) == nil {
		if key != "." {
			return "", false
		}
	} else {
		var exports map[string]json.RawMessage
		if json.Unmarshal(data, &exports) != nil || json.Unmarshal(exports[key], &target) != nil {
			return "", false
		}
	}
	if !strings.HasPrefix(target, "./") || !safePackageEntry(target[2:]) {
		return "", false
	}
	return target, true
}

func safePackageEntry(entry string) bool {
	if strings.ContainsAny(entry, "\\:*?#\x00") {
		return false
	}
	for _, part := range strings.Split(entry, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func resolveSource(name string, files map[string]string) (string, bool) {
	for _, suffix := range []string{"", ".ts", ".tsx", ".js", ".jsx", "/index.ts", "/index.js"} {
		candidate := name + suffix
		if _, ok := files[candidate]; ok {
			return candidate, true
		}
	}
	return "", false
}

func exportedTarget(entry, source, name string, files map[string]string) (string, bool) {
	for _, match := range namedImport.FindAllStringSubmatch(source, -1) {
		if !strings.HasPrefix(match[2], ".") {
			continue
		}
		for _, item := range strings.Split(match[1], ",") {
			parts := strings.Fields(strings.TrimSpace(item))
			if len(parts) > 0 && parts[len(parts)-1] == name {
				return resolveSource(path.Join(path.Dir(entry), match[2]), files)
			}
		}
	}
	for _, match := range localExport.FindAllStringSubmatch(source, -1) {
		if match[1] == name {
			return entry, true
		}
	}
	return "", false
}
