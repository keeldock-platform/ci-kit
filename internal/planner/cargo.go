package planner

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
)

type cargoMetadata struct {
	WorkspaceRoot    string   `json:"workspace_root"`
	WorkspaceMembers []string `json:"workspace_members"`
	Packages         []struct {
		ID           string  `json:"id"`
		ManifestPath string  `json:"manifest_path"`
		Source       *string `json:"source"`
	} `json:"packages"`
	Resolve *struct {
		Nodes []struct {
			ID           string   `json:"id"`
			Dependencies []string `json:"dependencies"`
		} `json:"nodes"`
	} `json:"resolve"`
}

func cargoEdges(data []byte, root string, owner func(string) string) ([][2]string, string, string) {
	var metadata cargoMetadata
	if json.Unmarshal(data, &metadata) != nil || metadata.Resolve == nil ||
		metadata.WorkspaceRoot == "" || len(metadata.Packages) == 0 {
		return nil, "", "invalid cargo metadata"
	}
	packages := map[string]string{}
	all := map[string]bool{}
	for _, p := range metadata.Packages {
		if p.ID == "" || all[p.ID] || !filepath.IsAbs(p.ManifestPath) {
			return nil, "", "invalid cargo package identity"
		}
		all[p.ID] = true
		rel, err := filepath.Rel(root, p.ManifestPath)
		outside := err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
		if outside {
			if p.Source == nil {
				return nil, "", "external local cargo package"
			}
			continue
		}
		packages[p.ID] = owner(filepath.ToSlash(rel))
		if packages[p.ID] == "" {
			return nil, "", "unowned local cargo package"
		}
	}
	edges := [][2]string{}
	seen := map[string]bool{}
	for _, node := range metadata.Resolve.Nodes {
		if !all[node.ID] || seen[node.ID] {
			return nil, "", "invalid cargo resolve node"
		}
		seen[node.ID] = true
		from := packages[node.ID]
		for _, dependency := range node.Dependencies {
			if !all[dependency] {
				return nil, "", "unknown cargo resolve dependency"
			}
			to := packages[dependency]
			if from != "" && to != "" && from != to {
				edges = append(edges, [2]string{from, to})
			}
		}
	}
	for id := range all {
		if !seen[id] {
			return nil, "", "partial cargo resolve graph"
		}
	}
	return edges, metadata.WorkspaceRoot, ""
}

func (a *graphAudit) cargoFacts(data []byte, owner func(string) string) []string {
	var metadata cargoMetadata
	if json.Unmarshal(data, &metadata) != nil {
		return nil
	}
	paths := map[string]string{}
	manifests := []string{}
	for _, pkg := range metadata.Packages {
		rel, err := filepath.Rel(a.root, pkg.ManifestPath)
		if err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		paths[pkg.ID] = filepath.ToSlash(rel)
		manifests = append(manifests, pkg.ManifestPath)
		if slices.Contains(metadata.WorkspaceMembers, pkg.ID) {
			for _, config := range a.workspaceInputs(metadata.WorkspaceRoot) {
				a.record(owner(paths[pkg.ID]), owner(config), paths[pkg.ID], config, "cargo-config")
			}
		}
	}
	for _, node := range metadata.Resolve.Nodes {
		from := paths[node.ID]
		if from == "" {
			continue
		}
		for _, id := range node.Dependencies {
			if to := paths[id]; to != "" && owner(from) != owner(to) {
				a.record(owner(from), owner(to), from, to, "cargo-resolve-all-features")
			}
		}
	}
	return manifests
}
