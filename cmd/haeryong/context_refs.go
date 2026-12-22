package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
)

const contextWarning = "Some Aquarium context refs were ignored."

type contextRefOptionsKey struct{}
type contextRefWarningKey struct{}

func explicitContextRefs(ctx context.Context) contextrefs.Refs {
	refs, _ := ctx.Value(contextRefOptionsKey{}).(contextrefs.Refs)
	return refs
}

func warnContextRefs(ctx context.Context) {
	if warn, _ := ctx.Value(contextRefWarningKey{}).(func()); warn != nil {
		warn()
	}
}

func cliContextRefs(ctx context.Context, file contextrefs.Refs) (contextrefs.Refs, bool, error) {
	explicit, err := requestFileRefs(ctx, file)
	if err != nil {
		return nil, false, err
	}
	ambient, exists := os.LookupEnv(contextrefs.Env)
	refs, ignored := contextrefs.Ambient(explicit, ambient, exists)
	if ignored {
		warnContextRefs(ctx)
	}
	return refs, len(explicit) == 0, nil
}

func requestFileRefs(ctx context.Context, file contextrefs.Refs) (contextrefs.Refs, error) {
	explicit := append(append(contextrefs.Refs(nil), explicitContextRefs(ctx)...), file...)
	if explicit.Validate() != nil {
		return nil, invalid("invalid --context-ref or request context_refs")
	}
	return explicit, nil
}

type requestFileLaunch struct {
	api      *client.Client
	state    callerState
	identity transfer.Identity
	key      string
}

func prepareRequestFileLaunch(ctx context.Context, opt options, intent clientstate.CommandIntent, validate func(callerState, transfer.Identity) error) (requestFileLaunch, error) {
	var launch requestFileLaunch
	root, err := clientDirectoryCtx(ctx, opt)
	if err != nil {
		return launch, err
	}
	launch.key = opt.flags["operation-id"]
	if launch.key != "" && !operationID.MatchString(launch.key) {
		return launch, invalid("canonical operation ID required")
	}
	launch.state, err = openCallerState(ctx, root, true)
	if err != nil {
		return launch, err
	}
	launch.api, err = credentialClientCtx(ctx, opt, root)
	if err != nil {
		return launch, err
	}
	launch.identity, err = launch.api.Identity(ctx)
	if err != nil {
		return launch, productError(err)
	}
	if launch.key == "" {
		launch.key, err = launch.state.CommandPending(launch.identity, intent)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return launch, err
		}
	}
	// An existing journal owns the frozen request. Fresh requests validate
	// before the first caller-state write, including lock or pending ID files.
	if launch.key != "" {
		if _, err = launch.state.Load(launch.key); err == nil {
			launch.state, err = openCallerState(ctx, root, false)
			return launch, err
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return launch, err
		}
	}
	if err = validate(launch.state, launch.identity); err != nil {
		return launch, err
	}
	launch.state, err = openCallerState(ctx, root, false)
	if err != nil {
		return launch, err
	}
	if launch.key == "" {
		launch.key, err = service.NewID()
		if err == nil {
			launch.key, err = launch.state.UseCommandPending(ctx, launch.identity, intent, launch.key)
		}
	}
	return launch, err
}

// Receipt lookup is read-only and precedes this gate on redispatch. A saved
// ambient-only body can be sent to an older server with its refs omitted.
type contextCapabilityClient interface {
	JSON(context.Context, string, string, string, any, any) (domain.Response, error)
}

func gateContextRefs(ctx context.Context, api contextCapabilityClient, refs contextrefs.Refs, ambientOnly bool) (contextrefs.Refs, error) {
	explicit := len(explicitContextRefs(ctx)) != 0 || len(refs) != 0 && !ambientOnly
	if len(refs) == 0 && !explicit {
		return nil, nil
	}
	var caps struct {
		Features map[string]bool `json:"features"`
	}
	if _, err := api.JSON(ctx, "GET", "/api/v1/capabilities", "", nil, &caps); err != nil {
		return nil, productError(err)
	}
	if caps.Features[contextrefs.Field] {
		return refs, nil
	}
	if explicit {
		return nil, invalid("server does not support context_refs")
	}
	warnContextRefs(ctx)
	return nil, nil
}

func gateContextBody(ctx context.Context, api contextCapabilityClient, body []byte, ambientOnly bool) (json.RawMessage, error) {
	fields, refs, present, err := contextrefs.SplitObject(body)
	if err != nil {
		return nil, invalid("invalid request context_refs")
	}
	refs, err = gateContextRefs(ctx, api, refs, ambientOnly)
	if err != nil {
		return nil, err
	}
	if !present || len(refs) != 0 {
		return body, nil
	}
	return json.Marshal(fields)
}

func prepareContextBody(ctx context.Context, api contextCapabilityClient, body []byte) (json.RawMessage, bool, error) {
	fields, fileRefs, present, err := contextrefs.SplitObject(body)
	if err != nil {
		return nil, false, invalid("invalid request context_refs")
	}
	refs, ambientOnly, err := cliContextRefs(ctx, fileRefs)
	if err != nil {
		return nil, false, err
	}
	refs, err = gateContextRefs(ctx, api, refs, ambientOnly)
	if err != nil {
		return nil, false, err
	}
	if !present && len(refs) == 0 {
		return body, ambientOnly, nil
	}
	if len(refs) != 0 {
		fields[contextrefs.Field], _ = json.Marshal(refs)
	}
	raw, err := json.Marshal(fields)
	return raw, ambientOnly, err
}

func dispatchContextMutation(ctx context.Context, api *client.Client, state callerState, j transfer.Journal) (domain.Response, string, error) {
	return mutationDispatch(ctx, api, state, j.OperationID, j.Method, j.Target, json.RawMessage(j.FinalBody), j.Preconditions, func(id string, raw []byte) (domain.Response, error) {
		body, err := gateContextBody(ctx, api, raw, j.ContextRefsAmbientOnly)
		if err != nil {
			return domain.Response{}, err
		}
		return api.JSONHeaders(ctx, j.Method, j.Target, id, body, nil, j.Preconditions)
	})
}

func scopeContextRefFlags(opt options) error {
	if len(opt.contextRefs) == 0 {
		return nil
	}
	switch cmd := opt.command[0]; cmd {
	case "import", "generate", "ask":
		return nil
	case "scan":
		if len(opt.command) == 1 {
			return nil
		}
	case "authoring":
		if len(opt.command) == 2 && (opt.command[1] == "submit" || opt.command[1] == "generate") {
			return nil
		}
	case "drafts":
		if len(opt.command) == 3 && opt.command[1] == "retry" {
			return nil
		}
	case "documents", "jobs":
		if len(opt.command) == 2 && opt.command[1] == "list" && len(opt.contextRefs) == 1 {
			opt.flags["context-ref"] = opt.contextRefs[0]
			return nil
		}
	}
	return invalid("--context-ref is unsupported for this command or repeated on a list")
}
