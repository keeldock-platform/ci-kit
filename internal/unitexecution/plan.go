// Package unitexecution composes canonical owners inside an already acquired trusted source job.
package unitexecution

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"github.com/keeldock-platform/ci-kit/internal/config"
	provider "github.com/keeldock-platform/ci-kit/internal/github"
	"github.com/keeldock-platform/ci-kit/internal/planner"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
)

var ErrBinding = errors.New("unit-plan-binding")

// PlanRequest is private trusted composition, never a public dispatch or source-authored receipt.
type PlanRequest struct {
	Sources       map[string]catalog.CompositionSource `json:"sources"`
	RootAlias     string                               `json:"root_alias"`
	SourceSHA     string                               `json:"source_sha"`
	BaseSHA       string                               `json:"base_sha"`
	ToolDirectory string                               `json:"tool_directory"`
	Executables   map[string]string                    `json:"executables"`
}

// Snapshot preserves the canonical plan; metadata is private and excluded from public outputs.
type Snapshot struct {
	Plan      planner.Result            `json:"plan"`
	Catalogue []catalog.Unit            `json:"catalogue"`
	Origins   map[string]string         `json:"origins"`
	Shared    map[string]catalog.Shared `json:"shared"`
}

func verifyHead(ctx context.Context, source catalog.CompositionSource) error {
	if !protocol.SHA(source.SHA) || !filepath.IsAbs(source.Root) {
		return ErrBinding
	}
	head, err := provider.Git(ctx, source.Root, 1024, "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != source.SHA {
		return ErrBinding
	}
	return nil
}

func verifySource(ctx context.Context, source catalog.CompositionSource) error {
	if verifyHead(ctx, source) != nil {
		return ErrBinding
	}
	dirty, err := provider.Git(ctx, source.Root, 1<<20, "status", "--porcelain", "-z",
		"--untracked-files=all", "--ignored")
	if err != nil || len(dirty) != 0 {
		return ErrBinding
	}
	return nil
}

// FullSnapshot runs the existing catalogue and planner at exact current checkouts.
// All waves stay full; this cannot enable affected admission or confer source acquisition authority.
func FullSnapshot(ctx context.Context, request PlanRequest) (Snapshot, error) {
	root, ok := request.Sources[request.RootAlias]
	if !ok || root.SHA != request.SourceSHA || !protocol.SHA(request.BaseSHA) ||
		len(request.Sources) < 1 || len(request.Sources) > 32 {
		return Snapshot{}, ErrBinding
	}
	git, err := provider.TrustedExecutable("git", root.Root)
	if err != nil || request.Executables["git"] != git {
		return Snapshot{}, ErrBinding
	}
	shared := map[string]catalog.Shared{}
	for alias, source := range request.Sources {
		if !config.Alias(alias) || verifySource(ctx, source) != nil {
			return Snapshot{}, ErrBinding
		}
		for _, tool := range request.Executables {
			if !filepath.IsAbs(tool) || !catalog.OutsideRoot(source.Root, tool) {
				return Snapshot{}, ErrBinding
			}
		}
		cfgRaw, err := provider.Git(ctx, source.Root, 1<<20, "show", source.SHA+":.kd-ci.json")
		cfg, decodeError := config.DecodeRepository(source.Root, cfgRaw)
		if err != nil || decodeError != nil {
			return Snapshot{}, ErrBinding
		}
		sharedRaw, err := provider.Git(ctx, source.Root, catalog.MaxDescriptorBytes,
			"show", source.SHA+":"+cfg.SharedUnits)
		definition, decodeError := catalog.DecodeShared(sharedRaw)
		if err != nil || decodeError != nil {
			return Snapshot{}, ErrBinding
		}
		shared[alias] = definition
	}
	if _, err = provider.Git(ctx, root.Root, 1024, "merge-base", "--is-ancestor",
		request.BaseSHA, request.SourceSHA); err != nil {
		return Snapshot{}, ErrBinding
	}
	units, origins, err := catalog.LoadCompositionAt(ctx, request.Sources, git)
	if err != nil {
		return Snapshot{}, ErrBinding
	}
	plan, err := planner.Plan(root.Root, units, planner.Options{Context: ctx, Mode: "full",
		Base: request.BaseSHA, SHA: request.SourceSHA, Admission: true,
		ToolDirectory: request.ToolDirectory, Executables: request.Executables})
	if err != nil || len(plan.Selected) == 0 {
		return Snapshot{}, ErrBinding
	}
	return Snapshot{plan, units, origins, shared}, nil
}
