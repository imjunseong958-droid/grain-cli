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
	Query          string         `json:"query"`
	OutDir         string         `json:"out_dir"`
	PapersFound    int            `json:"papers_found"`
	PapersWithTex  int            `json:"papers_with_tex"`
	TotalTexFiles  int            `json:"total_tex_files"`
	TotalBytes     int64          `json:"total_bytes"`
	Papers         []fetchedPaper `json:"papers"`
	ExternalMemory bool           `json:"external_memory_promoted"`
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

	httpClient := &http.Client{Timeout: 25 * time.Second}
	apiURL := fmt.Sprintf(
		"https://export.arxiv.org/api/query?search_query=%s&max_results=%d",
		url.QueryEscape(query),
		maxResults,
	)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "grain-cli/0015 (zero-dep Go arXiv Path-A fetcher)")
	resp, err := httpClient.Do(req)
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
		Query:          query,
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
		eprintURL := fmt.Sprintf("https://arxiv.org/e-print/%s", arxivID)
		ereq, err := http.NewRequest(http.MethodGet, eprintURL, nil)
		if err != nil {
			fp.Status = "request_error"
			summary.Papers = append(summary.Papers, fp)
			continue
		}
		ereq.Header.Set("User-Agent", "grain-cli/0015 (zero-dep Go arXiv Path-A fetcher)")
		eresp, err := httpClient.Do(ereq)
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

		pdir := filepath.Join(outDir, safeID)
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
			time.Sleep(1500 * time.Millisecond)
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
		return fmt.Errorf("usage: grain arxiv <fetch|verify> --query '<q>' [--max 3] [--out <dir>]")
	}
	sub := subArgs[0]
	fs := flag.NewFlagSet("arxiv "+sub, flag.ContinueOnError)
	query := fs.String("query", "all:motzkin AND all:polynomial AND all:squares", "arXiv API search query")
	maxResults := fs.Int("max", 3, "max papers to fetch [1..20]")
	outDir := fs.String("out", filepath.Join(os.TempDir(), "grain_arxiv_corpus"), "output directory for .tex files")
	if err := fs.Parse(subArgs[1:]); err != nil {
		return err
	}

	switch sub {
	case "fetch":
		summary, err := fetchArxivCorpus(*query, *maxResults, *outDir)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)

	case "verify":
		summary, err := fetchArxivCorpus(*query, *maxResults, *outDir)
		if err != nil {
			return err
		}
		client, err := connect(sock, tcpAddr, graindBin, useSocket)
		if err != nil {
			return err
		}
		defer client.Close()

		auditRaw, err := client.CallRaw("core.audit_corpus_dir", map[string]any{"dir": *outDir})
		if err != nil {
			return err
		}
		verifyRaw, err := client.CallRaw("core.rsi_paper_verify", map[string]any{"dir": *outDir})
		if err != nil {
			return err
		}

		combined := map[string]any{
			"fetch":        summary,
			"corpus_audit": json.RawMessage(auditRaw),
			"paper_verify": json.RawMessage(verifyRaw),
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
