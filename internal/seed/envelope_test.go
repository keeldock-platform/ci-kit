package seed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func fixture(t *testing.T) (Envelope, ed25519.PrivateKey) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal("fixture key generation")
	}
	digest := sha256.Sum256(public)
	envelope := Envelope{Schema: "seed-v1", Epoch: 1000, Generation: 1, IssuedAt: 1100,
		ExpiresAt: 2000, IdentityCommitment: strings.Repeat("a", 64),
		CiphertextSHA256: strings.Repeat("b", 64), CiphertextBytes: 250000000,
		ProducerRepo:     "keeldock-platform/platform-ci",
		ProducerWorkflow: ".github/workflows/core-seed-cache.yml",
		ProducerRef:      "refs/heads/main", ProducerEvent: "workflow_dispatch",
		ProducerControlSHA: strings.Repeat("c", 40), ProducerRunID: "123", ProducerAttempt: 1,
		TrustClass: "primary", Venue: "windows-x64", SignatureKeyID: hex.EncodeToString(digest[:])}
	envelope.OpaqueKey = "kdseed-v1-1000-1-" + envelope.IdentityCommitment
	signed, err := Sign(envelope, private, 1200)
	if err != nil {
		t.Fatal("fixture signing")
	}
	return signed, private
}

func TestCanonicalClosedASCIISubset(t *testing.T) {
	canonical, err := Canonical([]byte(`{ "z": "<>&\n", "a": 1 }`), 128)
	if err != nil || string(canonical) != `{"a":1,"z":"<>&\n"}` {
		t.Fatal("ASCII JCS subset")
	}
	for _, raw := range []string{`{"a":1,"a":2}`, `{"a":1.0}`, `{"a":1e0}`,
		`{"a":-1}`, `{"a":9007199254740992}`, `{"a":"\ud800"}`, `{"a":"\u00e9"}`} {
		if _, err := Canonical([]byte(raw), 128); err == nil {
			t.Fatal("ambiguous or unsupported canonical input accepted")
		}
	}
}

func TestAuthenticatedCurrentEnvelopeAndExpiryBoundary(t *testing.T) {
	envelope, private := fixture(t)
	raw, _ := encode(envelope, MaxEnvelope)
	public := private.Public().(ed25519.PublicKey)
	for _, now := range []int64{1100, 1200, 1999} {
		if _, err := Verify(raw, envelope, public, now); err != nil {
			t.Fatal("exact current envelope refused")
		}
	}
	for _, now := range []int64{1099, 2000, 2001} {
		if _, err := Verify(raw, envelope, public, now); err == nil {
			t.Fatal("future or expired envelope accepted")
		}
	}
	_, outsider, _ := ed25519.GenerateKey(rand.Reader)
	if _, err := Verify(raw, envelope, outsider.Public().(ed25519.PublicKey), 1200); err == nil {
		t.Fatal("outsider signature authority accepted")
	}
}

func TestEveryPublicFieldAndOlderSignedGenerationRefuse(t *testing.T) {
	envelope, private := fixture(t)
	raw, _ := encode(envelope, MaxEnvelope)
	var fields map[string]any
	_ = json.Unmarshal(raw, &fields)
	for name, before := range fields {
		fields[name] = "substituted"
		changed, _ := encode(fields, MaxEnvelope)
		if _, err := Verify(changed, envelope, private.Public().(ed25519.PublicKey), 1200); err == nil {
			t.Fatal("substituted field accepted")
		}
		fields[name] = before
	}
	current := envelope
	current.Generation = 2
	if _, err := Verify(raw, current, private.Public().(ed25519.PublicKey), 1200); err == nil {
		t.Fatal("older valid signed generation replayed")
	}
	for _, change := range [][]byte{append([]byte(" "), raw...),
		bytes.Replace(raw, []byte(`"schema":"seed-v1"`),
			[]byte(`"schema":"seed-v1","private":"forbidden"`), 1),
		bytes.Replace(raw, []byte(`"schema":"seed-v1"`),
			[]byte(`"schema":"seed-v1","schema":"seed-v1"`), 1)} {
		if _, err := Verify(change, envelope, private.Public().(ed25519.PublicKey), 1200); err == nil {
			t.Fatal("noncanonical or open envelope accepted")
		}
	}
}

func TestSeparateHMACDomainsGenerationsAndNoRawIdentityDigest(t *testing.T) {
	identity := []byte(`{"identity":"synthetic"}`)
	key := bytes.Repeat([]byte{1}, 32)
	name, err := Commitment(identity, key, 1)
	if err != nil {
		t.Fatal("key HMAC")
	}
	recipe, _ := Commitment(identity, key, 0)
	next, _ := Commitment(identity, key, 2)
	plain := sha256.Sum256(identity)
	if name == recipe || name == next || name == hex.EncodeToString(plain[:]) ||
		!EqualCommitment(name, name) || EqualCommitment(name, recipe) || EqualCommitment("", "") {
		t.Fatal("HMAC separation or comparison")
	}
}
