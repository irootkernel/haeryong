package main

import (
	"context"
	"errors"
	"fmt"
	client "haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	"haeryong.local/haeryong/internal/application/service"
	"path/filepath"
)

// connectCommand authenticates a local CLI caller via the HMAC-protected
// loopback local-control owner-session issuer (POST /local/v1/owner-sessions)
// without any browser pairing protocol.
func connectCommand(ctx context.Context, opt options, emit func(any) error) error {
	if len(opt.command) > 3 || len(opt.command) == 3 && opt.command[2] != "new" {
		return invalid("use auth connect [new]")
	}
	root, e := clientDirectoryCtx(ctx, opt)
	if e != nil {
		return e
	}
	state, e := openCallerState(ctx, root, false)
	if e != nil {
		return e
	}
	path := opt.flags["credential"]
	if path == "" {
		path = filepath.Join(root, "credential.json")
	}
	requestedEndpoint := ""
	if opt.endpoint != "" {
		requestedEndpoint, e = client.Origin(opt.endpoint)
		if e != nil {
			return invalid(e.Error())
		}
	}
	if len(opt.command) != 3 {
		if saved, e := loadCredentialCtx(ctx, path); e == nil {
			checkEndpoint := requestedEndpoint
			if checkEndpoint == "" {
				checkEndpoint = saved.Endpoint
			}
			checkEndpoint, e = client.Origin(checkEndpoint)
			if e != nil {
				return invalid(e.Error())
			}
			api, e := newClientCtx(ctx, checkEndpoint, opt.selection.Profile, saved)
			if e != nil {
				return commandError{3, e}
			}
			identity, e := api.Identity(ctx)
			if e == nil {
				return emit(map[string]any{"connected": true, "library_id": identity.LibraryID, "principal_id": identity.PrincipalID, "endpoint": checkEndpoint})
			}
			var failure *client.Error
			if !errors.As(e, &failure) || failure.Status != 401 {
				return productError(e)
			}
		}
	} else {
		_ = state.ClearPairing()
	}

	profile, e := loadProfileCtx(ctx, opt.selection)
	if e != nil {
		return e
	}
	discovery, e := readDiscoveryCtx(ctx, profile)
	if e != nil {
		return e
	}
	identity, e := verifyLocalCtx(ctx, profile, discovery)
	if e != nil {
		return e
	}
	endpoint, e := client.Origin(identity.Endpoint)
	if e != nil {
		return invalid(e.Error())
	}
	if requestedEndpoint != "" && requestedEndpoint != endpoint {
		return commandError{3, errors.New("requested endpoint does not match verified local loopback daemon")}
	}
	opID, e := service.NewID()
	if e != nil {
		return e
	}
	issued, e := issueOwnerSessionCtx(ctx, profile, identity, opID, "Haeryong CLI ("+opt.selection.Profile+")")
	if e != nil {
		var failure *localcontrol.BootstrapError
		if errors.As(e, &failure) {
			if failure.Status == 400 {
				return commandError{2, e}
			}
			if failure.Status == 403 {
				return commandError{3, e}
			}
			if failure.Status == 409 || failure.Status == 412 || failure.Status == 428 {
				return commandError{4, e}
			}
		}
		return e
	}
	if issued.Token == "" || issued.Session.ID == "" {
		return commandError{6, errors.New("owner session issuance outcome missing; retry auth connect")}
	}
	credential := client.Credential{
		Endpoint:  endpoint,
		Profile:   opt.selection.Profile,
		LibraryID: issued.Session.LibraryID,
		Token:     issued.Token,
	}
	if e = saveCredentialCtx(ctx, path, credential); e != nil {
		return commandError{6, fmt.Errorf("credential could not be durably remembered; retry auth connect: %w", e)}
	}
	_ = state.ClearPairing()
	return emit(map[string]any{
		"connected":    true,
		"library_id":   credential.LibraryID,
		"principal_id": issued.Session.PrincipalID,
		"session_id":   issued.Session.ID,
		"endpoint":     endpoint,
	})
}
