package seed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keeldock-platform/ci-kit/internal/process"
)

func quarantineFixture(t *testing.T) (*os.Root, error) {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "quarantine")
	if process.MakePrivateDir(directory) != nil {
		return nil, ErrSecurity
	}
	return os.OpenRoot(directory)
}

type zeroReader struct{}

func (zeroReader) Read(target []byte) (int, error) {
	clear(target)
	return len(target), nil
}

func outerStream(t *testing.T, raw []byte, size int64) io.Reader {
	t.Helper()
	first, err := fixedHeader("envelope.json", int64(len(raw)))
	if err != nil {
		t.Fatal("fixture header")
	}
	second, err := fixedHeader("seed.age", size)
	if err != nil {
		t.Fatal("fixture header")
	}
	return io.MultiReader(bytes.NewReader(first), bytes.NewReader(raw),
		bytes.NewReader(make([]byte, (512-int64(len(raw))%512)%512)), bytes.NewReader(second),
		io.LimitReader(zeroReader{}, size), bytes.NewReader(make([]byte, (512-size%512)%512+1024)))
}

func TestBoundedOuterAuthenticatesCurrentBytesBeforeDecrypt(t *testing.T) {
	root, err := quarantineFixture(t)
	if err != nil {
		t.Fatal("fixture directory")
	}
	defer root.Close()
	envelope, key := fixture(t)
	hash := sha256.New()
	_, _ = io.CopyN(hash, zeroReader{}, envelope.CiphertextBytes)
	envelope.CiphertextSHA256 = hex.EncodeToString(hash.Sum(nil))
	envelope, err = Sign(envelope, key, 1200)
	if err != nil {
		t.Fatal("fixture signing")
	}
	raw, _ := encode(envelope, MaxEnvelope)
	read, ciphertext, err := ReadOuter(outerStream(t, raw, envelope.CiphertextBytes), root)
	if err != nil {
		t.Fatal("bounded fixed outer refused")
	}
	defer ciphertext.Close()
	if err = Authenticate(read, ciphertext, envelope, key.Public().(ed25519.PublicKey), 1200); err != nil {
		t.Fatal("current authenticated ciphertext refused")
	}
	if _, err = ciphertext.WriteAt([]byte{1}, 0); err != nil {
		t.Fatal("fixture mutation")
	}
	if Authenticate(read, ciphertext, envelope, key.Public().(ed25519.PublicKey), 1200) == nil {
		t.Fatal("substituted ciphertext accepted")
	}
}

func TestPreauthenticationHeadersRefuseWithoutAnyPromotion(t *testing.T) {
	base, _ := fixedHeader("envelope.json", 2)
	for _, offset := range []int{0, 100, 108, 116, 136, 148, 156, 157, 257, 263, 265, 345, 500} {
		root, err := quarantineFixture(t)
		if err != nil {
			t.Fatal("fixture directory")
		}
		changed := bytes.Clone(base)
		changed[offset] ^= 1
		if _, _, err = ReadOuter(bytes.NewReader(changed), root); err == nil {
			t.Fatal("noncanonical outer metadata accepted")
		}
		entries, _ := root.FS().Open(".")
		entries.Close()
		if _, err = root.Stat("seed.age"); !os.IsNotExist(err) {
			t.Fatal("partial preauthentication file remained")
		}
		root.Close()
	}
}

func TestTruncatedAndWrongBucketCiphertextLeavesNoUsableFile(t *testing.T) {
	for _, size := range []int64{1, 250000001, MaxCiphertext + 1, 250000000} {
		root, err := quarantineFixture(t)
		if err != nil {
			t.Fatal("fixture directory")
		}
		first, _ := fixedHeader("envelope.json", 2)
		second, _ := fixedHeader("seed.age", size)
		stream := io.MultiReader(bytes.NewReader(first), strings.NewReader("{}"),
			bytes.NewReader(make([]byte, 510)), bytes.NewReader(second), strings.NewReader("x"))
		if _, _, err = ReadOuter(stream, root); err == nil {
			t.Fatal("bad bucket or truncated bytes accepted")
		}
		if _, err = root.Stat("seed.age"); !os.IsNotExist(err) {
			t.Fatal("failed outer left partial ciphertext")
		}
		root.Close()
	}
}
