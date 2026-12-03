package seed

import (
	"archive/tar"
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

func fixedHeader(name string, size int64) ([]byte, error) {
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	header := &tar.Header{Name: name, Size: size, Mode: 0o600, ModTime: time.Unix(0, 0),
		Typeflag: tar.TypeReg, Format: tar.FormatUSTAR}
	if writer.WriteHeader(header) != nil || buffer.Len() != 512 {
		return nil, ErrSecurity
	}
	return buffer.Bytes(), nil
}

func readHeader(source io.Reader, name string, limit int64) (int64, error) {
	raw := make([]byte, 512)
	if _, err := io.ReadFull(source, raw); err != nil {
		return 0, ErrSecurity
	}
	number := strings.Trim(string(raw[124:136]), "\x00 ")
	size, err := strconv.ParseInt(number, 8, 64)
	if err != nil || size < 1 || size > limit {
		return 0, ErrSecurity
	}
	expected, err := fixedHeader(name, size)
	if err != nil || !bytes.Equal(raw, expected) {
		return 0, ErrSecurity
	}
	return size, nil
}

func padding(source io.Reader, length int64) error {
	buffer := make([]byte, length)
	if _, err := io.ReadFull(source, buffer); err != nil || !bytes.Equal(buffer, make([]byte, length)) {
		return ErrSecurity
	}
	return nil
}

// ReadOuter accepts only fixed ustar metadata into an already-private, pinned directory handle.
// It never follows archive paths, invokes extraction, or opens plaintext before authentication.
func ReadOuter(source io.Reader, root *os.Root) ([]byte, *os.File, error) {
	if privateRoot(root) != nil {
		return nil, nil, ErrSecurity
	}
	limited := &io.LimitedReader{R: source, N: MaxOuter + 1}
	size, err := readHeader(limited, "envelope.json", MaxEnvelope)
	if err != nil {
		return nil, nil, err
	}
	envelope := make([]byte, size)
	if _, err = io.ReadFull(limited, envelope); err != nil || padding(limited, (512-size%512)%512) != nil {
		return nil, nil, ErrSecurity
	}
	size, err = readHeader(limited, "seed.age", MaxCiphertext)
	if err != nil || size%250000000 != 0 {
		return nil, nil, ErrSecurity
	}
	file, err := root.OpenFile("seed.age", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return nil, nil, ErrSecurity
	}
	valid := false
	defer func() {
		if !valid {
			file.Close()
			root.Remove("seed.age")
		}
	}()
	if freshFile(file) != nil {
		return nil, nil, ErrSecurity
	}
	if _, err = io.CopyN(file, limited, size); err != nil || padding(limited, (512-size%512)%512) != nil ||
		padding(limited, 1024) != nil {
		return nil, nil, ErrSecurity
	}
	extra := make([]byte, 1)
	if count, err := limited.Read(extra); count != 0 || err != io.EOF || limited.N < 1 {
		return nil, nil, ErrSecurity
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return nil, nil, ErrSecurity
	}
	valid = true
	return envelope, file, nil
}

// Authenticate verifies the current signature and every ciphertext byte before age is invoked.
func Authenticate(raw []byte, ciphertext *os.File, current Envelope,
	public ed25519.PublicKey, now int64) error {
	if ciphertext == nil {
		return ErrSecurity
	}
	envelope, err := Verify(raw, current, public, now)
	if err != nil {
		return err
	}
	if _, err = ciphertext.Seek(0, io.SeekStart); err != nil {
		return ErrSecurity
	}
	hash := sha256.New()
	count, err := io.Copy(hash, io.LimitReader(ciphertext, MaxCiphertext+1))
	if err != nil || count != envelope.CiphertextBytes ||
		hex.EncodeToString(hash.Sum(nil)) != envelope.CiphertextSHA256 {
		return ErrSecurity
	}
	_, err = ciphertext.Seek(0, io.SeekStart)
	if err != nil {
		return ErrSecurity
	}
	return nil
}

// WriteOuter emits no identity-bearing headers and refuses truncated or trailing ciphertext.
func WriteOuter(target io.Writer, raw []byte, ciphertext io.Reader, size int64) error {
	if len(raw) < 1 || len(raw) > MaxEnvelope || size < 1 || size > MaxCiphertext || size%250000000 != 0 {
		return ErrSecurity
	}
	for _, member := range []struct {
		name string
		size int64
		data io.Reader
	}{{"envelope.json", int64(len(raw)), bytes.NewReader(raw)}, {"seed.age", size, ciphertext}} {
		header, err := fixedHeader(member.name, member.size)
		if err != nil {
			return err
		}
		if err = writeBytes(target, header); err != nil {
			return ErrSecurity
		}
		if _, err = io.CopyN(target, member.data, member.size); err != nil {
			return ErrSecurity
		}
		if err = writeBytes(target, make([]byte, (512-member.size%512)%512)); err != nil {
			return ErrSecurity
		}
	}
	if count, err := ciphertext.Read(make([]byte, 1)); count != 0 || err != io.EOF {
		return ErrSecurity
	}
	return writeBytes(target, make([]byte, 1024))
}

func writeBytes(target io.Writer, value []byte) error {
	count, err := target.Write(value)
	if err != nil || count != len(value) {
		return ErrSecurity
	}
	return nil
}
