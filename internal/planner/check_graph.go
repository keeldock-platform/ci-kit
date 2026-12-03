package planner

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

type nxCheck struct {
	Name   string              `json:"name"`
	Unit   string              `json:"unit"`
	Check  string              `json:"check"`
	Groups map[string][]string `json:"groups"`
}

func checkName(unit, check string) string { return unit + "#" + check }

func ownedChecks(u catalog.Unit, path string) []string {
	checks := []string{}
	for name, c := range u.Checks {
		patterns := append(append(slices.Clone(c.Paths), c.TestPaths...), c.Inputs...)
		if matchAny(path, patterns) {
			checks = append(checks, name)
		}
	}
	if len(checks) == 0 {
		for name := range u.Checks {
			checks = append(checks, name)
		}
	}
	sort.Strings(checks)
	return checks
}

func scopedImport(p *nxProjection, from catalog.Unit, target, path, source string) {
	key := from.ID + "\x00" + target
	checks := ownedChecks(from, path)
	if exportOnly(source) {
		checks = slices.DeleteFunc(checks, func(check string) bool {
			return check != "types" && check != "format" && check != "lint"
		})
	}
	p.Scopes[key] = append(p.Scopes[key], checks...)
}

func projectChecks(p *nxProjection, units []catalog.Unit) {
	byID := map[string]catalog.Unit{}
	for _, u := range units {
		byID[u.ID] = u
		residual := append(append(slices.Clone(u.Paths), u.TestPaths...), u.Inputs...)
		for _, c := range u.Checks {
			patterns := append(append(slices.Clone(c.Paths), c.TestPaths...), c.Inputs...)
			for _, pattern := range patterns {
				residual = append(residual, "!"+pattern)
			}
		}
		for _, other := range units {
			if strings.HasPrefix(other.Root, u.Root+"/") {
				residual = append(residual, "!"+other.Root+"/**")
			}
		}
		for check, c := range u.Checks {
			inputs := append(slices.Clone(c.Paths), c.TestPaths...)
			if check != "types" {
				inputs = append(inputs, nestedExclusions(u, units)...)
			}
			shared := append(slices.Clone(u.Inputs), c.Inputs...)
			p.Checks = append(p.Checks, nxCheck{Name: checkName(u.ID, check), Unit: u.ID,
				Check: check, Groups: map[string][]string{
					"direct": inputs, "residual": residual, "shared": shared}})
		}
	}
	for _, edge := range p.Edges {
		from, target := byID[edge[0]], byID[edge[1]]
		for _, check := range dependencyChecks(*p, from, target.ID) {
			for targetCheck := range target.Checks {
				p.CheckEdges = append(p.CheckEdges,
					[2]string{checkName(from.ID, check), checkName(target.ID, targetCheck)})
			}
		}
	}
	sort.Slice(p.Checks, func(i, j int) bool { return p.Checks[i].Name < p.Checks[j].Name })
}

func nestedExclusions(u catalog.Unit, units []catalog.Unit) []string {
	patterns := []string{}
	for _, other := range units {
		if strings.HasPrefix(other.Root, u.Root+"/") {
			patterns = append(patterns, "!"+other.Root+"/**")
		}
	}
	return patterns
}

func metadataOwner(roots map[string]string, units []catalog.Unit) func(string) string {
	return func(rel string) string {
		best, found := "", ""
		for _, unit := range units {
			if ownsPath(unit, rel) && len(unit.Root) > len(best) {
				best, found = unit.Root, unit.ID
			}
		}
		if found != "" {
			return found
		}
		for root, id := range roots {
			if (rel == root || strings.HasPrefix(rel, root+"/")) && len(root) > len(best) {
				best, found = root, id
			}
		}
		if found == "" {
			return sharedOwner(units, rel)
		}
		return found
	}
}

func sharedOwner(units []catalog.Unit, path string) string {
	found := ""
	for _, u := range units {
		if u.Root != "." {
			continue
		}
		patterns := append(append(slices.Clone(u.Paths), u.TestPaths...), u.Inputs...)
		if !matchAny(path, patterns) {
			continue
		}
		if found != "" {
			return ""
		}
		found = u.ID
	}
	return found
}

func isResidualOwner(u catalog.Unit, units []catalog.Unit, path string) bool {
	for _, pattern := range nestedExclusions(u, units) {
		if matchAny(path, []string{pattern[1:]}) {
			return false
		}
	}
	return true
}

func dependencyExpansion(affected []string, deps map[string][]string) map[string]bool {
	expanded := map[string]bool{}
	for _, name := range affected {
		for _, target := range deps[name] {
			if slices.Contains(affected, target) {
				expanded[name] = true
			}
		}
	}
	return expanded
}

func dependencyChecks(p nxProjection, from catalog.Unit, target string) []string {
	checks := []string{}
	global := slices.Contains(from.DependsOn, target) ||
		slices.Contains(from.OptionalContracts, target)
	for name, c := range from.Checks {
		if global || slices.Contains(c.DependsOn, target) {
			checks = append(checks, name)
		}
	}
	scoped, known := p.Scopes[from.ID+"\x00"+target]
	checks = append(checks, scoped...)
	if !known && len(checks) == 0 {
		for name := range from.Checks {
			checks = append(checks, name)
		}
	}
	sort.Strings(checks)
	return slices.Compact(checks)
}

func selectedChecks(affected []string, units []catalog.Unit) map[string]map[string]bool {
	selected := map[string]map[string]bool{}
	for _, u := range units {
		for check := range u.Checks {
			if !slices.Contains(affected, checkName(u.ID, check)) {
				continue
			}
			if selected[u.ID] == nil {
				selected[u.ID] = map[string]bool{}
			}
			selected[u.ID][check] = true
		}
	}
	return selected
}

func selectionReasons(paths, affected []string, dependencies map[string][]string) []string {
	reasons := []string{}
	for _, path := range paths {
		for _, name := range dependencies["input:"+path] {
			reasons = append(reasons, "input: "+path+" -> "+name)
		}
	}
	for _, name := range affected {
		reasons = append(reasons, "affected check: "+name)
		for _, target := range dependencies[name] {
			if slices.Contains(affected, target) {
				reasons = append(reasons, "dependency: "+target+" -> "+name)
			}
		}
	}
	sort.Strings(reasons)
	return slices.Compact(reasons)
}

func recordInputReasons(p nxProjection, paths []string, dependencies map[string][]string) {
	for _, path := range paths {
		for _, c := range p.Checks {
			if checkTouched(c, []string{path}) {
				dependencies["input:"+path] = append(dependencies["input:"+path], c.Name)
			}
		}
	}
}

func projectedChanges(root string, p nxProjection, paths []string) ([]string, error) {
	if len(p.Checks)*len(paths) > 10000000 {
		return nil, ErrInvalid
	}
	changed := []string{}
	for _, c := range p.Checks {
		if !checkTouched(c, paths) {
			continue
		}
		name := ".ci-checks/" + c.Name + "/input"
		path := filepath.Join(root, filepath.FromSlash(name))
		if os.MkdirAll(filepath.Dir(path), 0700) != nil {
			return nil, ErrInvalid
		}
		if os.WriteFile(path, nil, 0600) != nil {
			return nil, ErrInvalid
		}
		changed = append(changed, name)
	}
	if len(changed) == 0 {
		return nil, ErrInvalid
	}
	sort.Strings(changed)
	return changed, nil
}

func checkTouched(c nxCheck, paths []string) bool {
	for _, group := range c.Groups {
		positive, negative := []string{}, []string{}
		for _, pattern := range group {
			if strings.HasPrefix(pattern, "!") {
				negative = append(negative, pattern[1:])
			} else {
				positive = append(positive, pattern)
			}
		}
		for _, path := range paths {
			if matchAny(path, positive) && !matchAny(path, negative) {
				return true
			}
		}
	}
	return false
}
