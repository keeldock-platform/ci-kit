package seed

import (
	"bytes"
	"crypto/ed25519"
	"io"
	"os"
	"path/filepath"
	"testing"

	"filippo.io/age"
)

func privateFile(t *testing.T, directory, name string) *os.File {
	t.Helper()
	file, err := os.OpenFile(filepath.Join(directory, name), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal("fixture file")
	}
	t.Cleanup(func() { file.Close() })
	return file
}

func TestExactAgeBucketAndCompleteIntegrityBeforePayload(t *testing.T) {
	directory := t.TempDir()
	identity, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal("fixture age identity")
	}
	payload := privateFile(t, directory, "payload")
	_, _ = payload.Write([]byte("synthetic compressed payload"))
	ciphertext := privateFile(t, directory, "ciphertext")
	size, digest, err := Encrypt(payload, identity.Recipient(), ciphertext)
	if err != nil || size != 250000000 {
		t.Fatal("smallest exact encrypted bucket")
	}
	envelope, key := fixture(t)
	envelope.CiphertextSHA256, envelope.CiphertextBytes = digest, size
	envelope, err = Sign(envelope, key, 1200)
	if err != nil {
		t.Fatal("fixture envelope")
	}
	raw, _ := encode(envelope, MaxEnvelope)
	authority := CryptoAuthority{envelope, key.Public().(ed25519.PublicKey), identity, 1200}
	plain := privateFile(t, directory, "plain")
	section, err := Decrypt(raw, ciphertext, plain, authority)
	if err != nil {
		t.Fatal("complete authenticated age stream")
	}
	read, _ := io.ReadAll(section)
	if !bytes.Equal(read, []byte("synthetic compressed payload")) {
		t.Fatal("payload or authenticated padding mismatch")
	}
	stale := authority
	stale.Current.Generation++
	untouched := privateFile(t, directory, "untouched")
	if _, err = Decrypt(raw, ciphertext, untouched, stale); err == nil {
		t.Fatal("stale generation reached decryption")
	}
	info, _ := untouched.Stat()
	if info.Size() != 0 {
		t.Fatal("plaintext written before authentication")
	}
	if ciphertext.Truncate(size-1) != nil {
		t.Fatal("fixture truncate")
	}
	if _, err = Decrypt(raw, ciphertext, untouched, authority); err == nil {
		t.Fatal("truncated ciphertext returned payload")
	}
}

func TestAuthenticatedPaddingBucketBoundaries(t *testing.T) {
	const prefix int64 = 200
	_, plain, err := paddedSize(prefix, 1)
	if err != nil {
		t.Fatal("fixture size")
	}
	for _, payload := range []int64{plain - 16, plain - 15} {
		bucket, _, err := paddedSize(prefix, payload)
		if err != nil || payload == plain-16 && bucket != 250000000 ||
			payload == plain-15 && bucket != 500000000 {
			t.Fatal("smallest-bucket boundary")
		}
	}
	if _, _, err := paddedSize(prefix, MaxCiphertext); err == nil {
		t.Fatal("padding overflow accepted")
	}
}
