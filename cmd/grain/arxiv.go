package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type arxivFeed struct {
	Entries []arxivEntry `xml:"entry"`
}

type arxivEntry struct {
	ID    string `xml:"id"`
	Title string `xml:"title"`
}

type fetchedPaper struct {
	ArxivID  string   `json:"arxiv_id"`
	Title    string   `json:"title"`
	TexFiles []string `json:"tex_files"`
	Status   string   `json:"status"`
}

type arxivFetchSummary struct {
	OK             bool           `json:"ok"`
	Query          string         `json:"query"`
	OutDir         string         `json:"out_dir"`
	PapersFound    int            `json:"papers_found"`
	PapersWithTex  int            `json:"papers_with_tex"`
	TotalTexFiles  int            `json:"total_tex_files"`
	TotalBytes     int64          `json:"total_bytes"`
	Papers         []fetchedPaper `json:"papers"`
	ExternalMemory bool           `json:"external_memory_promoted"`
}

func normalizeArxivQuery(query string) string {
	q := strings.TrimSpace(query)
	if q == "" {
		return "all:motzkin AND all:polynomial AND all:squares"
	}
	if !strings.Contains(q, ":") {
		return "all:" + q
	}
	return q
}

func doArxivGET(httpClient *http.Client, targetURL string) (*http.Response, error) {
	const maxAttempts = 3
	backoff := 3 * time.Second
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		req, err := http.NewRequest(http.MethodGet, targetURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "grain-cli/0015 (zero-dep Go arXiv Path-A fetcher)")
		resp, err := httpClient.Do(req)
		if err != nil {
			lastErr = err
			if attempt+1 < maxAttempts {
				time.Sleep(backoff)
				backoff *= 2
			}
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
			resp.Body.Close()
			lastErr = fmt.Errorf("arxiv rate limited (status %d)", resp.StatusCode)
			if attempt+1 < maxAttempts {
				wait := backoff
				if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
					var secs int
					if _, serr := fmt.Sscanf(ra, "%d", &secs); serr == nil && secs > 0 && secs <= 15 {
						wait = time.Duration(secs) * time.Second
					}
				}
				time.Sleep(wait)
				backoff *= 2
			}
			continue
		}
		return resp, nil
	}
	return nil, lastErr
}

func listCachedTexFiles(pdir string) ([]string, int64) {
	entries, err := os.ReadDir(pdir)
	if err != nil {
		return nil, 0
	}
	var files []string
	var totalBytes int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".tex") {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, e.Name())
			totalBytes += info.Size()
		}
	}
	return files, totalBytes
}

func dirHasCorpusFiles(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		switch ext {
		case ".tex", ".html", ".htm", ".xml", ".jats", ".pdf", ".md", ".txt":
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func fetchArxivCorpus(query string, maxResults int, outDir string) (*arxivFetchSummary, error) {
	if maxResults < 1 {
		maxResults = 1
	}
	if maxResults > 20 {
		maxResults = 20
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir %s: %w", outDir, err)
	}

	normQuery := normalizeArxivQuery(query)
	httpClient := &http.Client{Timeout: 25 * time.Second}
	apiURL := fmt.Sprintf(
		"https://export.arxiv.org/api/query?search_query=%s&max_results=%d",
		url.QueryEscape(normQuery),
		maxResults,
	)
	resp, err := doArxivGET(httpClient, apiURL)
	if err != nil {
		return nil, fmt.Errorf("arxiv api query: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("arxiv api status %d", resp.StatusCode)
	}
	xmlBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var feed arxivFeed
	if err := xml.Unmarshal(xmlBytes, &feed); err != nil {
		return nil, fmt.Errorf("parse atom xml: %w", err)
	}

	summary := &arxivFetchSummary{
		OK:             true,
		Query:          normQuery,
		OutDir:         outDir,
		PapersFound:    len(feed.Entries),
		ExternalMemory: false,
	}

	for idx, entry := range feed.Entries {
		idURL := strings.TrimSpace(entry.ID)
		parts := strings.Split(idURL, "/")
		arxivID := parts[len(parts)-1]
		title := strings.Join(strings.Fields(entry.Title), " ")
		safeID := strings.ReplaceAll(arxivID, "/", "_")

		fp := fetchedPaper{ArxivID: arxivID, Title: title}
		pdir := filepath.Join(outDir, safeID)
		if cached, cbytes := listCachedTexFiles(pdir); len(cached) > 0 {
			fp.TexFiles = cached
			fp.Status = "cached"
			summary.PapersWithTex++
			summary.TotalTexFiles += len(cached)
			summary.TotalBytes += cbytes
			summary.Papers = append(summary.Papers, fp)
			continue
		}

		eprintURL := fmt.Sprintf("https://arxiv.org/e-print/%s", arxivID)
		eresp, err := doArxivGET(httpClient, eprintURL)
		if err != nil {
			fp.Status = fmt.Sprintf("fetch_error: %v", err)
			summary.Papers = append(summary.Papers, fp)
			continue
		}
		blob, readErr := io.ReadAll(eresp.Body)
		eresp.Body.Close()
		if readErr != nil || eresp.StatusCode != http.StatusOK {
			fp.Status = fmt.Sprintf("http_%d", eresp.StatusCode)
			summary.Papers = append(summary.Papers, fp)
			continue
		}

		_ = os.MkdirAll(pdir, 0o755)
		extracted, bytesWritten := unpackTexFromBlob(blob, pdir, safeID)
		if len(extracted) > 0 {
			fp.TexFiles = extracted
			fp.Status = "ok"
			summary.PapersWithTex++
			summary.TotalTexFiles += len(extracted)
			summary.TotalBytes += bytesWritten
		} else {
			fp.Status = "pdf_only_skipped"
		}
		summary.Papers = append(summary.Papers, fp)

		if idx+1 < len(feed.Entries) {
			time.Sleep(3 * time.Second)
		}
	}

	return summary, nil
}

func unpackTexFromBlob(blob []byte, pdir string, safeID string) ([]string, int64) {
	var files []string
	var totalBytes int64

	// 1. Try gzip -> tar (most arXiv e-prints)
	if gz, err := gzip.NewReader(bytes.NewReader(blob)); err == nil {
		raw, rerr := io.ReadAll(gz)
		gz.Close()
		if rerr == nil {
			if f, b := unpackTarTex(raw, pdir); len(f) > 0 {
				return f, b
			}
			// Single gzipped .tex file
			if !bytes.HasPrefix(raw, []byte("%PDF")) && bytes.Contains(raw, []byte("\\")) {
				out := filepath.Join(pdir, safeID+".tex")
				if os.WriteFile(out, raw, 0o644) == nil {
					return []string{filepath.Base(out)}, int64(len(raw))
				}
			}
		}
	}

	// 2. Try uncompressed tar
	if f, b := unpackTarTex(blob, pdir); len(f) > 0 {
		return f, b
	}

	// 3. Plain .tex (skip PDF)
	if !bytes.HasPrefix(blob, []byte("%PDF")) && bytes.Contains(blob, []byte("\\begin{")) {
		out := filepath.Join(pdir, safeID+".tex")
		if os.WriteFile(out, blob, 0o644) == nil {
			files = append(files, filepath.Base(out))
			totalBytes += int64(len(blob))
		}
	}
	return files, totalBytes
}

func unpackTarTex(raw []byte, pdir string) ([]string, int64) {
	tr := tar.NewReader(bytes.NewReader(raw))
	var files []string
	var totalBytes int64
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if hdr.Typeflag != tar.TypeReg || !strings.HasSuffix(hdr.Name, ".tex") {
			continue
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			continue
		}
		base := filepath.Base(hdr.Name)
		out := filepath.Join(pdir, base)
		if os.WriteFile(out, data, 0o644) == nil {
			files = append(files, base)
			totalBytes += int64(len(data))
		}
	}
	return files, totalBytes
}

func handleArxiv(subArgs []string, sock, tcpAddr, graindBin string, useSocket, pretty bool) error {
	if len(subArgs) == 0 {
		return fmt.Errorf("usage: grain arxiv <fetch|verify> --query '<q>' [--max 3] [--out|--dir <dir>] [--skip-fetch]")
	}
	sub := subArgs[0]
	fs := flag.NewFlagSet("arxiv "+sub, flag.ContinueOnError)
	query := fs.String("query", "all:motzkin AND all:polynomial AND all:squares", "arXiv API search query")
	maxResults := fs.Int("max", 3, "max papers to fetch [1..20]")
	defaultOut := filepath.Join(os.TempDir(), "grain_arxiv_corpus")
	outDir := fs.String("out", defaultOut, "output directory for .tex files")
	dirAlias := fs.String("dir", "", "alias for --out (corpus directory)")
	skipFetch := fs.Bool("skip-fetch", false, "skip arXiv network fetch and verify existing files in --out/--dir")
	if err := fs.Parse(subArgs[1:]); err != nil {
		return err
	}
	targetDir := *outDir
	if strings.TrimSpace(*dirAlias) != "" {
		targetDir = *dirAlias
	}

	switch sub {
	case "fetch":
		summary, err := fetchArxivCorpus(*query, *maxResults, targetDir)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)

	case "verify":
		var summary *arxivFetchSummary
		var fetchWarning string
		if !*skipFetch {
			var err error
			summary, err = fetchArxivCorpus(*query, *maxResults, targetDir)
			if err != nil {
				if dirHasCorpusFiles(targetDir) {
					fetchWarning = err.Error()
					summary = &arxivFetchSummary{
						OK:             true,
						Query:          normalizeArxivQuery(*query),
						OutDir:         targetDir,
						ExternalMemory: false,
					}
				} else {
					return err
				}
			}
		} else {
			summary = &arxivFetchSummary{
				OK:             true,
				Query:          normalizeArxivQuery(*query),
				OutDir:         targetDir,
				ExternalMemory: false,
			}
		}
		client, err := connect(sock, tcpAddr, graindBin, useSocket)
		if err != nil {
			return err
		}
		defer client.Close()

		auditRaw, err := client.CallRaw("core.audit_corpus_dir", map[string]any{"dir": targetDir})
		if err != nil {
			return err
		}
		verifyRaw, err := client.CallRaw("core.rsi_paper_verify", map[string]any{"dir": targetDir})
		if err != nil {
			return err
		}

		combined := map[string]any{
			"ok":                       true,
			"dir":                      targetDir,
			"fetch":                    summary,
			"corpus_audit":             json.RawMessage(auditRaw),
			"paper_verify":             json.RawMessage(verifyRaw),
			"external_memory_promoted": false,
		}
		if fetchWarning != "" {
			combined["fetch_warning"] = fetchWarning
		}
		raw, err := json.Marshal(combined)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)

	default:
		return fmt.Errorf("unknown arxiv subcommand %q (want fetch|verify)", sub)
	}
}
