package main

import (
	"context"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"reflect"
	"strings"
)

func authoringGeneration(ctx context.Context, a *importer.Authoring, g *generation.Service, token, key string, local localcontrol.AuthoringInvocation) (domain.Response, error) {
	input, e := generation.DecodeRequest(strings.NewReader(string(local.Generation)))
	if e != nil {
		return domain.Response{}, e
	}
	precondition := local.Request.Precondition
	if precondition == nil || input.Intent != "draft" || input.BasePresent && !reflect.DeepEqual(input.BaseVersionID, precondition.BaseVersionID) {
		return domain.Response{}, domain.ErrInvalidTarget
	}
	input.BasePresent = true
	input.BaseVersionID = precondition.BaseVersionID
	input.WorkspaceUpdate = precondition
	input.PrepareWorkspace = func(ctx context.Context) error {
		work, e := a.WorkspaceAdmission(ctx, token, local.InvocationCheckout, precondition)
		if e != nil {
			return e
		}
		if input.ProjectID != work.ProjectID || !reflect.DeepEqual(input.DocumentID, work.DocumentID) || !reflect.DeepEqual(input.BaseVersionID, work.BaseVersionID) {
			return domain.ErrInvalidTarget
		}
		return nil
	}
	input.ValidateWorkspace = func(ctx context.Context, tx app.WriteTx, p *domain.WorkspaceUpdate) error {
		_, e := importer.CaptureWorkspaceUpdate(ctx, tx, token, a, p)
		return e
	}
	input.BindWorkspace = func(ctx context.Context, tx app.WriteTx, g domain.GenerationIntent) (*domain.WorkspaceUpdate, error) {
		return a.BindGeneration(ctx, tx, token, key, g)
	}
	return g.Start(ctx, token, key, input)
}
