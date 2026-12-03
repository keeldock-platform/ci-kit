package sourceinput

import "testing"

func TestStaticIncludesAndDynamicInputsAreDistinct(t *testing.T) {
	reads := Reads("alpha/src/lib.rs", `include_str!("../fixtures/a.json")`)
	reads = append(reads, Reads("alpha/src/lib.rs",
		`include_bytes!(concat!(env!("OUT_DIR"), "/generated.bin"))`)...)
	reads = append(reads, Reads("alpha/src/lib.rs", `std::env::var("BUILD_MODE")`)...)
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
