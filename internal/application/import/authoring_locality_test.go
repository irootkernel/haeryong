package importer_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func authoringCounts(f *fixture) map[string]int {
	out := map[string]int{}
	for _, table := range []string{"authoring_works", "authoring_operations", "operation_receipts", "documents", "document_versions", "drafts", "jobs", "provider_attempts", "local_draft_intents"} {
		out[table] = f.pinCount("SELECT count(*) FROM " + table)
	}
	return out
}

var _ = Describe("Task01102 physical locality observations", Label("persistence"), func() {
	for _, mode := range []string{"empty-caller", "relative-caller", "missing-caller", "spool-alias", "project-alias", "missing-source"} {
		It("AW37 "+mode+" refuses before allocation and preserves physical profile and source state", func() {
			f := newFixture(GinkgoT())
			a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
			caller := GinkgoT().TempDir()
			outside := GinkgoT().TempDir()
			sentinel := filepath.Join(outside, "source.txt")
			Expect(os.WriteFile(sentinel, []byte("never edit"), 0600)).To(Succeed())
			switch mode {
			case "empty-caller":
				caller = ""
			case "relative-caller":
				caller = "."
			case "missing-caller":
				caller = filepath.Join(caller, "missing")
			case "spool-alias":
				Expect(os.Symlink(outside, filepath.Join(f.profile.DataDir, "storage", "provider-spool"))).To(Succeed())
			case "project-alias":
				spool := filepath.Join(f.profile.DataDir, "storage", "provider-spool")
				Expect(os.Mkdir(spool, 0700)).To(Succeed())
				Expect(os.Symlink(outside, filepath.Join(spool, f.project))).To(Succeed())
			case "missing-source":
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					cfg, e := tx.Configuration()
					if e != nil {
						return e
					}
					var value map[string]any
					Expect(json.Unmarshal(cfg.Value, &value)).To(Succeed())
					value["projects"].(map[string]any)[f.project] = map[string]any{"sources": []domain.ManagedSourceMapping{{SourceID: "missing", Kind: "files", RootPath: filepath.Join(outside, "missing"), RetentionMode: "reference_only", ProviderIDs: []string{}}}}
					cfg.Value, _ = json.Marshal(value)
					prior := cfg.Revision
					cfg.Revision++
					cfg.Actor = "controlled locality"
					return tx.SetConfiguration(cfg, prior)
				})).To(Succeed())
			}
			before := authoringCounts(f)
			profile, e := os.ReadFile(filepath.Join(f.profile.DataDir, "profile.json"))
			Expect(e).To(Succeed())
			info, e := os.Stat(f.profile.DataDir)
			Expect(e).To(Succeed())
			_, e = a.Request(ctx, f.token, key(GinkgoT()), caller, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
			if mode == "spool-alias" || mode == "project-alias" {
				Expect(e).To(MatchError(domain.ErrDenied))
			} else {
				Expect(e).To(MatchError(domain.ErrInvalidTarget))
			}
			Expect(authoringCounts(f)).To(Equal(before))
			bytes, e := os.ReadFile(sentinel)
			Expect(e).To(Succeed())
			Expect(string(bytes)).To(Equal("never edit"))
			current, e := os.ReadFile(filepath.Join(f.profile.DataDir, "profile.json"))
			Expect(e).To(Succeed())
			Expect(current).To(Equal(profile))
			after, e := os.Stat(f.profile.DataDir)
			Expect(e).To(Succeed())
			Expect(after.Mode()).To(Equal(info.Mode()))
			entries, e := os.ReadDir(outside)
			Expect(e).To(Succeed())
			Expect(entries).To(HaveLen(1))
		})
	}
	It("AW38 records case-alias applicability and refuses an observed physical caller alias before allocation", func() {
		f := newFixture(GinkgoT())
		caller := filepath.Dir(f.profile.DataDir)
		alias := strings.Replace(caller, "/private/tmp/", "/private/TMP/", 1)
		original, e := os.Stat(caller)
		Expect(e).To(Succeed())
		other, aliasError := os.Stat(alias)
		applicable := alias != caller && aliasError == nil && os.SameFile(original, other)
		AddReportEntry("physical case alias applicability", map[string]any{"observed": applicable, "case_alias_refusal_executed": applicable})
		if applicable {
			a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
			before := authoringCounts(f)
			_, e = a.Request(ctx, f.token, key(GinkgoT()), alias, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
			Expect(e).To(MatchError(domain.ErrDenied))
			Expect(authoringCounts(f)).To(Equal(before))
		}
	})
})
