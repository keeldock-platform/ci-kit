package planner

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"github.com/keeldock-platform/ci-kit/internal/config"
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

type importProjection struct {
	root                   string
	projection             *nxProjection
	units                  map[string]catalog.Unit
	edges, resolved        map[[2]string]bool
	files, packages, roots map[string]string
	dependencies           map[string][]string
	owner                  func(string) string
}

func (p importProjection) collect() string {
	pattern := regexp.MustCompile(`(?:from\s*|import\s*)['"]([^'"]+)['"]`)
	for file, source := range p.files {
		if path.Base(file) == "package.json" {
			continue
		}
		for _, match := range pattern.FindAllStringSubmatch(source, -1) {
			if reason := p.resolve(file, source, match[1]); reason != "" {
				return reason
			}
		}
	}
	return ""
}

func (p importProjection) resolve(file, source, spec string) string {
	if strings.HasPrefix(spec, "node:") {
		return ""
	}
	from := p.owner(file)
	var targets []string
	var reason string
	if strings.HasPrefix(spec, ".") {
		name := path.Clean(path.Join(path.Dir(file), spec))
		if _, err := config.SafePath(p.root, name); err != nil {
			return "unresolved TypeScript input"
		}
		targets, reason = relativeTargets(p.root, name, source, spec, p.files)
	} else {
		pkg := strings.Split(spec, "/")[0]
		if strings.HasPrefix(spec, "@") {
			parts := strings.Split(spec, "/")
			if len(parts) < 2 {
				return "unresolved package import"
			}
			pkg = strings.Join(parts[:2], "/")
		}
		if !slices.Contains(p.dependencies[from], pkg) {
			return "undeclared package import"
		}
		if target := p.packages[pkg]; target == "" || target == from {
			return ""
		}
		targets, reason = packageTargets(packageImport{Specifier: spec, Source: source,
			Root: p.roots[pkg], Files: p.files})
		p.resolved[[2]string{from, pkg}] = reason == ""
	}
	if reason != "" {
		return reason
	}
	for _, input := range targets {
		target := p.owner(input)
		if target == "" {
			return "unowned TypeScript input"
		}
		if target != from {
			p.edges[[2]string{from, target}] = true
			scopedImport(p.projection, p.units[from], target, file, source)
		}
	}
	return ""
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
