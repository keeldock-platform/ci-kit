package seed

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
)

func inventoryFixture() (Manifest, InventoryExpectation, []byte) {
	data := []byte("synthetic registry archive")
	digest := sha256.Sum256(data)
	checksum := hex.EncodeToString(digest[:])
	identity := json.RawMessage(`{"schema":"seed-v1","target":"synthetic"}`)
	pkg := Package{"crates.io", "sample", "1.0.0", checksum, []string{}}
	manifest := Manifest{Schema: "seed-v1", Identity: identity,
		RecipeCommitment: strings.Repeat("a", 64), Files: []File{{
			Path: "registry/" + checksum + ".crate", Bytes: int64(len(data)), SHA256: checksum,
			Registry: pkg.Registry, Package: pkg.Package, Version: pkg.Version,
			Checksum: checksum, Features: []string{}}}}
	return manifest, InventoryExpectation{identity, manifest.RecipeCommitment, []Package{pkg}}, data
}

func innerFixture(t *testing.T, manifest Manifest, data []byte) []byte {
	t.Helper()
	raw, err := encode(manifest, MaxManifest)
	if err != nil {
		t.Fatal("fixture inventory")
	}
	first, _ := fixedHeader("manifest.json", int64(len(raw)))
	second, _ := fixedHeader(manifest.Files[0].Path, int64(len(data)))
	var buffer bytes.Buffer
	buffer.Write(first)
	buffer.Write(raw)
	buffer.Write(make([]byte, (512-len(raw)%512)%512))
	buffer.Write(second)
	buffer.Write(data)
	buffer.Write(make([]byte, (512-len(data)%512)%512+1024))
	return buffer.Bytes()
}

func TestExactInventoryAndChecksumArchivesOnly(t *testing.T) {
	manifest, expected, data := inventoryFixture()
	root, err := quarantineFixture(t)
	if err != nil {
		t.Fatal("fixture quarantine")
	}
	defer root.Close()
	actual, err := ExtractInner(bytes.NewReader(innerFixture(t, manifest, data)), root, expected)
	if err != nil || len(actual.Files) != 1 {
		t.Fatal("valid registry inventory refused")
	}
	file, err := root.Open(manifest.Files[0].Path)
	if err != nil {
		t.Fatal("verified file missing")
	}
	defer file.Close()
	read, _ := io.ReadAll(file)
	if !bytes.Equal(read, data) {
		t.Fatal("archive bytes changed")
	}
}

func TestUnlistedTupleIdentityPathFeatureAndLengthRefuseBeforeWrite(t *testing.T) {
	for _, mutate := range []func(*Manifest){
		func(m *Manifest) { m.Identity = json.RawMessage(`{"target":"wrong"}`) },
		func(m *Manifest) { m.RecipeCommitment = strings.Repeat("b", 64) },
		func(m *Manifest) { m.Files[0].Path = "../outside" },
		func(m *Manifest) { m.Files[0].Path = "C:alias" },
		func(m *Manifest) { m.Files[0].Path = "registry/CON.crate" },
		func(m *Manifest) { m.Files[0].Registry = "private.invalid" },
		func(m *Manifest) { m.Files[0].Features = []string{"b", "a"} },
		func(m *Manifest) { m.Files[0].Features = nil },
		func(m *Manifest) { m.Files[0].Bytes = MaxCrate + 1 },
		func(m *Manifest) { m.Files[0].SHA256 = strings.Repeat("b", 64) },
	} {
		manifest, expected, _ := inventoryFixture()
		mutate(&manifest)
		raw, _ := encode(manifest, MaxManifest)
		if _, err := ValidateInventory(raw, expected); err == nil {
			t.Fatal("unreviewed inventory accepted")
		}
	}
}

func TestTruncationTamperExtraMemberAndDuplicateManifestNeverPromote(t *testing.T) {
	manifest, expected, data := inventoryFixture()
	valid := innerFixture(t, manifest, data)
	changed := bytes.Clone(valid)
	// Mutate the archive payload, keeping the signed inventory/checksum expectation unchanged.
	offset := bytes.Index(changed, data)
	changed[offset] ^= 1
	for _, stream := range [][]byte{valid[:len(valid)-1], append(bytes.Clone(valid), 1),
		changed, append(bytes.Clone(valid[:len(valid)-1024]), valid...)} {
		root, err := quarantineFixture(t)
		if err != nil {
			t.Fatal("fixture quarantine")
		}
		if _, err = ExtractInner(bytes.NewReader(stream), root, expected); err == nil {
			t.Fatal("invalid stream accepted")
		}
		if _, err = root.Stat("promoted"); !os.IsNotExist(err) {
			t.Fatal("invalid stream created usable promotion")
		}
		root.Close()
	}
}
