package unitexecution

import (
	"context"

	provider "github.com/keeldock-platform/ci-kit/internal/github"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
)

type RegistrationRequest struct {
	Registration provider.Registration `json:"registration"`
	ControlSHA   string                `json:"control_sha"`
	KitSHA       string                `json:"kit_sha"`
}

// RegistrationTuple checks the ordinary maintained registration, without granting admission.
func RegistrationTuple(_ context.Context, request RegistrationRequest) (map[string]string, error) {
	r := request.Registration
	if r.Validate() != nil || !protocol.SHA(request.ControlSHA) || !protocol.SHA(request.KitSHA) ||
		r.ControlSHA != request.ControlSHA || r.KitSHA != request.KitSHA {
		return nil, ErrBinding
	}
	return map[string]string{"control_sha": r.ControlSHA, "kit_sha": r.KitSHA}, nil
}
