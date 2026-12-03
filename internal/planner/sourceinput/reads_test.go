package sourceinput

import "testing"

func TestStaticIncludesAndDynamicInputsAreDistinct(t *testing.T) {
	source := `let a = include_str!("../fixtures/a.json");
let b = include_bytes!(concat!(env!("OUT_DIR"), "/generated.bin"));
let c = std::env::var("BUILD_MODE");`
	reads := Reads("alpha/src/lib.rs", source)
	if len(reads) != 4 || reads[0].Path != "alpha/fixtures/a.json" {
		t.Fatalf("lost explicit or unknown input: %+v", reads)
	}
}

func TestParentEscapeCannotBecomeDeclaredInput(t *testing.T) {
	reads := Reads("alpha/lib.rs", `include_str!("../../outside")`)
	if len(reads) != 1 || reads[0].Unknown == "" {
		t.Fatal(reads)
	}
}
