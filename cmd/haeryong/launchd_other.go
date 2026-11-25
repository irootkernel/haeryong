//go:build !darwin

package main

import (
	"context"
	"errors"

	"haeryong.local/haeryong/internal/application/service"
)

func manageOSService(context.Context, string, options, string, func(any) error) error {
	return commandError{5, errors.New("OS service management is unavailable on this platform; use daemon run")}
}

func validateManagedDaemon(context.Context, options, service.Profile, string) error {
	return commandError{5, errors.New("launchd daemon startup is unavailable on this platform; use ordinary daemon run")}
}
