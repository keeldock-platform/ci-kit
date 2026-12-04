package main

import (
	"context"
	"errors"

	"github.com/keeldock-platform/ci-kit/internal/config"
	"github.com/keeldock-platform/ci-kit/internal/protocol"
	"github.com/keeldock-platform/ci-kit/internal/unitexecution"
)

func decoded[T, R any](ctx context.Context, path string, limit int,
	owner func(context.Context, T) (R, error)) (any, error) {
	var input T
	if config.Read(path, &input, limit) != nil {
		return nil, errors.New("unit-control-refused")
	}
	return owner(ctx, input)
}

func operation(ctx context.Context, name, path string) (any, error) {
	switch name {
	case "private-dir":
		return decoded(ctx, path, 8192, unitexecution.PrivateDirectory)
	case "private-tree":
		return decoded(ctx, path, 8192, unitexecution.PrivateTree)
	case "registration":
		return decoded(ctx, path, 32768, unitexecution.RegistrationTuple)
	case "tools":
		return decoded(ctx, path, 8192, unitexecution.Tools)
	case "plan":
		return decoded(ctx, path, 1<<20, unitexecution.FullSnapshot)
	case "census":
		return decoded(ctx, path, 1<<20, unitexecution.Census)
	case "reports":
		return decoded(ctx, path, 8<<20, unitexecution.ObserveReports)
	case "result":
		return decoded(ctx, path, 8<<20,
			func(_ context.Context, observed protocol.ObservedWork) (protocol.Result, error) {
				return protocol.EmitWork(observed, "unit-job-v1")
			})
	case "request":
		return decoded(ctx, path, 8192,
			func(_ context.Context, request protocol.Dispatch) (map[string]string, error) {
				if err := protocol.ValidateUnitDispatch(request); err != nil {
					return nil, err
				}
				return map[string]string{"request_digest": request.Inputs["request_digest"]}, nil
			})
	default:
		return nil, errors.New("unit-control-refused")
	}
}
