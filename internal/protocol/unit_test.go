package protocol

import (
	"strings"
	"testing"
)

func TestUnitSyntheticRefCannotRelaxOrdinaryDispatch(t *testing.T) {
	request, err := NewDispatch("canary", strings.Repeat("a", 40), strings.Repeat("b", 40),
		"full", "admission", "all", "all", "11111111-1111-4111-8111-111111111111")
	if err != nil {
		t.Fatal("canonical request fixture")
	}
	request.Ref = UnitCanaryRef
	if ValidateUnitDispatch(request) != nil || request.Validate() == nil {
		t.Fatal("test-only ref weakened canonical production dispatch")
	}
	for _, reference := range []string{"main", "experiment/ci-other", "refs/tags/example"} {
		bad := request
		bad.Ref = reference
		if ValidateUnitDispatch(bad) == nil {
			t.Fatal("wrong synthetic control ref accepted")
		}
	}
	core, _ := NewDispatch("core", strings.Repeat("a", 40), strings.Repeat("b", 40),
		"full", "admission", "all", "all", "11111111-1111-4111-8111-111111111111")
	if ValidateUnitDispatch(core) != nil || core.Validate() != nil {
		t.Fatal("main production route changed")
	}
	core.Ref = UnitCanaryRef
	if ValidateUnitDispatch(core) == nil {
		t.Fatal("production concern on experimental ref accepted")
	}
}
