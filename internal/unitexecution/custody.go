package unitexecution

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/keeldock-platform/ci-kit/internal/process"
)

type DirectoryRequest struct {
	Path string `json:"path"`
}

// PrivateDirectory reuses the existing native owner, including its Windows protected DACL.
func PrivateDirectory(_ context.Context, request DirectoryRequest) (map[string]string, error) {
	if !filepath.IsAbs(request.Path) || filepath.Clean(request.Path) != request.Path {
		return nil, ErrBinding
	}
	parent := filepath.Dir(request.Path)
	physical, err := filepath.EvalSymlinks(parent)
	if err != nil || physical != parent || process.MakePrivateDir(request.Path) != nil {
		return nil, ErrBinding
	}
	if !process.UserOnly(request.Path, true) {
		_ = os.Remove(request.Path)
		return nil, ErrBinding
	}
	return map[string]string{"path": request.Path}, nil
}

// PrivateTree observes the maintained owner's actual permission checks on every member.
func PrivateTree(ctx context.Context, request DirectoryRequest) (map[string]string, error) {
	if !filepath.IsAbs(request.Path) || !process.UserOnly(request.Path, true) {
		return nil, ErrBinding
	}
	count := 0
	err := filepath.WalkDir(request.Path, func(path string, entry fs.DirEntry, err error) error {
		count++
		if ctx.Err() != nil || err != nil || count > 20050 ||
			entry.Type()&os.ModeSymlink != 0 || !process.UserOnly(path, entry.IsDir()) {
			return ErrBinding
		}
		return nil
	})
	if err != nil {
		return nil, ErrBinding
	}
	return map[string]string{"path": request.Path}, nil
}
