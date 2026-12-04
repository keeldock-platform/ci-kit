package planner

import (
	"context"
	"slices"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
)

type CensusRequest struct {
	Root, Revision string
	Units          []catalog.Unit
	Executables    map[string]string
}

// FullCensus uses the existing graph metadata owner's resolution for immutable tracked paths.
// Overlapping glob scopes are normal for global inputs; they are not a new ownership policy.
func FullCensus(ctx context.Context, request CensusRequest) (int, error) {
	if ctx == nil || len(request.Units) == 0 || validateOwnedRoots(request.Units) != nil {
		return 0, ErrInvalid
	}
	ctx = context.WithValue(ctx, toolRegistryKey{}, request.Executables)
	raw, err := git(ctx, request.Root, "ls-tree", "-r", "--name-only", "-z", request.Revision)
	if err != nil || len(raw) == 0 || len(raw) > 8<<20 {
		return 0, ErrInvalid
	}
	paths := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(paths) > 100000 {
		return 0, ErrInvalid
	}
	roots := map[string]string{}
	for _, unit := range request.Units {
		if unit.Root != "." {
			roots[unit.Root] = unit.ID
		}
	}
	owner := metadataOwner(roots, request.Units)
	for _, path := range paths {
		if ctx.Err() != nil || !safeTransport(path) || owner(path) == "" {
			return 0, ErrInvalid
		}
	}
	return len(paths), nil
}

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
