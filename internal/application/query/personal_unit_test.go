package query_test

import (
	"encoding/json"
	"errors"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func strPtr(v string) *string { return &v }

var _ = It("TestPersonalResourcesIndependentValidatorsAndCanonicalPages", Label("unit"), func() {
	t := GinkgoT()
	f := newFixture(t)

	// Create the three families; validators stay fully distinct.
	pref, e := f.put(t, query.ReaderPreference, "", query.PersonalView{}, true, `{"default_page":"hello.html"}`)
	Expect(e).NotTo(HaveOccurred())
	pointer, e := f.put(t, query.ReadingPosition, "", query.PersonalView{}, true, `{"page_path":"pages/nested.html","page_query":"step=2","page_fragment":"f","opened":true}`)
	Expect(e).NotTo(HaveOccurred())
	pageA, e := f.put(t, query.PagePosition, "hello.html", query.PersonalView{}, true, `{"page_query":"step=2","page_fragment":"f","position":{"top":120}}`)
	Expect(e).NotTo(HaveOccurred())
	pageB, e := f.put(t, query.PagePosition, "pages/nested.html", query.PersonalView{}, true, `{"page_query":"","page_fragment":"","position":{"top":0}}`)
	Expect(e).NotTo(HaveOccurred())
	Expect(pageA.Revision).NotTo(BeNil())
	Expect(pageB.Revision).NotTo(BeNil())
	Expect(*pageA.Revision).To(Equal(*pageB.Revision))

	// Same revision across pages still cannot cross-validate.
	_, e = f.put(t, query.PagePosition, "pages/nested.html", pageA, false, `{"page_query":"","page_fragment":"","position":{"top":5}}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue(), func() string { return fmt.Sprint("page A etag validated page B: ", e) })
	_, e = f.put(t, query.ReadingPosition, "", pageA, false, `{"page_path":null,"page_query":"","page_fragment":"","opened":true}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue(), func() string { return fmt.Sprint("page etag validated pointer: ", e) })
	_, e = f.put(t, query.ReaderPreference, "", pointer, false, `{"default_page":null}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue(), func() string { return fmt.Sprint("pointer etag validated preference: ", e) })

	// Alias and NFC-equivalent spellings address the SAME canonical resource.
	_, e = f.put(t, query.PagePosition, "alias.html", query.PersonalView{}, true, `{"page_query":"a=1","page_fragment":"","position":{"top":9}}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue(), func() string { return fmt.Sprint("alias create on existing canonical resource: ", e) })
	viaNFD, e := f.put(t, query.PagePosition, "cafe\u0301.html", query.PersonalView{}, true, `{"page_query":"u=1","page_fragment":"","position":{"top":7}}`)
	Expect(e).NotTo(HaveOccurred())
	viaNFC, e := f.queries.PersonalGet(ctx, f.token, f.version, query.PagePosition, "café.html")
	Expect(e).NotTo(HaveOccurred())
	Expect(viaNFC.Exists).To(BeTrue())
	Expect(viaNFC.ETag).NotTo(BeNil())
	Expect(viaNFD.ETag).NotTo(BeNil())
	Expect(*viaNFC.ETag).To(Equal(*viaNFD.ETag))

	// Update with the exact opaque validator; stale and create-on-exist fail.
	updated, e := f.put(t, query.PagePosition, "hello.html", pageA, false, `{"page_query":"step=3","page_fragment":"f","position":{"top":240}}`)
	Expect(e).NotTo(HaveOccurred())
	Expect(*updated.Revision).To(BeNumerically(">", *pageA.Revision))
	_, e = f.put(t, query.PagePosition, "hello.html", pageA, false, `{"page_query":"x","page_fragment":"","position":{}}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue())
	_, e = f.put(t, query.ReaderPreference, "", query.PersonalView{}, true, `{"default_page":null}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue())
	_, e = f.put(t, query.ReadingPosition, "", query.PersonalView{ETag: strPtr("")}, false, `{"page_path":null,"page_query":"","page_fragment":"","opened":false}`)
	Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue())

	// Typed control bodies reject null booleans, wrong shapes and duplicates.
	_, e = f.put(t, query.ReadingPosition, "", query.PersonalView{}, true, `{"page_path":null,"page_query":"","page_fragment":"","opened":null}`)
	var invalid *query.Error
	Expect(errors.As(e, &invalid) && invalid.Reason == "invalid_body").To(BeTrue())
	_, e = f.put(t, query.PagePosition, "hello.html", query.PersonalView{}, true, `{"page_query":"","page_fragment":"","position":[1]}`)
	Expect(errors.As(e, &invalid)).To(BeTrue())
	_, e = f.put(t, query.ReaderPreference, "", query.PersonalView{}, true, `{"default_page":"missing.html"}`)
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
	_, e = f.put(t, query.PagePosition, "assets/app.js", query.PersonalView{}, true, `{"page_query":"","page_fragment":"","position":{}}`)
	var missing *query.Missing
	Expect(errors.Is(e, domain.ErrNotFound) || errors.As(e, &missing)).To(BeTrue())

	// Absent GET returns the create-precondition shape; unknown versions 404.
	_, e = f.queries.PersonalGet(ctx, f.token, key(t), query.ReaderPreference, "")
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())

	// Replay keeps one receipt per exact intent; changed intent conflicts.
	operation := key(t)
	first, e := f.queries.PersonalPut(ctx, f.token, operation, f.version, query.ReaderPreference, "", *pref.ETag, false, []byte(`{"default_page":"pages/nested.html"}`))
	Expect(e).NotTo(HaveOccurred())
	replay, e := f.queries.PersonalPut(ctx, f.token, operation, f.version, query.ReaderPreference, "", *pref.ETag, false, []byte(`{"default_page":"pages/nested.html"}`))
	Expect(e).NotTo(HaveOccurred())
	Expect(string(replay.Body)).To(Equal(string(first.Body)))
	_, e = f.queries.PersonalPut(ctx, f.token, operation, f.version, query.ReaderPreference, "", *pref.ETag, false, []byte(`{"default_page":"hello.html"}`))
	Expect(errors.Is(e, domain.ErrConflict)).To(BeTrue())

	// Trash blocks writes with an explicit lifecycle transition.
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.TestTrashDocument(f.document) })).To(Succeed())
	_, e = f.put(t, query.ReadingPosition, "", query.PersonalView{}, true, `{"page_path":null,"page_query":"","page_fragment":"","opened":true}`)
	var lifecycle *query.Transition
	Expect(errors.As(e, &lifecycle) && lifecycle.Lifecycle == "trash").To(BeTrue())

	// A saved PUT request must not exempt later GETs or replays from current document visibility.
	_, e = f.queries.PersonalGet(ctx, f.token, f.version, query.ReaderPreference, "")
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
	_, e = f.auth.Operation(ctx, f.token, operation)
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
	_, e = f.queries.PersonalPut(ctx, f.token, operation, f.version, query.ReaderPreference, "", *pref.ETag, false, []byte(`{"default_page":"pages/nested.html"}`))
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
})

var _ = It("TestPersonalAbsentWireDefaultsAndPointerLink", Label("unit"), func() {
	t := GinkgoT()
	f := newFixture(t)

	view, e := f.queries.PersonalGet(ctx, f.token, f.version, query.ReaderPreference, "")
	Expect(e).NotTo(HaveOccurred())
	encoded, _ := json.Marshal(view)
	Expect(string(encoded)).To(MatchRegexp(`"exists":false`))
	Expect(string(encoded)).To(ContainSubstring(`"default_page":null`))
	Expect(string(encoded)).To(ContainSubstring(`"revision":null`))
	Expect(string(encoded)).To(ContainSubstring(`"etag":null`))
	Expect(string(encoded)).To(ContainSubstring(`"required_precondition":"if_none_match_star"`))

	pointer, e := f.queries.PersonalGet(ctx, f.token, f.version, query.ReadingPosition, "")
	Expect(e).NotTo(HaveOccurred())
	pointerJSON, _ := json.Marshal(pointer)
	Expect(string(pointerJSON)).To(ContainSubstring(`"page_path":null,"page_query":"","page_fragment":"","opened":false,"first_opened_at":null,"last_opened_at":null`))
	Expect(string(pointerJSON)).To(ContainSubstring(`"page_position_url":null`))

	// A page-bound pointer carries the once-encoded canonical page link.
	created, e := f.put(t, query.ReadingPosition, "", query.PersonalView{}, true, `{"page_path":"pages/nested.html","page_query":"s=1","page_fragment":"f","opened":true}`)
	Expect(e).NotTo(HaveOccurred())
	createdJSON, _ := json.Marshal(created)
	Expect(string(createdJSON)).To(ContainSubstring(`"page_position_url":"/api/v1/versions/` + f.version + `/page-position?page=pages%2Fnested.html"`))

	fresh, e := f.queries.PersonalGet(ctx, f.token, f.version, query.ReadingPosition, "")
	Expect(e).NotTo(HaveOccurred())
	freshJSON, _ := json.Marshal(fresh)
	Expect(string(freshJSON)).To(ContainSubstring(`"page_position_url":"/api/v1/versions/` + f.version + `/page-position?page=pages%2Fnested.html"`))

	// Whole-version updates keep the explicit null link, never an omitted key.
	whole, e := f.put(t, query.ReadingPosition, "", created, false, `{"page_path":null,"page_query":"","page_fragment":"","opened":true}`)
	Expect(e).NotTo(HaveOccurred())
	wholeJSON, _ := json.Marshal(whole)
	Expect(string(wholeJSON)).To(ContainSubstring(`"page_position_url":null`))
})

var _ = It("TestPersonalStoredDefaultsRoundTripWithRealValidators", Label("unit"), func() {
	t := GinkgoT()
	f := newFixture(t)

	prefDefault := `{"default_page":null}`
	storedPref, e := f.put(t, query.ReaderPreference, "", query.PersonalView{}, true, prefDefault)
	Expect(e).NotTo(HaveOccurred())
	Expect(storedPref.Exists).To(BeTrue())
	Expect(storedPref.Revision).NotTo(BeNil())
	Expect(*storedPref.Revision).To(BeNumerically(">=", 1))
	Expect(storedPref.ETag).NotTo(BeNil())
	Expect(*storedPref.ETag).NotTo(BeEmpty())
	Expect(storedPref.RequiredPrecondition).To(BeEmpty())
	Expect(storedPref.PagePositionURL).To(BeNil())
	again, e := f.put(t, query.ReaderPreference, "", storedPref, false, prefDefault)
	Expect(e).NotTo(HaveOccurred())
	Expect(*again.Revision).To(BeNumerically(">", *storedPref.Revision))

	pointerDefault := `{"page_path":null,"page_query":"","page_fragment":"","opened":false}`
	storedPointer, e := f.put(t, query.ReadingPosition, "", query.PersonalView{}, true, pointerDefault)
	Expect(e).NotTo(HaveOccurred())
	Expect(storedPointer.Exists).To(BeTrue())
	Expect(storedPointer.Revision).NotTo(BeNil())
	Expect(storedPointer.ETag).NotTo(BeNil())
	Expect(*storedPointer.ETag).NotTo(BeEmpty())
	Expect(storedPointer.RequiredPrecondition).To(BeEmpty())
	Expect(storedPointer.PagePositionURL).To(BeNil())

	pageDefault := `{"page_query":"","page_fragment":"","position":{}}`
	storedPage, e := f.put(t, query.PagePosition, "hello.html", query.PersonalView{}, true, pageDefault)
	Expect(e).NotTo(HaveOccurred())
	Expect(storedPage.Exists).To(BeTrue())
	Expect(storedPage.Revision).NotTo(BeNil())
	Expect(storedPage.ETag).NotTo(BeNil())
	Expect(*storedPage.ETag).NotTo(BeEmpty())
	Expect(storedPage.RequiredPrecondition).To(BeEmpty())
	Expect(storedPage.PagePositionURL).To(BeNil())

	gotPref, e := f.queries.PersonalGet(ctx, f.token, f.version, query.ReaderPreference, "")
	Expect(e).NotTo(HaveOccurred())
	Expect(gotPref.Exists).To(BeTrue())
	Expect(*gotPref.Revision).To(Equal(*again.Revision))
	Expect(*gotPref.ETag).To(Equal(*again.ETag))
	Expect(gotPref.RequiredPrecondition).To(BeEmpty())
	Expect(gotPref.PagePositionURL).To(BeNil())
	Expect(string(gotPref.Value)).To(Equal(`{"default_page":null}`))

	gotPointer, e := f.queries.PersonalGet(ctx, f.token, f.version, query.ReadingPosition, "")
	Expect(e).NotTo(HaveOccurred())
	Expect(gotPointer.Exists).To(BeTrue())
	Expect(*gotPointer.Revision).To(Equal(*storedPointer.Revision))
	Expect(*gotPointer.ETag).To(Equal(*storedPointer.ETag))
	Expect(gotPointer.RequiredPrecondition).To(BeEmpty())
	Expect(gotPointer.PagePositionURL).To(BeNil())
	Expect(string(gotPointer.Value)).To(Equal(string(storedPointer.Value)))

	gotPage, e := f.queries.PersonalGet(ctx, f.token, f.version, query.PagePosition, "hello.html")
	Expect(e).NotTo(HaveOccurred())
	Expect(gotPage.Exists).To(BeTrue())
	Expect(*gotPage.Revision).To(Equal(*storedPage.Revision))
	Expect(*gotPage.ETag).To(Equal(*storedPage.ETag))
	Expect(gotPage.RequiredPrecondition).To(BeEmpty())
	Expect(gotPage.PagePositionURL).To(BeNil())
	Expect(string(gotPage.Value)).To(Equal(string(storedPage.Value)))

	withPage, e := f.put(t, query.ReadingPosition, "", storedPointer, false, `{"page_path":"hello.html","page_query":"","page_fragment":"","opened":true}`)
	Expect(e).NotTo(HaveOccurred())
	Expect(withPage.PagePositionURL).NotTo(BeNil())
	Expect(*withPage.PagePositionURL).NotTo(BeEmpty())

	gotWithPage, e := f.queries.PersonalGet(ctx, f.token, f.version, query.ReadingPosition, "")
	Expect(e).NotTo(HaveOccurred())
	Expect(gotWithPage.Exists).To(BeTrue())
	Expect(*gotWithPage.Revision).To(Equal(*withPage.Revision))
	Expect(*gotWithPage.ETag).To(Equal(*withPage.ETag))
	Expect(gotWithPage.PagePositionURL).NotTo(BeNil())
	Expect(*gotWithPage.PagePositionURL).To(ContainSubstring("/page-position?page="))
	Expect(string(gotWithPage.Value)).To(Equal(string(withPage.Value)))
})
