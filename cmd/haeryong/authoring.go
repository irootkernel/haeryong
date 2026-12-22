package main

import (
	"context"
	"encoding/json"
	"errors"
	"haeryong.local/haeryong/internal/contextrefs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"bytes"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

type pendingAuthoringError struct {
	cause     error
	operation string
}

func (e *pendingAuthoringError) Error() string              { return e.cause.Error() }
func (e *pendingAuthoringError) Unwrap() error              { return e.cause }
func (e *pendingAuthoringError) PendingOperationID() string { return e.operation }

func authoringError(e error) error {
	var local *localcontrol.BootstrapError
	if errors.As(e, &local) {
		e = &client.Error{Status: local.Status, Code: local.Code}
	}
	return productError(e)
}

func callerCheckout(ctx context.Context) (string, error) {
	fsys := fsFor(ctx)
	cwd, e := fsys.Getwd()
	if e != nil {
		return "", e
	}
	env := contextrefs.WithoutEnv(environFor(ctx))
	res := runCommandCtx(ctx, cwd, env, nil, "git", "rev-parse", "--show-toplevel")
	if res.Err == nil {
		cwd = strings.TrimSpace(string(res.Stdout))
	} else {
		if res.ExitCode != 128 {
			return "", invalid("caller checkout cannot be established")
		}
		// Ask Git about recognized repository layouts (including bare/ref
		// storage variants) before considering a standalone directory.
		discovery := runCommandCtx(ctx, cwd, env, nil, "git", "rev-parse", "--absolute-git-dir")
		if discovery.Err == nil {
			return "", invalid("caller checkout cannot be established")
		}
		// As in gitreader's root checks, .git (directory or gitfile) and a
		// bare HEAD/objects root are repository evidence, including broken
		// entries. A fatal discovery must never narrow that root to the CWD.
		for ancestor := cwd; ; ancestor = filepath.Dir(ancestor) {
			if _, err := fsys.Lstat(filepath.Join(ancestor, ".git")); err == nil || !errors.Is(err, os.ErrNotExist) {
				return "", invalid("caller checkout cannot be established")
			}
			bare := true
			for _, name := range []string{"HEAD", "objects", "refs"} {
				if _, err := fsys.Lstat(filepath.Join(ancestor, name)); errors.Is(err, os.ErrNotExist) {
					bare = false
				} else if err != nil {
					return "", invalid("caller checkout cannot be established")
				}
			}
			if bare {
				return "", invalid("caller checkout cannot be established")
			}
			if filepath.Dir(ancestor) == ancestor {
				break
			}
		}
		// No repository markers is not proof that Git's fatal error meant
		// nonrepository: validate the effective config without parsing stderr.
		cfgRes := runCommandCtx(ctx, cwd, env, nil, "git", "config", "--list", "--null")
		if cfgRes.Err != nil {
			return "", invalid("caller checkout cannot be established")
		}
		lookup := envLookupFor(ctx)
		for _, name := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR"} {
			if v, _ := lookup(name); v != "" {
				return "", invalid("caller checkout cannot be established")
			}
		}
	}
	physical, e := fsys.EvalSymlinks(cwd)
	if e != nil {
		return "", invalid("caller checkout cannot be established")
	}
	// A supplied Git context cannot select an unrelated working tree.
	actual, e := fsys.Getwd()
	if e != nil {
		return "", e
	}
	root, e := fsys.Stat(physical)
	if e != nil {
		return "", e
	}
	for ancestor := actual; ; ancestor = filepath.Dir(ancestor) {
		entry, err := fsys.Stat(ancestor)
		if err != nil {
			return "", invalid("caller checkout cannot be established")
		}
		if fsys.SameFile(root, entry) {
			return physical, nil
		}
		if filepath.Dir(ancestor) == ancestor {
			return "", invalid("caller checkout cannot be established")
		}
	}
}
func authoringCommand(ctx context.Context, opt options, emit func(any) error) (commandErr error) {
	if opt.endpoint != "" || len(opt.command) != 2 {
		return invalid("authoring requires a selected local profile and one action")
	}
	p, e := loadProfileCtx(ctx, opt.selection)
	if e != nil {
		return e
	}
	if p.StorageState != "ready" {
		return invalid("initialized ready profile required")
	}
	id, e := readDiscoveryCtx(ctx, p)
	if e != nil {
		return e
	}
	if _, e = verifyLocalCtx(ctx, p, id); e != nil {
		return e
	}
	clientRoot, e := clientDirectoryCtx(ctx, opt)
	if e != nil {
		return e
	}
	path := opt.flags["credential"]
	if path == "" {
		path = filepath.Join(clientRoot, "credential.json")
	}
	credential, e := loadCredentialCtx(ctx, path)
	if e != nil {
		return e
	}
	if credential.LibraryID != p.LibraryID || credential.Profile != p.Name || credential.Endpoint != id.Endpoint {
		return invalid("credential does not match serving local profile")
	}
	checkout, e := callerCheckout(ctx)
	if e != nil {
		return e
	}
	key := opt.flags["operation-id"]
	if key != "" && !operationID.MatchString(key) {
		return invalid("canonical operation ID required")
	}
	state, e := openCallerState(ctx, clientRoot, false)
	if e != nil {
		return e
	}
	api, e := newClientCtx(ctx, id.Endpoint, p.Name, credential)
	if e != nil {
		return e
	}
	identity, e := api.Identity(ctx)
	if e != nil {
		return e
	}
	selectors, e := authoringSelectors(opt, checkout)
	if e != nil {
		return e
	}
	var acknowledge func() error
	if key == "" {
		if opt.command[1] == "show" {
			key, e = service.NewID()
		} else {
			key, acknowledge, e = pendingKey(ctx, state, identity, clientstate.CommandIntent{Method: "POST", Target: "/local/v1/authoring", AuthoringSelectors: string(selectors)})
		}
		if e != nil {
			return e
		}
	}
	// Definitive errors release the automatic index only after main emits them.
	// Unknown delivery and local file/transport errors preserve the pending key.
	defer func() {
		if commandErr != nil {
			commandErr = afterDefinitive(authoringError(commandErr), key, acknowledge)
			var recorded *recordedCommandError
			if acknowledge != nil && !errors.As(commandErr, &recorded) {
				commandErr = &pendingAuthoringError{cause: commandErr, operation: key}
			}
		}
	}()
	originalEmit := emit
	emit = func(value any) error {
		if opt.command[1] != "show" {
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			var result map[string]json.RawMessage
			if err = json.Unmarshal(raw, &result); err != nil {
				return err
			}
			result["operation_id"], _ = json.Marshal(key)
			value = result
		}
		if err := originalEmit(value); err != nil {
			return err
		}
		if acknowledge != nil {
			return acknowledge()
		}
		return nil
	}
	release, e := state.Lock(ctx, key)
	if e != nil {
		return e
	}
	defer release()
	journal, loadError := state.Load(key)
	if loadError == nil {
		if journal.Authoring == nil || journal.Identity.LibraryID != identity.LibraryID || journal.Identity.PrincipalID != identity.PrincipalID || !bytes.Equal(journal.Authoring.Selectors, selectors) {
			return transfer.ErrIntent
		}
		result, reconcileError := transfer.AwaitOperation(ctx, api, key)
		if reconcileError == nil {
			if opt.command[1] == "open" || opt.command[1] == "reopen" || opt.command[1] == "takeover" {
				var original localcontrol.AuthoringInvocation
				if e = json.Unmarshal(journal.FinalBody, &original); e != nil {
					return e
				}
				raw, e := localcontrol.AuthoringCall(ctx, p, id, credential.Token, key, original)
				if e != nil {
					return e
				}
				return emit(raw)
			}
			return emit(json.RawMessage(result.Body))
		}
		if !errors.Is(reconcileError, domain.ErrNotFound) {
			return productError(reconcileError)
		}
		if journal.Identity.RuntimeGeneration != identity.RuntimeGeneration {
			return transfer.ErrReconcile
		}
		var original localcontrol.AuthoringInvocation
		if e = json.Unmarshal(journal.FinalBody, &original); e != nil {
			return e
		}
		switch original.Request.Action {
		case "submit":
			original.Request.ContextRefs, e = gateContextRefs(ctx, api, original.Request.ContextRefs, journal.ContextRefsAmbientOnly)
		case "generate":
			original.Generation, e = gateContextBody(ctx, api, original.Generation, journal.ContextRefsAmbientOnly)
		}
		if e != nil {
			return e
		}
		raw, e := localcontrol.AuthoringCall(ctx, p, id, credential.Token, key, original)
		if e != nil {
			return e
		}
		return emit(raw)
	}
	if !errors.Is(loadError, domain.ErrNotFound) {
		return loadError
	}
	in := importer.AuthoringRequest{Action: opt.command[1], ProjectID: opt.flags["project"], WorkID: opt.flags["work"], ReceiptID: opt.flags["receipt"], Title: opt.flags["name"], CandidateID: opt.flags["draft"]}
	if purpose := opt.flags["document-purpose"]; purpose != "" {
		in.DocumentPurpose = &purpose
	}
	if revision := opt.flags["expected-revision"]; revision != "" {
		in.CandidateRevision, e = strconv.ParseInt(revision, 10, 64)
		if e != nil || in.CandidateRevision < 1 {
			return invalid("positive candidate revision required")
		}
	}
	if document := opt.flags["document"]; document != "" {
		in.DocumentID = &document
	}
	invocation := localcontrol.AuthoringInvocation{Request: in, InvocationCheckout: checkout}
	if input := opt.flags["input"]; input != "" {
		raw, e := fsFor(ctx).ReadFile(input)
		if e != nil {
			return e
		}
		var saved importer.AuthoringView
		if e = json.Unmarshal(raw, &saved); e != nil {
			return invalid("saved local authoring selection required")
		}
		if invocation.Request.WorkID != "" && invocation.Request.WorkID != saved.WorkID {
			return invalid("explicit work does not match saved authoring selection")
		}
		invocation.Request.Precondition = &saved.Precondition
		invocation.Request.WorkID = saved.WorkID
	}
	var ambientOnly bool
	if in.Action == "submit" {
		if invocation.Request.Precondition == nil {
			return invalid("submit requires --input saved-open.json")
		}
		refs, ambient, e := cliContextRefs(ctx, nil)
		if e != nil {
			return e
		}
		ambientOnly = ambient
		refs, e = gateContextRefs(ctx, api, refs, ambientOnly)
		if e != nil {
			return e
		}
		show := invocation
		show.Request.Action = "show"
		raw, e := localcontrol.AuthoringCall(ctx, p, id, credential.Token, key, show)
		if e != nil {
			return e
		}
		var saved importer.AuthoringView
		if e = json.Unmarshal(raw, &saved); e != nil {
			return e
		}
		digest, e := authoringDigestCtx(ctx, saved.AbsolutePath)
		if e != nil {
			return invalid("issued working tree unavailable")
		}
		invocation.Request.ContextRefs = refs
		invocation.Request.SubmittedDigest = digest
	}
	if in.Action == "generate" {
		raw, e := fsFor(ctx).ReadFile(opt.flags["request-file"])
		if e != nil {
			return invalid("readable generation request file required")
		}
		invocation.Generation, ambientOnly, e = prepareContextBody(ctx, api, raw)
		if e != nil {
			return e
		}
	}
	if in.Action != "show" {
		raw, e := json.Marshal(invocation)
		if e != nil {
			return e
		}
		journal = transfer.Journal{OperationID: key, ContextRefsAmbientOnly: ambientOnly, Purpose: "mutation", Identity: identity, Method: "POST", Target: "/local/v1/authoring", FinalBody: raw, Phase: "dispatch", Authoring: &transfer.AuthoringLaunch{Selectors: selectors}}
		if e = state.Save(journal); e != nil {
			return e
		}
	}
	raw, e := localcontrol.AuthoringCall(ctx, p, id, credential.Token, key, invocation)
	if e != nil {
		return e
	}
	return emit(raw)
}
