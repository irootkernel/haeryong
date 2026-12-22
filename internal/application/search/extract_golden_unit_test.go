package search

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/domain"
)

type memSpool struct {
	buf bytes.Buffer
}

func (s *memSpool) Write(p []byte) (int, error) { return s.buf.Write(p) }
func (s *memSpool) ReadAt(p []byte, off int64) (int, error) {
	b := s.buf.Bytes()
	if off < 0 || off >= int64(len(b)) {
		return 0, io.EOF
	}
	n := copy(p, b[off:])
	if int64(n) < int64(len(p)) {
		return n, io.EOF
	}
	return n, nil
}

// Golden output digest replaces brittle raw .go source-file SHA-256 pinning:
// comments, formatting, and internal refactors pass unless extracted behavior or
// domain.SearchExtractorRevision changes.
var _ = It("RF07-REV pins deterministic search.Extract, Normalize, alias, element_stack, and IsHTMLPath output digest to SearchExtractorRevision", Label("unit"), func() {
	const corpusHTML = `<!doctype html>
<html lang="ko"><head>
<meta charset="utf-8">
<title>  Golden   Search  Fixture  </title>
<meta name="keywords" content="alpha, beta">
<script>window.secret = "ignored";</script>
<style>.hidden { display: none; }</style>
</head><body>
<template><p id="tmpl">suppressed template</p></template>
<main data-haeryong-region="overview" id="overview">
  <h1 id="heading-1">Selective Retry Overview</h1>
  <p id="p-implicit-1">First paragraph closed implicitly
  <p id="p-implicit-2">Second paragraph closed by block<div>block inside</div>
  <ul><li id="li-1">item one<li id="li-2">item two</ul>
  <table><tr><td id="td-1">one<td id="td-2">two<tr><td id="td-3">three</table>
  <p id="p-ruby"><ruby>漢<rt id="rt-1">かん<rp>(</rp></ruby></p>
  <p>Successful roles remain completed; only failed roles are queued again. 한글 결과 확인.</p>
  <section data-haeryong-region="details" aria-labelledby="heading-1">
    <p>Detailed anchor text with   collapsed   whitespace.</p>
  </section>
  <div id="dup">first duplicate</div>
  <div id="dup">second duplicate</div>
</main>
</body></html>`

	var spool memSpool
	type fragmentRecord struct {
		AnchorID     string `json:"anchor_id"`
		AnchorLabel  string `json:"anchor_label"`
		Ordinal      int    `json:"ordinal"`
		Text         string `json:"text"`
		DisplayStart int64  `json:"display_start"`
		DisplayEnd   int64  `json:"display_end"`
	}
	var fragments []fragmentRecord
	extraction, err := Extract(context.Background(), strings.NewReader(corpusHTML), "pages/golden.html", &spool, func(f Fragment) error {
		fragments = append(fragments, fragmentRecord{
			AnchorID:     f.AnchorID,
			AnchorLabel:  f.AnchorLabel,
			Ordinal:      f.Chunk.Ordinal,
			Text:         f.Chunk.Text,
			DisplayStart: f.DisplayStart,
			DisplayEnd:   f.DisplayEnd,
		})
		return nil
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(extraction.Complete).To(BeTrue())

	normalized := []string{
		Normalize("  Hello\t\nWORLD  "),
		Normalize("e\u0301clair  Straße"),
		Normalize("한글   결과"),
	}
	aliases := [][]string{
		GenerateIdentifierAliases("HTTPServer2Handler"),
		GenerateIdentifierAliases("draft_id/post-v2API"),
		GenerateIdentifierAliases("getURLByID"),
	}
	htmlPaths := make(map[string]bool)
	for _, p := range []string{"index.html", "UPPER.HTML", "page.htm", "doc.xhtml", "icon.svg", "notes.md", "", "dir/file"} {
		htmlPaths[p] = domain.IsHTMLPath(p)
	}

	payload := struct {
		SearchExtractorRevision int64            `json:"search_extractor_revision"`
		HTMLPaths               map[string]bool  `json:"html_paths"`
		Normalized              []string         `json:"normalized"`
		Aliases                 [][]string       `json:"aliases"`
		Extraction              Extraction       `json:"extraction"`
		Fragments               []fragmentRecord `json:"fragments"`
	}{
		SearchExtractorRevision: domain.SearchExtractorRevision,
		HTMLPaths:               htmlPaths,
		Normalized:              normalized,
		Aliases:                 aliases,
		Extraction:              extraction,
		Fragments:               fragments,
	}
	encoded, err := json.Marshal(payload)
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(encoded)
	Expect(domain.SearchExtractorRevision).To(Equal(int64(2)))
	got := hex.EncodeToString(sum[:])
	// Bump domain.SearchExtractorRevision if intentional extraction changes update this digest.
	Expect(got).To(Equal("de2ae9680151a9a3ff6290c58f529067f8dda1fc2afbb6cb3e22d4d5369ef541"), "got=%s", got)
})
