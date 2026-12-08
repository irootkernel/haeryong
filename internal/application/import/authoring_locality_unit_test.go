package importer_test

import (
	"encoding/json"
	"os"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func newUnopenedAuthoring(t GinkgoTInterface) (*pureImportFixture, *memAuthoringFS, service.Profile, *importer.Authoring) {
	t.Helper()
	f := newPureImportFixture(t)
	fsys := newMemAuthoringFS()
	dataDir := "/mem/profile-" + key(t) + "/library"
	Expect(fsys.MkdirAll(path.Join(dataDir, "storage"), 0o700)).To(Succeed())
	Expect(fsys.WriteFile(path.Join(dataDir, "profile.json"), []byte(`{"profile":"test"}`), 0o600)).To(Succeed())
	h, err := f.store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	prof := service.Profile{ProfileID: h.Library.ProfileID, LibraryID: h.Library.ID, DataDir: dataDir, StorageState: "ready"}
	a := &importer.Authoring{Core: f.core, Profile: prof, Instance: key(t), FS: fsys}
	return f, fsys, prof, a
}

var _ = Describe("Task01102 locality guards", Label("unit"), func() {
	for _, mode := range []string{"empty-caller", "relative-caller", "missing-caller", "spool-alias", "project-alias", "missing-source"} {
		mode := mode
		It("AW37 "+mode+" refuses before allocation and preserves profile and source state", func() {
			t := GinkgoT()
			f, fsys, prof, a := newUnopenedAuthoring(t)
			caller := "/mem/caller-" + key(t)
			outside := "/mem/outside-" + key(t)
			Expect(fsys.MkdirAll(caller, 0o700)).To(Succeed())
			Expect(fsys.MkdirAll(outside, 0o700)).To(Succeed())
			sentinel := path.Join(outside, "source.txt")
			Expect(fsys.WriteFile(sentinel, []byte("never edit"), 0o600)).To(Succeed())

			switch mode {
			case "empty-caller":
				caller = ""
			case "relative-caller":
				caller = "."
			case "missing-caller":
				caller = path.Join(caller, "missing")
			case "spool-alias":
				Expect(fsys.Symlink(outside, path.Join(prof.DataDir, "storage", "provider-spool"))).To(Succeed())
			case "project-alias":
				spool := path.Join(prof.DataDir, "storage", "provider-spool")
				Expect(fsys.Mkdir(spool, 0o700)).To(Succeed())
				Expect(fsys.Symlink(outside, path.Join(spool, f.project))).To(Succeed())
			case "missing-source":
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					cfg, err := tx.Configuration()
					if err != nil {
						return err
					}
					var value map[string]any
					Expect(json.Unmarshal(cfg.Value, &value)).To(Succeed())
					value["projects"].(map[string]any)[f.project] = map[string]any{
						"sources": []domain.ManagedSourceMapping{{
							SourceID: "missing", Kind: "files", RootPath: path.Join(outside, "missing"),
							RetentionMode: "reference_only", ProviderIDs: []string{},
						}},
					}
					cfg.Value, _ = json.Marshal(value)
					prior := cfg.Revision
					cfg.Revision++
					cfg.Actor = "controlled locality"
					return tx.SetConfiguration(cfg, prior)
				})).To(Succeed())
			}

			beforeWorks := len(f.store.Imports.AuthoringWorks)
			beforeDrafts := len(f.store.Imports.Drafts)
			_, err := a.Request(ctx, f.token, key(t), caller, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
			if mode == "spool-alias" || mode == "project-alias" {
				Expect(err).To(MatchError(domain.ErrDenied))
			} else {
				Expect(err).To(MatchError(domain.ErrInvalidTarget))
			}
			Expect(len(f.store.Imports.AuthoringWorks)).To(Equal(beforeWorks))
			Expect(len(f.store.Imports.Drafts)).To(Equal(beforeDrafts))
			data, err := fsys.ReadFile(sentinel)
			Expect(err).To(Succeed())
			Expect(string(data)).To(Equal("never edit"))
			entries, err := fsys.ReadDir(outside)
			Expect(err).To(Succeed())
			Expect(entries).To(HaveLen(1))
		})
	}

	It("AW04 refuses checkout-contained and pending-storage targets before creating payload directories", func() {
		t := GinkgoT()
		f, fsys, prof, a := newUnopenedAuthoring(t)
		_, err := a.Request(ctx, f.token, key(t), path.Dir(prof.DataDir), importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(err).To(MatchError(domain.ErrDenied))
		_, err = fsys.Stat(path.Join(prof.DataDir, "storage", "provider-spool"))
		Expect(os.IsNotExist(err)).To(BeTrue())

		caller := "/mem/caller-pending-" + key(t)
		Expect(fsys.MkdirAll(caller, 0o700)).To(Succeed())
		a.Profile.StorageState = "pending"
		_, err = a.Request(ctx, f.token, key(t), caller, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(err).To(MatchError(domain.ErrDenied))
	})

	It("AW14 configured source-root symlink aliases refuse issuance before any source write", func() {
		t := GinkgoT()
		f, fsys, prof, a := newUnopenedAuthoring(t)
		ancestor := path.Dir(prof.DataDir)
		aliasDir := "/mem/alias-dir-" + key(t)
		Expect(fsys.MkdirAll(aliasDir, 0o700)).To(Succeed())
		alias := path.Join(aliasDir, "source-alias")
		Expect(fsys.Symlink(ancestor, alias)).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			cfg, err := tx.Configuration()
			if err != nil {
				return err
			}
			var value map[string]any
			Expect(json.Unmarshal(cfg.Value, &value)).To(Succeed())
			projects := value["projects"].(map[string]any)
			projects[f.project] = map[string]any{
				"sources": []domain.ManagedSourceMapping{{
					SourceID: "alias", Kind: "files", RootPath: alias,
					RetentionMode: "reference_only", ProviderIDs: []string{},
				}},
			}
			cfg.Value, _ = json.Marshal(value)
			previous := cfg.Revision
			cfg.Revision++
			cfg.Actor = "controlled authoring locality"
			return tx.SetConfiguration(cfg, previous)
		})).To(Succeed())
		caller := "/mem/caller-aw14-" + key(t)
		Expect(fsys.MkdirAll(caller, 0o700)).To(Succeed())
		_, err := a.Request(ctx, f.token, key(t), caller, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(err).To(MatchError(domain.ErrDenied))
		_, err = fsys.Stat(path.Join(prof.DataDir, "storage", "provider-spool"))
		Expect(os.IsNotExist(err)).To(BeTrue())
	})
})
