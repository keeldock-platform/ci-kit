package protocol

import (
	"strings"
	"testing"
)

func observedFixture() ObservedWork {
	i := Identity{Concern: Ptr("sample"), SourceSHA: Ptr(strings.Repeat("a", 40)),
		BaseSHA: Ptr(strings.Repeat("b", 40)), ControlSHA: Ptr(strings.Repeat("c", 40)),
		KitSHA: Ptr(strings.Repeat("d", 40)), CompositionSHA256: Ptr(strings.Repeat("e", 64)),
		SelectorSHA256: Ptr(strings.Repeat("f", 64)),
		RequestID:      Ptr("11111111-1111-4111-8111-111111111111"), CIRepo: Ptr("example/public"),
		WorkflowID: Ptr("10"), RunID: Ptr("20"), Attempt: Ptr(1),
		URL: Ptr("https://github.com/example/public/actions/runs/20"), Purpose: Ptr("admission")}
	stages := []Stage{}
	for _, slot := range Slots {
		stages = append(stages, Stage{Slot: slot, Platform: Ptr("linux-debian"), State: "passed",
			StartedAt: Ptr("2026-12-03T20:00:00Z"), CompletedAt: Ptr("2026-12-03T20:00:01Z")})
	}
	return ObservedWork{i, WorkBinding{strings.Repeat("a", 64), "s00000"}, "linux-debian", stages, 0}
}

func TestCanonicalEmissionRequiresEveryObservedLifecycleStage(t *testing.T) {
	observed := observedFixture()
	result, err := EmitWork(observed, "synthetic")
	if err != nil || !result.AdmissionEligible || result.Work.Slot != "s00000" {
		t.Fatal("complete canonical emission refused")
	}
	for index := range observed.Stages {
		changed := observedFixture()
		changed.Stages = append(changed.Stages[:index], changed.Stages[index+1:]...)
		if _, err := EmitWork(changed, "synthetic"); err == nil {
			t.Fatal("missing observed lifecycle stage accepted")
		}
	}
}

func TestFailedCleanupPreservesFailureAndNeverEmitsGreen(t *testing.T) {
	observed := observedFixture()
	observed.Stages[5].State = "failed"
	observed.Stages[5].FailureClass = Ptr("cleanup")
	if _, err := EmitWork(observed, "synthetic"); err == nil {
		t.Fatal("failed cleanup relabelled as protocol success")
	}
	observed.ExitCode = 1
	result, err := EmitWork(observed, "synthetic")
	if err != nil || result.OK || result.AdmissionEligible || result.ExitCode != 1 {
		t.Fatal("failed canonical evidence lost its exit")
	}
}

func TestDuplicateUnobservedTimeAndPrivateBindingRefuse(t *testing.T) {
	for _, mutate := range []func(*ObservedWork){
		func(o *ObservedWork) { o.Stages[0] = o.Stages[1] },
		func(o *ObservedWork) { o.Stages[0].StartedAt = nil },
		func(o *ObservedWork) { o.Stages[0].CompletedAt = Ptr("2020-01-01T00:00:00Z") },
		func(o *ObservedWork) { o.Work.Slot = "private-name" },
		func(o *ObservedWork) { o.Identity.SourceSHA = nil },
	} {
		observed := observedFixture()
		mutate(&observed)
		if _, err := EmitWork(observed, "synthetic"); err == nil {
			t.Fatal("unbound or unobserved evidence accepted")
		}
	}
}
