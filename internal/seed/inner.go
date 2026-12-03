package seed

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"

	"github.com/keeldock-platform/ci-kit/internal/process"
)

// ExtractInner writes exclusively into private quarantine. The caller must remove quarantine on
// every failure, and atomically promote a new directory only after this function succeeds.
func ExtractInner(source io.Reader, root *os.Root, expected InventoryExpectation) (Manifest, error) {
	if privateRoot(root) != nil {
		return Manifest{}, ErrSecurity
	}
	limited := &io.LimitedReader{R: source, N: MaxExpanded + 1}
	size, err := readHeader(limited, "manifest.json", MaxManifest)
	if err != nil {
		return Manifest{}, ErrSecurity
	}
	raw := make([]byte, size)
	if _, err = io.ReadFull(limited, raw); err != nil || padding(limited, (512-size%512)%512) != nil {
		return Manifest{}, ErrSecurity
	}
	manifest, err := ValidateInventory(raw, expected)
	if err != nil || root.Mkdir("registry", 0o700) != nil {
		return Manifest{}, ErrSecurity
	}
	directory, err := root.Open("registry")
	if err != nil {
		return Manifest{}, ErrSecurity
	}
	protectError := process.ProtectHandle(directory, true)
	closeError := directory.Close()
	if protectError != nil || closeError != nil {
		return Manifest{}, ErrSecurity
	}
	for _, file := range manifest.Files {
		if err = extractCrate(limited, root, file); err != nil {
			return Manifest{}, err
		}
	}
	if padding(limited, 1024) != nil {
		return Manifest{}, ErrSecurity
	}
	if count, err := limited.Read(make([]byte, 1)); count != 0 || err != io.EOF || limited.N < 1 {
		return Manifest{}, ErrSecurity
	}
	return manifest, nil
}

func extractCrate(source io.Reader, root *os.Root, member File) error {
	size, err := readHeader(source, member.Path, MaxCrate)
	if err != nil || size != member.Bytes {
		return ErrSecurity
	}
	output, err := root.OpenFile(member.Path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return ErrSecurity
	}
	if freshFile(output) != nil {
		output.Close()
		return ErrSecurity
	}
	hash := sha256.New()
	count, copyError := io.CopyN(io.MultiWriter(output, hash), source, size)
	syncError := output.Sync()
	info, statError := output.Stat()
	private := process.PrivateHandle(output, false)
	closeError := output.Close()
	if copyError != nil || syncError != nil || statError != nil || closeError != nil || count != size ||
		!private || !info.Mode().IsRegular() || info.Size() != size ||
		hex.EncodeToString(hash.Sum(nil)) != member.Checksum || padding(source, (512-size%512)%512) != nil {
		return ErrSecurity
	}
	return nil
}
