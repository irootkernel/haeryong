package importer

import (
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func draftImport(tx app.WriteTx, d domain.Draft) (domain.ImportIntent, error) {
	if d.Origin == "local_authoring" {
		local, e := app.LocalCandidateIntent(tx, d)
		local.Import.ContextRefs = d.ContextRefs
		return local.Import, e
	}
	if d.Origin != "" {
		return domain.ImportIntent{}, domain.ErrInvalidTarget
	}
	g, e := tx.GenerationIntent(d.JobID)
	if e != nil {
		return domain.ImportIntent{}, e
	}
	i := generationImport(g)
	i.ContextRefs = d.ContextRefs
	return i, nil
}
func draftAuthoringWork(tx app.WriteTx, d domain.Draft) (string, error) {
	if d.Origin == "local_authoring" {
		i, e := app.LocalCandidateIntent(tx, d)
		return i.WorkID, e
	}
	g, e := tx.GenerationIntent(d.JobID)
	if e != nil {
		return "", e
	}
	if g.WorkspaceUpdate == nil {
		return "", nil
	}
	return g.WorkspaceUpdate.WorkID, nil
}
func draftBaseCurrent(tx app.WriteTx, i domain.ImportIntent) (bool, error) {
	if i.NewDocument {
		return true, nil
	}
	d, e := tx.Document(i.DocumentID)
	if e != nil {
		return false, e
	}
	return d.LatestVersionID == i.BaseVersionID && d.Revision == i.DocumentRevision && d.Lifecycle != "trash" && d.Lifecycle != "purged", nil
}
