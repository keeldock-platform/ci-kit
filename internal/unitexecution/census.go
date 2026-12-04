package unitexecution

import (
	"context"

	"github.com/keeldock-platform/ci-kit/internal/catalog"
	"github.com/keeldock-platform/ci-kit/internal/planner"
)

// Classification contains observed canonical census/ancestor checks, not caller authority flags.
type Classification struct {
	Kind            string `json:"kind"`
	HistoryComplete bool   `json:"history_complete"`
	PathsVerified   bool   `json:"paths_verified"`
}

func Census(ctx context.Context, request PlanRequest) (Classification, error) {
	snapshot, err := FullSnapshot(ctx, request)
	if err != nil {
		return Classification{}, err
	}
	for _, source := range request.Sources {
		units := []catalog.Unit{}
		for _, unit := range snapshot.Catalogue {
			if snapshot.Origins[unit.ID] == source.Root {
				units = append(units, unit)
			}
		}
		if _, err = planner.FullCensus(ctx, planner.CensusRequest{Root: source.Root,
			Revision: source.SHA, Units: units, Executables: request.Executables}); err != nil {
			return Classification{}, ErrBinding
		}
	}
	return Classification{Kind: "work", HistoryComplete: true, PathsVerified: true}, nil
}
