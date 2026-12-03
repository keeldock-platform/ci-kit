package seed

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"io"
	"os"

	"filippo.io/age"
)

var containerMagic = []byte("KDSEED1\n")

type countedHash struct {
	target io.Writer
	hash   hash.Hash
	count  int64
}

func (writer *countedHash) Write(value []byte) (int, error) {
	count, err := writer.target.Write(value)
	writer.hash.Write(value[:count])
	writer.count += int64(count)
	return count, err
}

type zeroes struct{}

func (zeroes) Read(value []byte) (int, error) {
	clear(value)
	return len(value), nil
}

func paddedSize(prefix, payload int64) (int64, int64, error) {
	for _, bucket := range []int64{250000000, 500000000, 750000000, 1000000000} {
		body := bucket - prefix
		chunks := (body + 65551) / 65552
		plain := body - 16*chunks
		if plain >= payload+16 && (plain+65535)/65536 == chunks {
			return bucket, plain, nil
		}
	}
	return 0, 0, ErrSecurity
}

// Encrypt pads inside the authenticated age stream to the smallest exact ciphertext bucket.
// The input is one bounded zstd frame, not a Cargo home or a source directory.
func Encrypt(payload *os.File, recipient *age.X25519Recipient, target *os.File) (int64, string, error) {
	if recipient == nil || freshFile(target) != nil {
		return 0, "", ErrSecurity
	}
	info, err := payload.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > MaxCiphertext {
		return 0, "", ErrSecurity
	}
	if _, err = payload.Seek(0, io.SeekStart); err != nil {
		return 0, "", ErrSecurity
	}
	counted := &countedHash{target: target, hash: sha256.New()}
	writer, err := age.Encrypt(counted, recipient)
	if err != nil {
		return 0, "", ErrSecurity
	}
	bucket, plaintext, err := paddedSize(counted.count, info.Size())
	if err != nil {
		return 0, "", err
	}
	header := append(bytes.Clone(containerMagic), make([]byte, 8)...)
	binary.BigEndian.PutUint64(header[8:], uint64(info.Size()))
	if writeBytes(writer, header) != nil {
		return 0, "", ErrSecurity
	}
	if _, err = io.CopyN(writer, payload, info.Size()); err != nil {
		return 0, "", ErrSecurity
	}
	if _, err = io.CopyN(writer, zeroes{}, plaintext-info.Size()-16); err != nil ||
		writer.Close() != nil || counted.count != bucket || target.Sync() != nil {
		return 0, "", ErrSecurity
	}
	return bucket, hex.EncodeToString(counted.hash.Sum(nil)), nil
}

// CryptoAuthority is supplied by live admitted policy and the restore-only identity.
type CryptoAuthority struct {
	Current  Envelope
	Public   ed25519.PublicKey
	Identity *age.X25519Identity
	Now      int64
}

// Decrypt returns no payload until producer authentication and complete age EOF integrity pass.
// target must be a fresh private quarantine file, never a usable cache/configuration directory.
func Decrypt(raw []byte, ciphertext, target *os.File, authority CryptoAuthority) (*io.SectionReader, error) {
	if authority.Identity == nil || freshFile(target) != nil || Authenticate(raw, ciphertext, authority.Current,
		authority.Public, authority.Now) != nil {
		return nil, ErrSecurity
	}
	reader, err := age.Decrypt(ciphertext, authority.Identity)
	if err != nil {
		return nil, ErrSecurity
	}
	count, err := io.Copy(target, io.LimitReader(reader, MaxCiphertext+1))
	if err != nil || count > MaxCiphertext || count < 16 || target.Sync() != nil {
		return nil, ErrSecurity
	}
	header := make([]byte, 16)
	if _, err = target.ReadAt(header, 0); err != nil || !bytes.Equal(header[:8], containerMagic) {
		return nil, ErrSecurity
	}
	length := binary.BigEndian.Uint64(header[8:])
	if length < 1 || length > uint64(count-16) {
		return nil, ErrSecurity
	}
	padding := io.NewSectionReader(target, 16+int64(length), count-16-int64(length))
	buffer := make([]byte, 65536)
	for {
		n, readError := padding.Read(buffer)
		if !bytes.Equal(buffer[:n], make([]byte, n)) {
			return nil, ErrSecurity
		}
		if readError == io.EOF {
			break
		}
		if readError != nil {
			return nil, ErrSecurity
		}
	}
	return io.NewSectionReader(target, 16, int64(length)), nil
}
