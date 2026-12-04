package unitexecution

import (
	"context"
	"strings"
	"testing"

	provider "github.com/keeldock-platform/ci-kit/internal/github"
)

func TestRegistrationAdapterRequiresOrdinarySchemaAndCurrentTuple(t *testing.T) {
	r := provider.Registration{SchemaVersion: 1, Concern: "core", KitAPI: 1,
		Source: provider.RegisteredRepository{Repository: "sample/source", ID: 1,
			TargetBranch: "main"},
		Caller: provider.RegisteredCaller{Repository: "sample/control", ID: 2,
			WorkflowID: "123", WorkflowPath: ".github/workflows/source-ci.yml", Actor: "operator"},
		ControlSHA: strings.Repeat("a", 40), KitSHA: strings.Repeat("b", 40),
		Platforms: []string{"linux-debian"}, Slots: []string{"checks"}, SigningPolicy: "ssh-v1",
		CompositionSHA256: strings.Repeat("c", 64), SourceMapSHA256: strings.Repeat("d", 64)}
	request := RegistrationRequest{r, r.ControlSHA, r.KitSHA}
	if _, err := RegistrationTuple(context.Background(), request); err != nil {
		t.Fatal("current ordinary registration refused")
	}
	for _, mutate := range []func(*RegistrationRequest){
		func(value *RegistrationRequest) { value.ControlSHA = strings.Repeat("e", 40) },
		func(value *RegistrationRequest) { value.KitSHA = strings.Repeat("e", 40) },
		func(value *RegistrationRequest) { value.Registration.Caller.WorkflowPath = "other.yml" },
		func(value *RegistrationRequest) { value.Registration.Source.ID = 0 },
	} {
		bad := request
		mutate(&bad)
		if _, err := RegistrationTuple(context.Background(), bad); err == nil {
			t.Fatal("stale tuple or invalid ordinary registration accepted")
		}
	}
}
