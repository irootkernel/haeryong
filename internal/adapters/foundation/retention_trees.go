package foundation

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// DiscoverProtectedTrees observes the four protected local authoring & recovery
// tree classes strictly outside Store.mu, composes logical DB state in a short
// read transaction, and returns pathless summaries (never leaking raw host paths).
func (s *Store) DiscoverProtectedTrees(ctx context.Context) (domain.ProtectedTreesSummary, error) {
	dataDir := s.CopyProfile().DataDir
	readDir := s.readDir
	if readDir == nil {
		readDir = os.ReadDir
	}

	// 1. Physical filesystem observations strictly outside Store.mu.
	spoolItems := map[string]domain.ProtectedTreeItem{}
	spoolRoot := filepath.Join(dataDir, "storage", "provider-spool")
	if projects, err := readDir(spoolRoot); err == nil {
		for _, proj := range projects {
			if ctx.Err() != nil {
				return domain.ProtectedTreesSummary{}, ctx.Err()
			}
			if !proj.IsDir() {
				continue
			}
			works, err := readDir(filepath.Join(spoolRoot, proj.Name()))
			if err != nil {
				continue
			}
			for _, w := range works {
				if !w.IsDir() {
					continue
				}
				id := proj.Name() + "/" + w.Name()
				spoolItems[id] = domain.ProtectedTreeItem{
					ID:     w.Name(),
					Class:  "open_or_conflicted_authoring_roots",
					Reason: "indefinite_protected_spool_root",
				}
			}
		}
	}

	retainedItems := map[string]domain.ProtectedTreeItem{}
	retainedRoot := filepath.Join(dataDir, "storage", "authoring-retained")
	if entries, err := readDir(retainedRoot); err == nil {
		for _, entry := range entries {
			if ctx.Err() != nil {
				return domain.ProtectedTreesSummary{}, ctx.Err()
			}
			if !entry.IsDir() {
				continue
			}
			retainedItems[entry.Name()] = domain.ProtectedTreeItem{
				ID:     entry.Name(),
				Class:  "retained_displaced_trees",
				Reason: "indefinite_protected_retained_displaced_tree",
			}
		}
	}

	priorItems := map[string]domain.ProtectedTreeItem{}
	if entries, err := readDir(dataDir); err == nil {
		for _, entry := range entries {
			if ctx.Err() != nil {
				return domain.ProtectedTreesSummary{}, ctx.Err()
			}
			name := entry.Name()
			if strings.HasPrefix(name, ".restore-") && strings.HasSuffix(name, ".prior") && entry.IsDir() {
				restoreID := strings.TrimSuffix(strings.TrimPrefix(name, ".restore-"), ".prior")
				priorItems[restoreID] = domain.ProtectedTreeItem{
					ID:     restoreID,
					Class:  "restore_prior_trees",
					Reason: "indefinite_protected_restore_prior_tree",
				}
			}
		}
	}

	// 2. Short SQLite read for logical authoring_works metadata.
	var works []domain.ProtectedTreeDBRow
	if err := s.Write(ctx, func(tx app.WriteTx) error {
		var err error
		works, err = tx.AuthoringWorksForProtectedTrees()
		return err
	}); err != nil {
		return domain.ProtectedTreesSummary{}, err
	}

	installJournalItems := map[string]domain.ProtectedTreeItem{}
	for _, w := range works {
		if w.Status != "" && w.Status != "released" && w.Status != "completed" {
			key := w.ProjectID + "/" + w.WorkID
			reason := "open_authoring_work"
			if w.ConflictReason != "" {
				reason = "conflicted_authoring_work"
			}
			spoolItems[key] = domain.ProtectedTreeItem{
				ID:     w.WorkID,
				Class:  "open_or_conflicted_authoring_roots",
				Reason: reason,
			}
		}
		if w.Installing != "" || w.Displaced != "" {
			installJournalItems[w.WorkID] = domain.ProtectedTreeItem{
				ID:     w.WorkID,
				Class:  "unresolved_install_journals",
				Reason: "unresolved_install_journal",
			}
		}
		if w.RetainedDir != "" {
			retainedItems[w.WorkID] = domain.ProtectedTreeItem{
				ID:     w.WorkID,
				Class:  "retained_displaced_trees",
				Reason: "retained_displaced_tree",
			}
		}
	}

	toSorted := func(m map[string]domain.ProtectedTreeItem) []domain.ProtectedTreeItem {
		out := make([]domain.ProtectedTreeItem, 0, len(m))
		for _, v := range m {
			out = append(out, v)
		}
		sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
		return out
	}

	c1 := toSorted(spoolItems)
	c2 := toSorted(installJournalItems)
	c3 := toSorted(retainedItems)
	c4 := toSorted(priorItems)

	classes := []domain.ProtectedTreeClassSummary{
		{Class: "open_or_conflicted_authoring_roots", Policy: "indefinite_protected", Count: len(c1), Items: c1},
		{Class: "unresolved_install_journals", Policy: "indefinite_protected", Count: len(c2), Items: c2},
		{Class: "retained_displaced_trees", Policy: "indefinite_protected", Count: len(c3), Items: c3},
		{Class: "restore_prior_trees", Policy: "indefinite_protected", Count: len(c4), Items: c4},
	}
	return domain.ProtectedTreesSummary{
		Policy:     "indefinite_protected",
		TotalCount: len(c1) + len(c2) + len(c3) + len(c4),
		Classes:    classes,
	}, nil
}
