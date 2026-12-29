package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeArxivQueryAndCorpusCache(t *testing.T) {
	if got := normalizeArxivQuery("motzkin polynomial"); got != "all:motzkin polynomial" {
		t.Fatalf("expected all: prefix, got %q", got)
	}
	if got := normalizeArxivQuery("ti:motzkin AND all:squares"); got != "ti:motzkin AND all:squares" {
		t.Fatalf("expected explicit field query unchanged, got %q", got)
	}

	dir := t.TempDir()
	if dirHasCorpusFiles(dir) {
		t.Fatalf("empty dir should not report corpus files")
	}
	pdir := filepath.Join(dir, "2612.0001")
	if err := os.MkdirAll(pdir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pdir, "main.tex"), []byte("$$E = m c^2$$"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !dirHasCorpusFiles(dir) {
		t.Fatalf("expected dirHasCorpusFiles to detect .tex file")
	}
	files, bytes := listCachedTexFiles(pdir)
	if len(files) != 1 || bytes == 0 {
		t.Fatalf("expected 1 cached tex file, got %v (%d bytes)", files, bytes)
	}
}

func TestFetchFullTextCorpusDownloadsHTMLXMLAndPDF(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html/2612.0001":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write([]byte(`<html><body><math><mi>K</mi><mo>=</mo><mi>m</mi></math></body></html>`))
		case "/PMC123/fullTextXML":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<article><body><tex-math>$$E = m * c^2$$</tex-math></body></article>`))
		case "/paper.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			_, _ = w.Write([]byte("%PDF-1.4\n1 0 obj\nstream\nBT (LAW: f = m * a) Tj ET\nendstream\n%%EOF"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	rep := &PaperSearchReport{
		Query:  "energy",
		Source: "all",
		Papers: []PaperRecord{
			{Source: "arxiv", ID: "2612.0001", Title: "Ar5iv Paper", OAURL: srv.URL + "/html/2612.0001"},
			{Source: "epmc", ID: "PMC123", Title: "EPMC Paper", OAURL: srv.URL + "/PMC123/fullTextXML"},
			{Source: "openalex", ID: "W999", Title: "OA PDF Paper", OAURL: srv.URL + "/paper.pdf"},
		},
	}

	outDir := t.TempDir()
	got := fetchFullTextCorpus(rep, outDir, 8)
	if got != 3 || rep.FullTextFetched != 3 {
		t.Fatalf("expected 3 full-text docs fetched, got %d (report=%d)", got, rep.FullTextFetched)
	}
	for _, name := range []string{"01_arxiv_2612_0001.html", "02_epmc_PMC123.xml", "03_openalex_W999.pdf"} {
		if _, err := os.Stat(filepath.Join(outDir, name)); err != nil {
			t.Fatalf("expected downloaded file %s: %v", name, err)
		}
	}
}

func TestPatchObstructionMemoryRoundTrip(t *testing.T) {
	memFile := filepath.Join(t.TempDir(), "obstructions.json")
	scope := "/repo@abc123"
	if got := loadPatchObstructions(memFile, scope); len(got) != 0 {
		t.Fatalf("expected empty obstructions initially, got %v", got)
	}
	savePatchObstruction(memFile, scope, "src/lib.rs::bad_kernel", "WorktreeTestsFailed")
	got := loadPatchObstructions(memFile, scope)
	if len(got) != 1 || got[0] != "src/lib.rs::bad_kernel" {
		t.Fatalf("unexpected obstructions after save: %v", got)
	}
	// Different HEAD SHA has clean scope
	if other := loadPatchObstructions(memFile, "/repo@def456"); len(other) != 0 {
		t.Fatalf("expected clean scope on new HEAD, got %v", other)
	}
}
