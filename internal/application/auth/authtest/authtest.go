package authtest

import (
	"context"
	"encoding/json"
	"fmt"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

// IssueOwner mints a real cli_local owner session through Service.IssueLocalOwnerSession.
func IssueOwner(ctx context.Context, core *appauth.Service, origin, label string) (domain.LocalOwnerSessionResult, error) {
	opID, err := service.NewID()
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	if origin == "" {
		origin = "http://127.0.0.1:9270"
	}
	if label == "" {
		label = "test owner"
	}
	resp, err := core.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: label,
		Origin:      origin,
		OperationID: opID,
	})
	if err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	var out domain.LocalOwnerSessionResult
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return domain.LocalOwnerSessionResult{}, err
	}
	if out.Token == "" {
		return domain.LocalOwnerSessionResult{}, fmt.Errorf("authtest: empty token")
	}
	return out, nil
}
