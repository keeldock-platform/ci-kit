package process

import (
	"path/filepath"
	"strings"
)

// DescriptorCwd converts a slash-separated descriptor cwd into the host path
// form SafePath expects. Descriptor input must use "/" only: a backslash,
// drive colon, absolute path, empty string or ".." segment is refused so the
// two spellings can never both be valid.
func DescriptorCwd(cwd string) (string, error) {
	if cwd == "" || strings.ContainsAny(cwd, "\\:") || strings.HasPrefix(cwd, "/") {
		return "", ErrInvalid
	}
	for _, part := range strings.Split(cwd, "/") {
		if part == ".." {
			return "", ErrInvalid
		}
	}
	return filepath.FromSlash(cwd), nil
}
