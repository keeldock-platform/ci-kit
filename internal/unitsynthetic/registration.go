// Package unitsynthetic owns the separately reviewed synthetic-only source/ref contract.
package unitsynthetic

import (
	"bytes"
	"context"
	"errors"

	"github.com/keeldock-platform/ci-kit/internal/config"
	provider "github.com/keeldock-platform/ci-kit/internal/github"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
)

var ErrRefused = errors.New("unit-synthetic-registration-refused")

// Context is actual provider/acquisition readback, never a source-authored success receipt.
type Context struct {
	Repository, Actor, Ref, WorkflowID, ControlSHA, KitSHA string
	SourceRepository, SourceMapSHA256                      string
	SourceRepositoryID, CallerRepositoryID                 int64
	SourceSHA, BaseSHA                                     string
}

func Validate(authority provider.Registration, current Context) error {
	if authority.Caller.ID != current.CallerRepositoryID ||
		authority.Validate() != nil || authority.Concern != "canary" || authority.Qualified ||
		authority.Incident || !authority.CapacityAvailable ||
		authority.Caller.Repository != "keeldock-platform/platform-ci" ||
		authority.Caller.WorkflowPath != ".github/workflows/source-ci.yml" ||
		authority.Caller.Repository != current.Repository || authority.Caller.Actor != current.Actor ||
		authority.Caller.WorkflowID != current.WorkflowID ||
		authority.Source.Repository != current.SourceRepository ||
		authority.Source.ID != current.SourceRepositoryID ||
		authority.SourceMapSHA256 != current.SourceMapSHA256 ||
		authority.ControlSHA != current.ControlSHA || authority.KitSHA != current.KitSHA ||
		current.Ref != "refs/heads/"+protocol.UnitCanaryRef ||
		!protocol.SHA(current.SourceSHA) || !protocol.SHA(current.BaseSHA) {
		return ErrRefused
	}
	return nil
}

// Verify reuses the admitted registration and signed source instead of another tree manifest.
func Verify(ctx context.Context, root string, current Context) error {
	authority, err := provider.RegistrationAt(ctx, root, current.BaseSHA)
	if err != nil || Validate(authority, current) != nil {
		return ErrRefused
	}
	raw, err := provider.Git(ctx, root, 16<<10, "show", current.BaseSHA+":ci/registration.json")
	candidate, candidateError := provider.Git(ctx, root, 16<<10,
		"show", current.SourceSHA+":ci/registration.json")
	if err != nil || candidateError != nil || !bytes.Equal(raw, candidate) {
		return ErrRefused
	}
	cfgRaw, err := provider.Git(ctx, root, 1<<20, "show", current.SourceSHA+":.kd-ci.json")
	cfg, decodeError := config.DecodeRepository(root, cfgRaw)
	if err != nil || decodeError != nil || cfg.Concern != "canary" || cfg.CompositionLock != "" {
		return ErrRefused
	}
	return nil
}
