package unitexecution

import (
	"context"

	provider "github.com/keeldock-platform/ci-kit/internal/github"
)

type ToolRequest struct {
	Root string `json:"root"`
}

// Tools exposes the existing provider's OS-installed tool policy without duplicating it.
func Tools(_ context.Context, request ToolRequest) (map[string]string, error) {
	git, err := provider.TrustedExecutable("git", request.Root)
	if err != nil {
		return nil, ErrBinding
	}
	return map[string]string{"git": git}, nil
}
