package planner

import (
	"slices"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

func validateOwnedRoots(units []catalog.Unit) error {
	seen := map[string]bool{}
	for _, u := range units {
		if u.Root == "." || u.Root == "" {
			continue
		}
		if seen[u.Root] {
			return ErrInvalid
		}
		seen[u.Root] = true
	}
	return nil
}

func validatePathOwners(units []catalog.Unit, paths []string) error {
	for _, path := range paths {
		owner := ""
		for _, u := range units {
			if !isResidualOwner(u, units, path) || !ownsPath(u, path) {
				continue
			}
			if owner != "" {
				return ErrInvalid
			}
			owner = u.ID
		}
	}
	return nil
}

func ownsPath(u catalog.Unit, path string) bool {
	patterns := append(slices.Clone(u.Paths), u.TestPaths...)
	for _, c := range u.Checks {
		patterns = append(patterns, c.Paths...)
		patterns = append(patterns, c.TestPaths...)
	}
	return matchAny(path, patterns)
}
