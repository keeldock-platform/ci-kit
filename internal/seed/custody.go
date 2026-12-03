package seed

import (
	"io"
	"os"

	"github.com/keeldock-platform/ci-kit/internal/process"
)

func privateRoot(root *os.Root) error {
	if root == nil {
		return ErrSecurity
	}
	directory, err := root.Open(".")
	if err != nil {
		return ErrSecurity
	}
	private := process.PrivateHandle(directory, true)
	closeError := directory.Close()
	if !private || closeError != nil {
		return ErrSecurity
	}
	return nil
}

func freshFile(file *os.File) error {
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() != 0 {
		return ErrSecurity
	}
	position, err := file.Seek(0, io.SeekCurrent)
	if err != nil || position != 0 || process.ProtectHandle(file, false) != nil {
		return ErrSecurity
	}
	return nil
}
