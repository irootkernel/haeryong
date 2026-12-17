package importer_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/text/unicode/norm"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type intStagedDraftEntry struct {
	Path       string
	Kind       string
	Body       string
	LinkTarget string
}

func intDraftUploadEntries(f *fixture, draft string, doc *string, entries []intStagedDraftEntry) string {
	GinkgoHelper()
	t := GinkgoT()
	target := encodedTest(map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft})
	r, err := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{
		Purpose: "result", InputMode: "directory", Target: target,
	})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	var cp domain.Checkpoint
	for _, entry := range entries {
		chunk := importer.Chunk{Path: entry.Path, Kind: entry.Kind, Final: true}
		var reader *bytes.Reader
		switch entry.Kind {
		case "file":
			data := []byte(entry.Body)
			sum := sha256.Sum256(data)
			size := int64(len(data))
			chunk.Hash = hex.EncodeToString(sum[:])
			chunk.Length = &size
			reader = bytes.NewReader(data)
		case "symlink":
			chunk.LinkTarget = entry.LinkTarget
			reader = bytes.NewReader(nil)
		default:
			reader = bytes.NewReader(nil)
		}
		ack, err := f.core.Put(ctx, f.token, created.ID, chunk, reader)
		Expect(err).NotTo(HaveOccurred())
		cp = ack.Checkpoint
	}
	cp.Generation++
	cp.Complete = true
	r, err = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(t, r)["job_id"])).To(Succeed())
	return created.ID
}

type intPinObserverStore struct {
	*importerMemStore
	mu             sync.Mutex
	acquired       []domain.Pin
	released       []string
	failNextCommit error
}

func (s *intPinObserverStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.importerMemStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&intPinObserverTx{WriteTx: tx, parent: s})
	})
}

func (s *intPinObserverStore) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	return s.importerMemStore.Put(ctx, r, func(tx app.WriteTx, o domain.Object) error {
		if commit == nil {
			return nil
		}
		return commit(&intPinObserverTx{WriteTx: tx, parent: s}, o)
	})
}

type intPinObserverTx struct {
	app.WriteTx
	parent *intPinObserverStore
}

func (t *intPinObserverTx) AcquirePin(p domain.Pin) error {
	t.parent.mu.Lock()
	t.parent.acquired = append(t.parent.acquired, p)
	t.parent.mu.Unlock()
	return t.WriteTx.AcquirePin(p)
}

func (t *intPinObserverTx) ReleasePin(id string) error {
	t.parent.mu.Lock()
	t.parent.released = append(t.parent.released, id)
	t.parent.mu.Unlock()
	return t.WriteTx.ReleasePin(id)
}

func (t *intPinObserverTx) FinalizeImport(i domain.ImportIntent, v domain.Version) error {
	t.parent.mu.Lock()
	err := t.parent.failNextCommit
	t.parent.failNextCommit = nil
	t.parent.mu.Unlock()
	if err != nil {
		return err
	}
	return t.WriteTx.FinalizeImport(i, v)
}

var _ = It("T-018-01-02 pure in-memory authoring submit, drafts replace, batched NFC resolution, and PublishDraft default_page precedence and legacy reconciliation", Label("integration"), func() {
	strVal := func(s string) *string { return &s }

	By("authoring submit create: index.html wins over a-guide.html; absent/non-ordinary index.html falls back to first alphabetical HTML; HTML-free omits default_page")
	a1 := newAuthoringFixture()
	a1.write("a-guide.html", "<!doctype html><h1>Guide</h1>")
	a1.write("index.html", "<!doctype html><h1>Home</h1>")
	resp, err := a1.submit(keyUUID())
	Expect(err).NotTo(HaveOccurred())
	d1 := a1.saved(resp)
	Expect(d1.DefaultPage).To(Equal(strVal("index.html")))

	a2 := newAuthoringFixture()
	a2.write("00-first.html", "<!doctype html><h1>First</h1>")
	a2.write("INDEX.html", "<!doctype html><h1>Upper</h1>")
	a2.write("sub/index.html", "<!doctype html><h1>Nested</h1>")
	resp, err = a2.submit(keyUUID())
	Expect(err).NotTo(HaveOccurred())
	Expect(a2.saved(resp).DefaultPage).To(Equal(strVal("00-first.html")))

	a3 := newAuthoringFixture()
	a3.write("real.html", "<!doctype html><h1>Real</h1>")
	Expect(a3.fsys.Symlink("real.html", path.Join(a3.view.AbsolutePath, "index.html"))).To(Succeed())
	resp, err = a3.submit(keyUUID())
	Expect(err).NotTo(HaveOccurred())
	Expect(a3.saved(resp).DefaultPage).To(Equal(strVal("real.html")))

	a4 := newAuthoringFixture()
	a4.write("notes.txt", "plain text only")
	resp, err = a4.submit(keyUUID())
	Expect(err).NotTo(HaveOccurred())
	Expect(a4.saved(resp).DefaultPage).To(BeNil())

	By("drafts replace: valid author content.default_page honored and NFD->NFC resolves across >128 entries")
	fNFC := newFixture(GinkgoT())
	gNFC, _ := readyGeneration(fNFC, nil, nil)
	beforeNFC, err := fNFC.core.Draft(ctx, fNFC.token, gNFC.DraftID)
	Expect(err).NotTo(HaveOccurred())

	nfcPath := norm.NFC.String("z-café.html")
	nfdPath := norm.NFD.String("z-café.html")
	Expect(nfcPath).NotTo(Equal(nfdPath))

	largeEntries := make([]intStagedDraftEntry, 0, 137)
	for i := 0; i < 135; i++ {
		largeEntries = append(largeEntries, intStagedDraftEntry{
			Path: fmt.Sprintf("p%03d.txt", i),
			Kind: "file",
			Body: fmt.Sprintf("filler-%03d", i),
		})
	}
	largeEntries = append(largeEntries,
		intStagedDraftEntry{Path: "index.html", Kind: "file", Body: "<h1>Home</h1>"},
		intStagedDraftEntry{Path: nfcPath, Kind: "file", Body: "<h1>Cafe</h1>"},
	)
	upNFC := intDraftUploadEntries(fNFC, gNFC.DraftID, nil, largeEntries)
	opNFC := keyUUID()
	metaNFC, err := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"document":       map[string]any{"title": "Integration Batched NFC"},
		"content":        map[string]any{"default_page": nfdPath},
	})
	Expect(err).NotTo(HaveOccurred())
	refNFC := draftMetadata(fNFC, gNFC.DraftID, opNFC, string(metaNFC))
	_, err = fNFC.core.ReplaceDraft(ctx, fNFC.token, opNFC, gNFC.DraftID, beforeNFC.ETag, upNFC, refNFC)
	Expect(err).NotTo(HaveOccurred())

	afterNFC, err := fNFC.core.Draft(ctx, fNFC.token, gNFC.DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(afterNFC.DefaultPage).To(Equal(strVal(nfcPath)))

	_, err = fNFC.core.PublishDraft(ctx, fNFC.token, keyUUID(), gNFC.DraftID, afterNFC.ETag)
	Expect(err).NotTo(HaveOccurred())
	pubNFC, err := fNFC.core.Draft(ctx, fNFC.token, gNFC.DraftID)
	Expect(err).NotTo(HaveOccurred())
	verNFC, err := fNFC.store.Version(ctx, *pubNFC.PublishedVersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(verNFC.DefaultPage).To(Equal(strVal(nfcPath)))

	By("drafts replace: invalid/symlink/directory/nonexistent author content.default_page falls through and survives PublishDraft")
	for _, tc := range []struct {
		name     string
		authored string
		entries  []intStagedDraftEntry
		want     *string
	}{
		{
			name:     "nonexistent falls through to index.html",
			authored: "missing.html",
			entries: []intStagedDraftEntry{
				{Path: "a-guide.html", Kind: "file", Body: "<h1>Guide</h1>"},
				{Path: "index.html", Kind: "file", Body: "<h1>Home</h1>"},
			},
			want: strVal("index.html"),
		},
		{
			name:     "directory falls through to first alphabetical HTML",
			authored: "docs",
			entries: []intStagedDraftEntry{
				{Path: "docs", Kind: "directory"},
				{Path: "alpha.html", Kind: "file", Body: "<h1>Alpha</h1>"},
				{Path: "zeta.html", Kind: "file", Body: "<h1>Zeta</h1>"},
			},
			want: strVal("alpha.html"),
		},
		{
			name:     "symlink falls through to ordinary HTML",
			authored: "link.html",
			entries: []intStagedDraftEntry{
				{Path: "link.html", Kind: "symlink", LinkTarget: "real.html"},
				{Path: "real.html", Kind: "file", Body: "<h1>Real</h1>"},
			},
			want: strVal("real.html"),
		},
	} {
		fx := newFixture(GinkgoT())
		gx, _ := readyGeneration(fx, nil, nil)
		cur, err := fx.core.Draft(ctx, fx.token, gx.DraftID)
		Expect(err).NotTo(HaveOccurred(), tc.name)

		up := intDraftUploadEntries(fx, gx.DraftID, nil, tc.entries)
		rk := keyUUID()
		raw, err := json.Marshal(map[string]any{
			"schema_version": "1.0",
			"document":       map[string]any{"title": tc.name},
			"content":        map[string]any{"default_page": tc.authored},
		})
		Expect(err).NotTo(HaveOccurred(), tc.name)
		ref := draftMetadata(fx, gx.DraftID, rk, string(raw))
		_, err = fx.core.ReplaceDraft(ctx, fx.token, rk, gx.DraftID, cur.ETag, up, ref)
		Expect(err).NotTo(HaveOccurred(), tc.name)

		replaced, err := fx.core.Draft(ctx, fx.token, gx.DraftID)
		Expect(err).NotTo(HaveOccurred(), tc.name)
		Expect(replaced.DefaultPage).To(Equal(tc.want), tc.name)

		_, err = fx.core.PublishDraft(ctx, fx.token, keyUUID(), gx.DraftID, replaced.ETag)
		Expect(err).NotTo(HaveOccurred(), tc.name)
		pub, err := fx.core.Draft(ctx, fx.token, gx.DraftID)
		Expect(err).NotTo(HaveOccurred(), tc.name)
		ver, err := fx.store.Version(ctx, *pub.PublishedVersionID)
		Expect(err).NotTo(HaveOccurred(), tc.name)
		Expect(ver.DefaultPage).To(Equal(tc.want), tc.name)
	}

	By("PublishDraft reconciles legacy invalid Metadata/ManifestSHA with crash-safe metadata-request: pin without mutating stored draft")
	fLeg := newFixture(GinkgoT())
	gLeg, _ := readyGeneration(fLeg, nil, nil)
	beforeLeg, err := fLeg.core.Draft(ctx, fLeg.token, gLeg.DraftID)
	Expect(err).NotTo(HaveOccurred())

	upLeg := intDraftUploadEntries(fLeg, gLeg.DraftID, nil, []intStagedDraftEntry{
		{Path: "a-guide.html", Kind: "file", Body: "<h1>Guide</h1>"},
		{Path: "index.html", Kind: "file", Body: "<h1>Home</h1>"},
	})
	rkLeg := keyUUID()
	refLeg := draftMetadata(fLeg, gLeg.DraftID, rkLeg, `{"schema_version":"1.0","document":{"title":"Legacy Draft"},"content":{"default_page":"missing.html"}}`)
	_, err = fLeg.core.ReplaceDraft(ctx, fLeg.token, rkLeg, gLeg.DraftID, beforeLeg.ETag, upLeg, refLeg)
	Expect(err).NotTo(HaveOccurred())

	var legacyMeta []byte
	var legacyManifestSHA string
	Expect(fLeg.store.Write(ctx, func(tx app.WriteTx) error {
		d, err := tx.Draft(gLeg.DraftID)
		if err != nil {
			return err
		}
		var metaMap map[string]any
		Expect(json.Unmarshal(d.Metadata, &metaMap)).To(Succeed())
		metaMap["content"].(map[string]any)["default_page"] = "missing.html"
		legacyMeta, err = json.Marshal(metaMap)
		Expect(err).NotTo(HaveOccurred())
		d.Metadata = legacyMeta
		return tx.UpdateDraft(d, d.Revision)
	})).To(Succeed())
	_, err = fLeg.store.Put(ctx, bytes.NewReader(legacyMeta), func(tx app.WriteTx, o domain.Object) error {
		d, err := tx.Draft(gLeg.DraftID)
		if err != nil {
			return err
		}
		d.ManifestSHA = o.Hash
		legacyManifestSHA = o.Hash
		return tx.UpdateDraft(d, d.Revision)
	})
	Expect(err).NotTo(HaveOccurred())

	curLeg, err := fLeg.core.Draft(ctx, fLeg.token, gLeg.DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(curLeg.DefaultPage).To(Equal(strVal("missing.html")))

	obs := &intPinObserverStore{importerMemStore: fLeg.store, failNextCommit: errors.New("controlled publish retry")}
	obsCore := importer.New(obs, auth.New(obs), obs, staging.New())
	pubKey := keyUUID()
	_, err = obsCore.PublishDraft(ctx, fLeg.token, pubKey, gLeg.DraftID, curLeg.ETag)
	Expect(err).To(HaveOccurred())
	_, err = obsCore.PublishDraft(ctx, fLeg.token, pubKey, gLeg.DraftID, curLeg.ETag)
	Expect(err).NotTo(HaveOccurred())

	var manifestPins []domain.Pin
	for _, p := range obs.acquired {
		if p.Kind == "import" && strings.HasPrefix(p.ID, "metadata-request:") {
			manifestPins = append(manifestPins, p)
		}
	}
	Expect(manifestPins).To(HaveLen(2))
	Expect(manifestPins[0].ID).NotTo(Equal(manifestPins[1].ID))
	for _, p := range manifestPins {
		Expect(p.ID).To(HavePrefix("metadata-request:"))
		Expect(p.ID).NotTo(ContainSubstring(pubKey))
		Expect(obs.released).To(ContainElement(p.ID))
	}

	pubLeg, err := fLeg.core.Draft(ctx, fLeg.token, gLeg.DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(pubLeg.State).To(Equal("published"))
	Expect(pubLeg.PublishedVersionID).NotTo(BeNil())

	verLeg, err := fLeg.store.Version(ctx, *pubLeg.PublishedVersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(verLeg.DefaultPage).To(Equal(strVal("index.html")))
	Expect(verLeg.ManifestSHA).NotTo(Equal(legacyManifestSHA))

	var verMeta struct {
		Content struct {
			DefaultPage *string `json:"default_page"`
		} `json:"content"`
	}
	Expect(json.Unmarshal(verLeg.Metadata, &verMeta)).To(Succeed())
	Expect(verMeta.Content.DefaultPage).To(Equal(strVal("index.html")))

	var manifestObj domain.Object
	Expect(fLeg.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		manifestObj, err = tx.Object(verLeg.ManifestSHA)
		if err != nil {
			return err
		}
		storedDraft, err := tx.Draft(gLeg.DraftID)
		if err != nil {
			return err
		}
		Expect([]byte(storedDraft.Metadata)).To(Equal(legacyMeta))
		Expect(storedDraft.ManifestSHA).To(Equal(legacyManifestSHA))
		return nil
	})).To(Succeed())
	Expect(fLeg.store.Read(ctx, manifestObj, domain.Pin{Kind: "test", OwnerID: verLeg.ID}, func(r io.ReadSeeker) error {
		raw, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		var manifest struct {
			Content struct {
				DefaultPage *string `json:"default_page"`
			} `json:"content"`
		}
		Expect(json.Unmarshal(raw, &manifest)).To(Succeed())
		Expect(manifest.Content.DefaultPage).To(Equal(strVal("index.html")))
		return nil
	})).To(Succeed())
})
