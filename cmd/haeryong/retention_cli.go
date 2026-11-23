package main

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	client "haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/clientstate"
)

func retentionCLI(ctx context.Context, api *client.Client, state *clientstate.Store, opt options, emit func(any) error) error {
	args := opt.command
	if len(args) < 2 {
		return invalid("retention requires subcommand: status, eligibility, audit or reconcile-clock")
	}
	switch args[1] {
	case "status":
		if len(args) != 2 {
			return invalid("retention status takes no positional arguments")
		}
		var data struct {
			Retention json.RawMessage `json:"retention"`
		}
		if _, err := api.JSON(ctx, "GET", "/api/v1/status", "", nil, &data); err != nil {
			return productError(err)
		}
		if len(data.Retention) == 0 {
			return emit(map[string]any{"available": false})
		}
		return emit(data.Retention)
	case "eligibility":
		if len(args) != 2 {
			return invalid("retention eligibility takes no positional arguments")
		}
		var data json.RawMessage
		if _, err := api.JSON(ctx, "GET", "/api/v1/retention/eligibility", "", nil, &data); err != nil {
			return productError(err)
		}
		return emit(data)
	case "audit":
		if len(args) != 2 {
			return invalid("retention audit takes no positional arguments")
		}
		q := url.Values{}
		if v := opt.flags["category"]; v != "" {
			q.Set("category", v)
		}
		if v := opt.flags["job"]; v != "" {
			q.Set("job_id", v)
		}
		if v := opt.flags["cursor"]; v != "" {
			q.Set("cursor", v)
		}
		if v := opt.flags["limit"]; v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > 256 {
				return invalid("--limit must be between 1 and 256")
			}
			q.Set("limit", strconv.Itoa(n))
		}
		target := "/api/v1/retention/audit"
		if encoded := q.Encode(); encoded != "" {
			target += "?" + encoded
		}
		var data json.RawMessage
		if _, err := api.JSON(ctx, "GET", target, "", nil, &data); err != nil {
			return productError(err)
		}
		return emit(data)
	case "reconcile-clock":
		if len(args) != 2 {
			return invalid("retention reconcile-clock takes no positional arguments")
		}
		if opt.flags["confirm"] != "true" && opt.flags["confirmed"] != "true" {
			return invalid("retention reconcile-clock requires --confirm")
		}
		revRaw := opt.flags["expected-config-revision"]
		if revRaw == "" {
			return invalid("retention reconcile-clock requires --expected-config-revision")
		}
		rev, err := strconv.ParseInt(revRaw, 10, 64)
		if err != nil || rev < 1 {
			return invalid("--expected-config-revision must be >= 1")
		}
		body := map[string]any{
			"expected_config_revision": rev,
			"confirmed":                true,
		}
		result, key, err := mutation(ctx, api, state, opt.flags["operation-id"], "POST", "/api/v1/retention/reconcile-clock", body)
		finish := func() error {
			if opt.flags["operation-id"] != "" {
				return nil
			}
			return finishMutation(context.Background(), state, clientstate.CommandIntent{Method: "POST", Target: "/api/v1/retention/reconcile-clock"}, key)
		}
		if err != nil {
			return recordedError(productError(err), result, key, finish)
		}
		if err := emit(map[string]any{"operation_id": key, "result": json.RawMessage(result.Body)}); err != nil {
			return err
		}
		return finish()
	default:
		return invalid("unknown retention subcommand: " + args[1])
	}
}
