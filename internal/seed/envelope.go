package seed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"reflect"
	"regexp"
	"strconv"

	"github.com/keeldock-platform/ci-kit/internal/config"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
)

// Envelope is public-safe metadata. The current copy must come from live admitted control.
type Envelope struct {
	Schema             string `json:"schema"`
	Epoch              int64  `json:"epoch"`
	Generation         int64  `json:"generation"`
	IssuedAt           int64  `json:"issued_at"`
	ExpiresAt          int64  `json:"expires_at"`
	OpaqueKey          string `json:"opaque_key"`
	IdentityCommitment string `json:"identity_commitment"`
	CiphertextSHA256   string `json:"ciphertext_sha256"`
	CiphertextBytes    int64  `json:"ciphertext_bytes"`
	ProducerRepo       string `json:"producer_repo"`
	ProducerWorkflow   string `json:"producer_workflow"`
	ProducerControlSHA string `json:"producer_control_sha"`
	ProducerRef        string `json:"producer_ref"`
	ProducerEvent      string `json:"producer_event"`
	ProducerRunID      string `json:"producer_run_id"`
	ProducerAttempt    int    `json:"producer_attempt"`
	TrustClass         string `json:"trust_class"`
	Venue              string `json:"venue"`
	SignatureKeyID     string `json:"signature_key_id"`
	Signature          string `json:"signature"`
}

func (e Envelope) validate(now int64) error {
	key := fmt.Sprintf("kdseed-v1-%d-%d-%s", e.Epoch, e.Generation, e.IdentityCommitment)
	if e.Schema != "seed-v1" || e.Epoch < 1 || e.Generation < 1 || e.Generation > 9007199254740991 ||
		e.IssuedAt < e.Epoch || e.IssuedAt > now || e.ExpiresAt <= now ||
		e.ExpiresAt <= e.IssuedAt || e.ExpiresAt-e.IssuedAt > 604800 ||
		e.ExpiresAt-e.Epoch > 2592000 || !hmac.Equal([]byte(e.OpaqueKey), []byte(key)) ||
		!protocol.Digest(e.IdentityCommitment) || !protocol.Digest(e.CiphertextSHA256) ||
		!protocol.Digest(e.SignatureKeyID) || !protocol.SHA(e.ProducerControlSHA) ||
		e.ProducerRepo != "keeldock-platform/platform-ci" ||
		e.ProducerWorkflow != ".github/workflows/core-seed-cache.yml" ||
		e.ProducerRef != "refs/heads/main" || e.ProducerEvent != "workflow_dispatch" ||
		e.ProducerAttempt != 1 || !protocol.Numeric(e.ProducerRunID) || e.TrustClass != "primary" ||
		!regexp.MustCompile(`^(windows-x64|macos-x64)$`).MatchString(e.Venue) {
		return ErrSecurity
	}
	if e.CiphertextBytes != 250000000 && e.CiphertextBytes != 500000000 &&
		e.CiphertextBytes != 750000000 && e.CiphertextBytes != 1000000000 {
		return ErrSecurity
	}
	return nil
}

func signingBytes(envelope Envelope) ([]byte, error) {
	raw, err := encode(envelope, MaxEnvelope)
	if err != nil {
		return nil, err
	}
	var fields map[string]any
	if config.Decode(raw, &fields, MaxEnvelope) != nil {
		return nil, ErrSecurity
	}
	delete(fields, "signature")
	raw, err = encode(fields, MaxEnvelope)
	return append([]byte("keeldock/seed/envelope/v1\x00"), raw...), err
}

// Sign is producer-only. Signature material must never be given to restore or project children.
func Sign(envelope Envelope, key ed25519.PrivateKey, now int64) (Envelope, error) {
	if len(key) != ed25519.PrivateKeySize || envelope.validate(now) != nil {
		return Envelope{}, ErrSecurity
	}
	public := key.Public().(ed25519.PublicKey)
	digest := sha256.Sum256(public)
	if envelope.SignatureKeyID != hex.EncodeToString(digest[:]) {
		return Envelope{}, ErrSecurity
	}
	raw, err := signingBytes(envelope)
	if err != nil {
		return Envelope{}, err
	}
	envelope.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, raw))
	return envelope, nil
}

// Verify requires exact current bytes AND producer authentication before any age decryption.
func Verify(raw []byte, current Envelope, key ed25519.PublicKey, now int64) (Envelope, error) {
	var envelope Envelope
	if config.Decode(raw, &envelope, MaxEnvelope) != nil || envelope.validate(now) != nil ||
		len(key) != ed25519.PublicKeySize || len(envelope.Signature) != 88 ||
		!EqualCommitment(current.IdentityCommitment, envelope.IdentityCommitment) ||
		!hmac.Equal([]byte(current.OpaqueKey), []byte(envelope.OpaqueKey)) {
		return Envelope{}, ErrSecurity
	}
	compare := envelope
	compare.IdentityCommitment, current.IdentityCommitment = "", ""
	compare.OpaqueKey, current.OpaqueKey = "", ""
	if !reflect.DeepEqual(current, compare) {
		return Envelope{}, ErrSecurity
	}
	encoded, err := encode(envelope, MaxEnvelope)
	if err != nil || !bytes.Equal(encoded, raw) {
		return Envelope{}, ErrSecurity
	}
	digest := sha256.Sum256(key)
	signature, err := base64.StdEncoding.DecodeString(envelope.Signature)
	message, messageError := signingBytes(envelope)
	if err != nil || messageError != nil || envelope.SignatureKeyID != hex.EncodeToString(digest[:]) ||
		!ed25519.Verify(key, message, signature) {
		return Envelope{}, ErrSecurity
	}
	return envelope, nil
}

// Commitment uses separate name and recipe domains; a name HMAC grants no authentication.
func Commitment(identity []byte, key []byte, generation int64) (string, error) {
	if len(key) != 32 || generation < 0 {
		return "", ErrSecurity
	}
	raw, err := Canonical(identity, MaxManifest)
	if err != nil || !bytes.Equal(raw, identity) {
		return "", ErrSecurity
	}
	domain := "keeldock/seed/key/v1\x00"
	if generation == 0 {
		domain = "keeldock/seed/recipe/v1\x00"
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(domain))
	mac.Write(raw)
	if generation > 0 {
		mac.Write([]byte(strconv.FormatInt(generation, 10)))
	}
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// EqualCommitment compares decoded HMAC bytes in constant time.
func EqualCommitment(left, right string) bool {
	a, errA := hex.DecodeString(left)
	b, errB := hex.DecodeString(right)
	return errA == nil && errB == nil && len(a) == 32 && len(b) == 32 && hmac.Equal(a, b)
}
