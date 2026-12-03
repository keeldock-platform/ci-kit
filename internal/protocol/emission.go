package protocol

import (
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/keeldock-platform/ci-kit/schemas"
)

// ObservedWork is supplied by the trusted captured supervisor, never source stdout or a descriptor.
// Original child exits stay in private capture; ExitCode uses the existing protocol exit vocabulary.
type ObservedWork struct {
	Identity Identity    `json:"identity"`
	Work     WorkBinding `json:"work"`
	Platform string      `json:"platform"`
	Stages   []Stage     `json:"stages"`
	ExitCode int         `json:"exit_code"`
}

func workIdentity(identity Identity) bool {
	for _, value := range []*string{identity.SourceSHA, identity.BaseSHA,
		identity.ControlSHA, identity.KitSHA} {
		if value == nil || !SHA(*value) {
			return false
		}
	}
	for _, value := range []*string{identity.CompositionSHA256, identity.SelectorSHA256} {
		if value == nil || !Digest(*value) {
			return false
		}
	}
	return identity.Concern != nil && concernPattern.MatchString(*identity.Concern) &&
		identity.CIRepo != nil && regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`).
		MatchString(*identity.CIRepo) && identity.RunID != nil && Numeric(*identity.RunID) &&
		identity.WorkflowID != nil && Numeric(*identity.WorkflowID) && identity.Attempt != nil &&
		*identity.Attempt > 0 && identity.RequestID != nil && UUID(*identity.RequestID) &&
		identity.URL != nil && *identity.URL == "https://github.com/"+*identity.CIRepo+
		"/actions/runs/"+*identity.RunID && identity.Purpose != nil &&
		slices.Contains([]string{"admission", "feedback"}, *identity.Purpose)
}

// EmitWork uses the canonical result-v1 owner and requires every actual lifecycle stage.
// It formats evidence; authentication, sealing and authoritative admission remain separate owners.
func EmitWork(observed ObservedWork, version string) (Result, error) {
	bad := errors.New("invalid work evidence")
	if !workIdentity(observed.Identity) || !slices.Contains(Platforms, observed.Platform) ||
		len(observed.Stages) != len(Slots) ||
		observed.ExitCode < 0 || observed.ExitCode > 8 || version == "" || len(version) > 128 {
		return Result{}, bad
	}
	seen := map[string]bool{}
	allPassed := true
	for _, stage := range observed.Stages {
		if seen[stage.Slot] || !slices.Contains(Slots, stage.Slot) ||
			stage.Platform == nil || *stage.Platform != observed.Platform ||
			stage.StartedAt == nil || stage.CompletedAt == nil {
			return Result{}, bad
		}
		start, startError := time.Parse(time.RFC3339Nano, *stage.StartedAt)
		end, endError := time.Parse(time.RFC3339Nano, *stage.CompletedAt)
		if startError != nil || endError != nil || end.Before(start) ||
			stage.State == "passed" && stage.FailureClass != nil {
			return Result{}, bad
		}
		seen[stage.Slot] = true
		allPassed = allPassed && stage.State == "passed"
	}
	if observed.ExitCode == 0 && !allPassed || observed.ExitCode != 0 && allPassed {
		return Result{}, bad
	}
	result := New("run", version, true)
	result.Identity, result.Work, result.Stages = observed.Identity, &observed.Work, observed.Stages
	result.Coverage.Expected = []string{observed.Platform}
	if observed.ExitCode == 0 {
		result.State = "passed"
		result.Coverage.Completed = []string{observed.Platform}
		result.AdmissionEligible = observed.Identity.Purpose != nil &&
			*observed.Identity.Purpose == "admission"
	} else {
		result.Fail(observed.ExitCode, "check_failed")
	}
	raw, err := result.Bytes()
	var value any
	if err != nil || json.Unmarshal(raw, &value) != nil || result.ValidateSemantics() != nil ||
		schemas.Validate("urn:keeldock:kd-ci:result:1", value) != nil {
		return Result{}, bad
	}
	return result, nil
}
