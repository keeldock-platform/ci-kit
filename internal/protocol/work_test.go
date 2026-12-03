package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/keeldock-platform/ci-kit/schemas"
)

func TestWorkBindingOptionalAndOpaque(t *testing.T) {
	r := New("run", "synthetic", true)
	before, _ := r.Bytes()
	if strings.Contains(string(before), `"work"`) || r.ValidateSemantics() != nil {
		t.Fatal("legacy result changed")
	}
	r.Work = &WorkBinding{strings.Repeat("a", 64), "s00000"}
	data, _ := r.Bytes()
	var value any
	if json.Unmarshal(data, &value) != nil || r.ValidateSemantics() != nil {
		t.Fatal("opaque work binding refused")
	}
	if schemas.Validate("urn:keeldock:kd-ci:result:1", value) != nil {
		t.Fatal("work schema refused")
	}
}

func TestWorkBindingRefusesMalformedOrLocalEvidence(t *testing.T) {
	for _, work := range []WorkBinding{
		{"", "s00000"}, {strings.Repeat("a", 64), "private-name"},
		{strings.Repeat("a", 64), "s0"}, {strings.Repeat("a", 64), "s00000\n"},
	} {
		r := New("run", "synthetic", true)
		r.Work = &work
		if r.ValidateSemantics() == nil {
			t.Fatal("invalid work binding accepted")
		}
	}
	r := New("run", "synthetic", false)
	r.Work = &WorkBinding{strings.Repeat("a", 64), "s00000"}
	if r.ValidateSemantics() == nil {
		t.Fatal("local work evidence accepted")
	}
}

func TestWorkSchemaIsClosed(t *testing.T) {
	r := New("run", "synthetic", true)
	r.Work = &WorkBinding{strings.Repeat("a", 64), "s00000"}
	data, _ := r.Bytes()
	var value map[string]any
	if json.Unmarshal(data, &value) != nil {
		t.Fatal("fixture invalid")
	}
	work := value["work"].(map[string]any)
	work["unit"] = "private-name"
	if schemas.Validate("urn:keeldock:kd-ci:result:1", value) == nil {
		t.Fatal("private work fields accepted")
	}
	delete(work, "unit")
	delete(work, "slot")
	if schemas.Validate("urn:keeldock:kd-ci:result:1", value) == nil {
		t.Fatal("missing slot accepted")
	}
}
