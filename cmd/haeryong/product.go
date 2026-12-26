package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	client "haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func isProductCommand(opt options) bool {
	return isProductCommandCtx(context.Background(), opt)
}

func isProductCommandCtx(ctx context.Context, opt options) bool {
	if len(opt.command) >= 2 && opt.command[0] == "auth" && opt.command[1] == "sessions" {
		return true
	}
	switch opt.command[0] {
	case "overlays", "related", "topics", "scan", "findings", "providers", "lifecycle", "trash", "retention", "revisit", "review", "backlinks", "indexes", "references", "search", "import", "package", "uploads", "documents", "files", "operations", "jobs", "config", "projects", "events", "sources", "evidence", "assessments":
		return true
	case "doctor", "status":
		if opt.flags["credential"] != "" || opt.flags["client-dir"] != "" {
			return true
		}
		root, e := clientDirectoryCtx(ctx, opt)
		if e != nil {
			return false
		}
		_, e = fsFor(ctx).Stat(filepath.Join(root, "credential.json"))
		return e == nil
	}
	return false
}
func clientDirectory(opt options) (string, error) {
	return clientDirectoryCtx(context.Background(), opt)
}
func clientDirectoryCtx(ctx context.Context, opt options) (string, error) {
	return clientDirectoryWith(opt, userConfigDirFor(ctx))
}
func clientDirectoryWith(opt options, userConfigDir func() (string, error)) (string, error) {
	if v := opt.flags["client-dir"]; v != "" {
		return filepath.Abs(v)
	}
	if userConfigDir == nil {
		userConfigDir = os.UserConfigDir
	}
	home, e := userConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(home, "haeryong", "clients", opt.selection.Profile), nil
}
func selectedClient(ctx context.Context, opt options) (*client.Client, callerState, error) {
	root, e := clientDirectoryCtx(ctx, opt)
	if e != nil {
		return nil, nil, e
	}
	state, e := openCallerState(ctx, root, false)
	if e != nil {
		return nil, nil, e
	}
	api, e := credentialClientCtx(ctx, opt, root)
	if e != nil {
		return nil, nil, e
	}
	if _, e = api.Identity(ctx); e != nil {
		return nil, nil, productError(e)
	}
	return api, state, nil
}

func credentialClientCtx(ctx context.Context, opt options, root string) (*client.Client, error) {
	path := opt.flags["credential"]
	if path == "" {
		path = filepath.Join(root, "credential.json")
	}
	credential, e := loadCredentialCtx(ctx, path)
	if e != nil {
		return nil, commandError{3, e}
	}
	endpoint := opt.endpoint
	if endpoint == "" {
		endpoint = credential.Endpoint
	}
	api, e := newClientCtx(ctx, endpoint, opt.selection.Profile, credential)
	if e != nil {
		return nil, commandError{3, e}
	}
	return api, nil
}
func productError(err error) error {
	if err == nil {
		return nil
	}
	var api *client.Error
	if errors.As(err, &api) {
		code := 5
		switch {
		case api.Code == "OPERATION_RECONCILIATION_REQUIRED" || api.Code == "PROVIDER_OUTCOME_UNKNOWN":
			code = 6
		case api.Code == "SOURCE_UNAVAILABLE" || api.Code == "REVISION_UNAVAILABLE":
			code = 5
		case api.Status == 400 || api.Status == 422:
			code = 2
		case api.Status == 401 || api.Status == 403 || api.Status == 404:
			code = 3
		case api.Status == 416:
			code = 2
		case api.Status == 409 || api.Status == 410 || api.Status == 412 || api.Status == 428:
			code = 4
		}
		return commandError{code, err}
	}
	if errors.Is(err, transfer.ErrInvalid) {
		return commandError{2, err}
	}
	if errors.Is(err, transfer.ErrIntent) || errors.Is(err, domain.ErrConflict) || errors.Is(err, importer.ErrInputChanged) {
		return commandError{4, err}
	}
	if errors.Is(err, transfer.ErrReconcile) {
		return commandError{6, err}
	}
	return err
}
func productCommand(ctx context.Context, opt options, emit func(any) error) error {
	api, state, e := selectedClient(ctx, opt)
	if e != nil {
		return e
	}
	if ref := opt.flags["context-ref"]; ref != "" {
		if _, e := gateContextRefs(ctx, api, contextrefs.Refs{ref}, false); e != nil {
			return e
		}
	}
	call := func(method, path string, body any) error {
		if method == "GET" {
			var data json.RawMessage
			_, e := api.JSON(ctx, method, path, "", body, &data)
			if e != nil {
				return productError(e)
			}
			return emit(data)
		}
		result, key, e := mutation(ctx, api, state, opt.flags["operation-id"], method, path, body)
		finish := func() error {
			if opt.flags["operation-id"] != "" {
				return nil
			}
			return finishMutation(context.Background(), state, clientstate.CommandIntent{Method: method, Target: path}, key)
		}
		if e != nil {
			return recordedError(productError(e), result, key, finish)
		}
		if e = emit(map[string]any{"operation_id": key, "result": json.RawMessage(result.Body)}); e != nil {
			return e
		}
		return finish()
	}

	args := opt.command
	switch args[0] {
	case "scan", "findings":
		return scanCLI(ctx, api, state, opt, emit)
	case "lifecycle", "trash":
		return lifecycleCLI(ctx, api, state, opt, emit)
	case "retention":
		return retentionCLI(ctx, api, state, opt, emit)
	case "revisit":
		return revisitCLI(ctx, api, state, opt, emit)
	case "review":
		return reviewCLI(ctx, api, state, opt, emit)
	case "backlinks", "indexes":
		path, err := connectedCLIPath(opt)
		if err != nil {
			return err
		}
		if args[0] == "indexes" && args[1] == "rebuild" {
			return call("POST", path, map[string]string{"kind": opt.flags["kind"]})
		}
		return call("GET", path, nil)
	case "overlays":
		return findingActionCLI(ctx, api, state, opt, emit)
	case "related", "topics":
		if args[0] == "topics" && len(args) > 1 && args[1] == "set" {
			return findingActionCLI(ctx, api, state, opt, emit)
		}
		path, err := managementCLIPath(opt)
		if err != nil {
			return err
		}
		return call("GET", path, nil)
	case "references":
		return referenceCLI(ctx, api, opt, emit)
	case "search":
		if len(args) != 1 {
			return invalid("search accepts flags only")
		}
		values := url.Values{}
		for flag, key := range map[string]string{"query": "q", "project": "project_id", "lifecycle": "lifecycle", "versions": "versions", "kind": "kind", "cursor": "cursor", "limit": "limit", "document-purpose": "document_purpose"} {
			if v, ok := opt.flags[flag]; ok {
				values.Set(key, v)
			}
		}
		return call("GET", "/api/v1/search?"+values.Encode(), nil)

	case "import", "package":
		validate := args[0] == "package"
		position := 1
		if validate {
			if len(args) < 2 || args[1] != "validate" {
				return invalid("use package validate PATH")
			}
			position = 2
		}
		if len(args) != position+1 {
			return invalid("input PATH required")
		}
		input := transfer.Input{Path: args[position], OperationID: opt.flags["operation-id"], ProjectID: opt.flags["project"], DocumentID: opt.flags["document"], NewDocument: opt.flags["new-document"] == "true", BaseVersionID: opt.flags["base-version"], VersionID: opt.flags["version"], Metadata: opt.flags["metadata"], Validate: validate}
		if input.NewDocument && input.DocumentID != "" {
			return invalid("--new-document and --document conflict")
		}
		runner := transfer.New(api, state)
		if !validate {
			runner.ImportContextRefs = func(j transfer.Journal) (contextrefs.Refs, bool, error) {
				if j.FinalBody != nil {
					_, refs, _, err := contextrefs.SplitObject(j.FinalBody)
					if err != nil {
						return nil, false, invalid("invalid saved import context_refs")
					}
					refs, err = gateContextRefs(ctx, api, refs, j.ContextRefsAmbientOnly)
					return refs, j.ContextRefsAmbientOnly, err
				}
				refs, ambientOnly := j.ContextRefs, j.ContextRefsAmbientOnly
				if j.OperationID == "" {
					var err error
					refs, ambientOnly, err = cliContextRefs(ctx, nil)
					if err != nil {
						return nil, false, err
					}
				}
				refs, err := gateContextRefs(ctx, api, refs, ambientOnly)
				return refs, ambientOnly, err
			}
		}
		journal, e := runner.Run(ctx, input)
		if e != nil {
			if journal.Response != nil && journal.Response.Status >= 400 {
				return recordedError(productError(e), *journal.Response, journal.OperationID, func() error {
					if input.OperationID != "" {
						return nil
					}
					return state.FinishPending(ctx, journal.Identity, input, journal.OperationID)
				})
			}
			return productError(e)
		}
		out := map[string]any{"operation_id": journal.OperationID, "upload_id": journal.Result.UploadID, "upload_create_operation_id": journal.Result.CreateKey, "upload_complete_operation_id": journal.Result.CompleteKey, "dispatch_phase": journal.Phase, "selection": journal.Selection, "base_version_id": journal.BaseVersionID, "result": json.RawMessage(journal.Response.Body)}

		if !validate && journal.Response.Status == 202 {
			var creation struct {
				JobID string `json:"job_id"`
			}
			if e = json.Unmarshal(journal.Response.Body, &creation); e != nil {
				return e
			}
			if creation.JobID != "" {
				ticker := time.NewTicker(100 * time.Millisecond)
				defer ticker.Stop()
				for {
					job, e := api.Job(ctx, creation.JobID)
					if e != nil {
						return productError(e)
					}
					out["job_outcome"] = job
					if job.State == "completed" {
						var published struct {
							Document string `json:"document_id"`
							Version  string `json:"version_id"`
						}
						if e = json.Unmarshal(job.Result, &published); e != nil {
							return e
						}
						out["document_id"], out["version_id"] = published.Document, published.Version
						if published.Document != "" {
							if e = state.Remember(transfer.Selection{ProjectID: journal.Selection.ProjectID, DocumentID: &published.Document}); e != nil {
								return e
							}
						}
						break
					}
					if job.State == "failed" || job.State == "cancelled" {
						if e = emit(out); e != nil {
							return e
						}
						if e = state.FinishPending(ctx, journal.Identity, input, journal.OperationID); e != nil {
							return e
						}
						return commandError{5, fmt.Errorf("import %s: %s", job.State, job.Error)}
					}
					select {
					case <-ctx.Done():
						return productError(transfer.ErrReconcile)
					case <-ticker.C:
					}
				}
			}
		}
		if e = emit(out); e != nil {
			return e
		}
		return state.FinishPending(ctx, journal.Identity, input, journal.OperationID)
	case "documents":
		if len(args) == 2 && args[1] == "list" {
			values := url.Values{}
			for flag, key := range map[string]string{"project": "project_id", "lifecycle": "lifecycle", "review": "review", "revisit": "revisit", "document-purpose": "document_purpose", "context-ref": "context_ref", "cursor": "cursor", "limit": "limit"} {
				if value, supplied := opt.flags[flag]; supplied {
					values.Set(key, value)
				}
			}
			return call("GET", "/api/v1/documents?"+values.Encode(), nil)
		}
		if len(args) != 3 || args[1] != "show" {
			return invalid("use documents list or documents show ID")
		}
		if opt.flags["version"] != "" {
			var version json.RawMessage
			if _, e := api.JSON(ctx, "GET", "/api/v1/versions/"+opt.flags["version"], "", nil, &version); e != nil {
				return productError(e)
			}
			var binding struct {
				DocumentID string `json:"document_id"`
			}
			if e := json.Unmarshal(version, &binding); e != nil {
				return e
			}
			if binding.DocumentID != args[2] {
				return productError(&client.Error{Status: 404, Code: "NOT_FOUND"})
			}
			return emit(version)
		}
		return call("GET", "/api/v1/documents/"+args[2], nil)
	case "projects":
		if len(args) == 2 && args[1] == "register" {
			return sourceCommand(ctx, opt, api, state, emit)
		}
		if len(args) == 2 && args[1] == "list" {
			values := url.Values{}
			for _, name := range []string{"cursor", "limit"} {
				if value := opt.flags[name]; value != "" {
					values.Set(name, value)
				}
			}
			return call("GET", "/api/v1/projects?"+values.Encode(), nil)
		}
		return invalid("use projects list or projects register --name NAME")
	case "sources", "evidence", "assessments":
		return sourceCommand(ctx, opt, api, state, emit)
	case "operations":
		if len(args) == 3 && args[1] == "show" {
			return call("GET", "/api/v1/operations/"+args[2], nil)
		}
	case "providers":
		if len(args) == 2 && args[1] == "status" {
			return call("GET", "/api/v1/providers", nil)
		}
	case "jobs":
		if len(args) > 1 && args[1] == "resume" {
			return resumeProviderCLI(ctx, api, state, opt, emit)
		}
		if len(args) == 2 && args[1] == "list" {
			if ref := opt.flags["context-ref"]; ref != "" {
				return call("GET", "/api/v1/jobs?"+url.Values{"context_ref": {ref}}.Encode(), nil)
			}
			return call("GET", "/api/v1/jobs", nil)
		}
		if len(args) == 3 && args[1] == "show" {
			return call("GET", "/api/v1/jobs/"+args[2], nil)
		}
		if len(args) == 3 && args[1] == "cancel" {
			return call("POST", "/api/v1/jobs/"+args[2]+"/cancel", map[string]any{})
		}
	case "uploads":
		if len(args) == 3 && args[1] == "resume" {
			journal, e := transfer.New(api, state).Resume(ctx, args[2], opt.flags["input"], opt.flags["operation-id"])
			if e != nil {
				return productError(e)
			}
			if e = emit(map[string]any{"upload_id": args[2], "state": journal.Result.Phase, "operation_id": journal.Result.CompleteKey, "checkpoint": journal.Result.Checkpoint}); e != nil {
				return e
			}
			if opt.flags["operation-id"] == "" {
				return state.FinishPending(ctx, journal.Identity, transfer.Input{ResumeUploadID: args[2]}, journal.Result.CompleteKey)
			}
			return nil
		}

		if len(args) == 2 && args[1] == "list" {
			query := url.Values{}
			for _, k := range []string{"state", "cursor", "unadopted"} {
				if v := opt.flags[k]; v != "" {
					query.Set(k, v)
				}
			}
			return call("GET", "/api/v1/uploads?"+query.Encode(), nil)
		}
		if len(args) == 3 && args[1] == "show" {
			return call("GET", "/api/v1/uploads/"+args[2], nil)
		}
		if len(args) == 3 && args[1] == "abandon" {
			return call("POST", "/api/v1/uploads/"+args[2]+"/abandon", map[string]any{})
		}
	case "files":
		return fileCommand(ctx, opt, api, emit)
	case "config":
		return configCommand(ctx, opt, api, state, emit)
	case "doctor":
		return doctorCommand(ctx, api, emit)
	case "status":
		if _, e = api.Identity(ctx); e != nil {
			return productError(e)
		}
		return call("GET", "/api/v1/status", nil)
	case "events":
		return eventCommand(ctx, opt, api, emit)
	case "auth":
		if len(args) >= 2 && args[1] == "sessions" {
			if len(args) == 3 && args[2] == "list" {
				return call("GET", "/api/v1/sessions", nil)
			}
			if len(args) == 4 && args[2] == "revoke" {
				if !operationID.MatchString(args[3]) {
					return invalid("invalid session id: canonical UUID required (use auth sessions list|revoke <session-id>)")
				}
				response, e := api.JSON(ctx, "DELETE", "/api/v1/sessions/"+url.PathEscape(args[3]), "", nil, nil)
				if e != nil {
					return productError(e)
				}
				if response.Status != 204 {
					return commandError{5, errors.New("unexpected revoke response")}
				}
				return emit(map[string]any{"session_id": args[3], "revoked": true})
			}
			return invalid("use auth sessions list|revoke")
		}
	}
	return commandError{5, fmt.Errorf("FEATURE_NOT_READY: %s", strings.Join(args, " "))}
}
func configCommand(ctx context.Context, opt options, api *client.Client, state callerState, emit func(any) error) error {
	args := opt.command
	if len(args) < 2 {
		return invalid("use config show/plan/apply/export/import")
	}
	if args[1] == "show" {
		var value any
		_, e := api.JSON(ctx, "GET", "/api/v1/configuration", "", nil, &value)
		if e != nil {
			return productError(e)
		}
		return emit(value)
	}
	if args[1] == "export" {
		var view config.View
		_, e := api.JSON(ctx, "GET", "/api/v1/configuration", "", nil, &view)
		if e != nil {
			return productError(e)
		}
		value, e := config.Decode(strings.NewReader(string(view.Value)), "json")
		if e != nil {
			return e
		}
		data, e := config.EncodeYAML(value)
		if e != nil {
			return e
		}
		if path := opt.flags["output"]; path != "" {
			f, e := fsFor(ctx).OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return e
			}
			_, e = f.Write(data)
			e = errors.Join(e, f.Sync(), f.Close())
			if e != nil {
				return e
			}
			return emit(map[string]any{"exported": path, "config_revision": view.ConfigRevision})
		}
		return emit(map[string]any{"format": "yaml", "snapshot": string(data), "config_revision": view.ConfigRevision})
	}
	if args[1] == "apply" {
		if len(args) != 3 || opt.flags["confirmed"] != "true" {
			return invalid("config apply PLAN_ID --expected-config-revision REV --confirmed")
		}
		revision, e := strconv.ParseInt(opt.flags["expected-config-revision"], 10, 64)
		if e != nil {
			return invalid("expected config revision required")
		}
		key := opt.flags["operation-id"]
		if key == "" {
			key = args[2]
		}
		response, id, e := mutation(ctx, api, state, key, "POST", "/api/v1/configuration/plans/"+args[2]+"/commit", config.CommitRequest{ExpectedRevision: revision, Confirmed: true})
		if e != nil {
			return productError(e)
		}
		return emit(map[string]any{"operation_id": id, "result": json.RawMessage(response.Body)})
	}
	if args[1] == "plan" || args[1] == "import" {
		path := opt.flags["file"]
		if path == "" && len(args) == 3 {
			path = args[2]
		}
		if path == "" || len(args) > 3 {
			return invalid("configuration input file required")
		}
		scope := config.Scope{Kind: "library"}
		if project := opt.flags["project"]; project != "" {
			scope = config.Scope{Kind: "project", ProjectID: project}
		}
		identity, e := api.Identity(ctx)
		if e != nil {
			return productError(e)
		}
		intent := clientstate.CommandIntent{Method: "POST", Target: "/api/v1/configuration/plans", SourcePath: path, ProjectID: opt.flags["project"], ExpectedRevision: opt.flags["expected-config-revision"]}
		id := opt.flags["operation-id"]
		if id != "" && !operationID.MatchString(id) {
			return invalid("canonical operation ID required")
		}
		if id == "" {
			candidate, e := service.NewID()
			if e != nil {
				return e
			}
			id, e = state.UseCommandPending(ctx, identity, intent, candidate)
			if e != nil {
				return e
			}
		}
		var body any
		saved, e := state.Load(id)
		if e == nil {
			if saved.Identity.LibraryID != identity.LibraryID || saved.Identity.PrincipalID != identity.PrincipalID || saved.Method != intent.Method || saved.Target != intent.Target {
				return productError(transfer.ErrIntent)
			}
			var original config.PlanRequest
			decoder := json.NewDecoder(strings.NewReader(string(saved.FinalBody)))
			decoder.UseNumber()
			if e = decoder.Decode(&original); e != nil {
				return e
			}
			if explicit := opt.flags["expected-config-revision"]; explicit != "" && explicit != strconv.FormatInt(original.ExpectedRevision, 10) {
				return productError(transfer.ErrIntent)
			}
			if opt.flags["project"] != "" && opt.flags["project"] != original.Scope.ProjectID {
				return productError(transfer.ErrIntent)
			}
			if opt.flags["scope"] != "" && opt.flags["scope"] != original.Scope.Kind {
				return productError(transfer.ErrIntent)
			}
			body = json.RawMessage(saved.FinalBody)
		} else if errors.Is(e, domain.ErrNotFound) {
			f, e := fsFor(ctx).Open(path)
			if e != nil {
				return e
			}
			format := opt.flags["format"]
			if format == "" {
				format = "yaml"
				if strings.EqualFold(filepath.Ext(path), ".json") {
					format = "json"
				}
			}
			changes, e := config.Decode(f, format)
			closeError := f.Close()
			if e != nil {
				return commandError{2, e}
			}
			if closeError != nil {
				return closeError
			}
			var view config.View
			if _, e = api.JSON(ctx, "GET", "/api/v1/configuration", "", nil, &view); e != nil {
				return productError(e)
			}
			revision := view.ConfigRevision
			if explicit := opt.flags["expected-config-revision"]; explicit != "" {
				revision, e = strconv.ParseInt(explicit, 10, 64)
				if e != nil || revision < 1 {
					return invalid("positive expected config revision required")
				}
			}
			body = config.PlanRequest{Scope: scope, ExpectedRevision: revision, Changes: changes}
		} else {
			return e
		}
		response, id, e := mutation(ctx, api, state, id, intent.Method, intent.Target, body)
		finish := func() error {
			if opt.flags["operation-id"] != "" {
				return nil
			}
			return state.FinishCommandPending(context.Background(), identity, intent, id)
		}
		if e != nil {
			return recordedError(productError(e), response, id, finish)
		}
		if e = emit(map[string]any{"operation_id": id, "result": json.RawMessage(response.Body)}); e != nil {
			return e
		}
		return finish()
	}
	return commandError{5, errors.New("FEATURE_NOT_READY")}
}
func fileCommand(ctx context.Context, opt options, api *client.Client, emit func(any) error) error {
	if len(opt.command) != 2 || opt.flags["version"] == "" {
		return invalid("files list/get/download --version ID")
	}
	version := opt.flags["version"]
	if opt.command[1] == "list" {
		cursor := opt.flags["cursor"]
		for {
			values := url.Values{}
			for _, k := range []string{"directory", "kind", "limit"} {
				if v := opt.flags[k]; v != "" {
					values.Set(k, v)
				}
			}
			if cursor != "" {
				values.Set("cursor", cursor)
			}
			var page struct {
				Items []json.RawMessage `json:"items"`
				Next  *string           `json:"next_cursor"`
			}
			_, e := api.JSON(ctx, "GET", "/api/v1/versions/"+version+"/files?"+values.Encode(), "", nil, &page)
			if e != nil {
				return productError(e)
			}
			for _, item := range page.Items {
				if e = emit(item); e != nil {
					return e
				}
			}
			if page.Next == nil {
				return nil
			}
			cursor = *page.Next
		}
	}
	if opt.command[1] == "download" {
		if opt.flags["output"] == "" {
			return invalid("files download requires --output")
		}
		out, e := api.DownloadDirectory(ctx, version, opt.flags["output"])
		if e != nil {
			return productError(e)
		}
		return emit(out)
	}
	if opt.command[1] == "get" {
		if opt.flags["path"] == "" || opt.flags["output"] == "" {
			return invalid("files get requires --path and --output")
		}
		out, metadata, e := api.Download(ctx, version, opt.flags["path"], opt.flags["output"], opt.flags["resolve-link"] == "true")
		if e != nil {
			return productError(e)
		}
		if metadata != nil {
			return emit(metadata)
		}
		return emit(out)
	}

	return commandError{5, errors.New("FEATURE_NOT_READY")}
}
