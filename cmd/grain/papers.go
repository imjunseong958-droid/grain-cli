package main

import (
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

// PaperRecord is a normalized academic paper record returned across free open literature APIs.
type PaperRecord struct {
	Source   string   `json:"source"`
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Authors  []string `json:"authors,omitempty"`
	Year     int      `json:"year,omitempty"`
	URL      string   `json:"url,omitempty"`
	OAURL    string   `json:"oa_url,omitempty"`
	Abstract string   `json:"abstract,omitempty"`
}

// PaperSearchReport summarizes a multi-source open literature search or fetch.
type PaperSearchReport struct {
	Query                  string        `json:"query"`
	Source                 string        `json:"source"`
	TotalFound             int           `json:"total_found"`
	Papers                 []PaperRecord `json:"papers"`
	SourceErrors           []string      `json:"source_errors,omitempty"`
	OutDir                 string        `json:"out_dir,omitempty"`
	FilesWritten           int           `json:"files_written,omitempty"`
	FullTextFetched        int           `json:"full_text_fetched,omitempty"`
	ExternalMemoryPromoted bool          `json:"external_memory_promoted"`
}

type arxivSearchFeed struct {
	Entries []struct {
		ID      string `xml:"id"`
		Title   string `xml:"title"`
		Summary string `xml:"summary"`
		Updated string `xml:"updated"`
		Authors []struct {
			Name string `xml:"name"`
		} `xml:"author"`
	} `xml:"entry"`
}

type openAlexResponse struct {
	Results []struct {
		ID              string `json:"id"`
		Title           string `json:"title"`
		PublicationYear int    `json:"publication_year"`
		DOI             string `json:"doi"`
		PrimaryLocation struct {
			LandingPageURL string `json:"landing_page_url"`
			PDFURL         string `json:"pdf_url"`
		} `json:"primary_location"`
		OpenAccess struct {
			OAURL string `json:"oa_url"`
		} `json:"open_access"`
		Authorships []struct {
			Author struct {
				DisplayName string `json:"display_name"`
			} `json:"author"`
		} `json:"authorships"`
		AbstractInvertedIndex map[string][]int `json:"abstract_inverted_index"`
	} `json:"results"`
}

type epmcResponse struct {
	ResultList struct {
		Result []struct {
			ID           string `json:"id"`
			PMID         string `json:"pmid"`
			PMCID        string `json:"pmcid"`
			DOI          string `json:"doi"`
			Title        string `json:"title"`
			AuthorString string `json:"authorString"`
			PubYear      string `json:"pubYear"`
			AbstractText string `json:"abstractText"`
		} `json:"result"`
	} `json:"resultList"`
}

type s2Response struct {
	Data []struct {
		PaperID       string `json:"paperId"`
		Title         string `json:"title"`
		Year          int    `json:"year"`
		URL           string `json:"url"`
		Abstract      string `json:"abstract"`
		OpenAccessPDF *struct {
			URL string `json:"url"`
		} `json:"openAccessPdf"`
		Authors []struct {
			Name string `json:"name"`
		} `json:"authors"`
	} `json:"data"`
}

func decodeOpenAlexAbstract(idx map[string][]int) string {
	if len(idx) == 0 {
		return ""
	}
	type pair struct {
		pos  int
		word string
	}
	var pairs []pair
	for w, positions := range idx {
		for _, p := range positions {
			pairs = append(pairs, pair{pos: p, word: w})
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].pos < pairs[j].pos })
	words := make([]string, 0, len(pairs))
	for _, p := range pairs {
		words = append(words, p.word)
	}
	return strings.Join(words, " ")
}

func searchArxivPapers(client *http.Client, query string, maxResults int) ([]PaperRecord, error) {
	apiURL := fmt.Sprintf(
		"https://export.arxiv.org/api/query?search_query=all:%s&max_results=%d",
		url.QueryEscape(query),
		maxResults,
	)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", rpc.CLIVersionSerial+" (zero-dep Go literature client)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("arxiv status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	var feed arxivSearchFeed
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, err
	}
	out := make([]PaperRecord, 0, len(feed.Entries))
	for _, e := range feed.Entries {
		idURL := strings.TrimSpace(e.ID)
		parts := strings.Split(idURL, "/")
		arxivID := parts[len(parts)-1]
		authors := make([]string, 0, len(e.Authors))
		for _, a := range e.Authors {
			if name := strings.TrimSpace(a.Name); name != "" {
				authors = append(authors, name)
			}
		}
		year := 0
		if len(e.Updated) >= 4 {
			_, _ = fmt.Sscanf(e.Updated[:4], "%d", &year)
		}
		out = append(out, PaperRecord{
			Source:   "arxiv",
			ID:       arxivID,
			Title:    strings.Join(strings.Fields(e.Title), " "),
			Authors:  authors,
			Year:     year,
			URL:      idURL,
			OAURL:    "https://ar5iv.labs.arxiv.org/html/" + arxivID,
			Abstract: strings.Join(strings.Fields(e.Summary), " "),
		})
	}
	return out, nil
}

func searchOpenAlexPapers(client *http.Client, query string, maxResults int) ([]PaperRecord, error) {
	apiURL := fmt.Sprintf(
		"https://api.openalex.org/works?search=%s&per-page=%d",
		url.QueryEscape(query),
		maxResults,
	)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", rpc.CLIVersionSerial+" (zero-dep Go literature client)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("openalex status %d", resp.StatusCode)
	}
	var parsed openAlexResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	out := make([]PaperRecord, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		authors := make([]string, 0, len(r.Authorships))
		for _, a := range r.Authorships {
			if a.Author.DisplayName != "" {
				authors = append(authors, a.Author.DisplayName)
			}
		}
		oaURL := r.OpenAccess.OAURL
		if oaURL == "" {
			oaURL = r.PrimaryLocation.PDFURL
		}
		pageURL := r.PrimaryLocation.LandingPageURL
		if pageURL == "" {
			pageURL = r.DOI
		}
		if pageURL == "" {
			pageURL = r.ID
		}
		out = append(out, PaperRecord{
			Source:   "openalex",
			ID:       r.ID,
			Title:    strings.Join(strings.Fields(r.Title), " "),
			Authors:  authors,
			Year:     r.PublicationYear,
			URL:      pageURL,
			OAURL:    oaURL,
			Abstract: decodeOpenAlexAbstract(r.AbstractInvertedIndex),
		})
	}
	return out, nil
}

func searchEPMCPapers(client *http.Client, query string, maxResults int) ([]PaperRecord, error) {
	apiURL := fmt.Sprintf(
		"https://www.ebi.ac.uk/europepmc/webservices/rest/search?query=%s&format=json&pageSize=%d&resultType=core",
		url.QueryEscape(query),
		maxResults,
	)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", rpc.CLIVersionSerial+" (zero-dep Go literature client)")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("epmc status %d", resp.StatusCode)
	}
	var parsed epmcResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	out := make([]PaperRecord, 0, len(parsed.ResultList.Result))
	for _, r := range parsed.ResultList.Result {
		year := 0
		_, _ = fmt.Sscanf(r.PubYear, "%d", &year)
		var authors []string
		if strings.TrimSpace(r.AuthorString) != "" {
			for _, part := range strings.Split(r.AuthorString, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					authors = append(authors, trimmed)
				}
			}
		}
		paperURL := ""
		oaURL := ""
		if r.PMCID != "" {
			paperURL = "https://europepmc.org/article/PMC/" + r.PMCID
			oaURL = "https://www.ebi.ac.uk/europepmc/webservices/rest/" + r.PMCID + "/fullTextXML"
		} else if r.DOI != "" {
			paperURL = "https://doi.org/" + r.DOI
		}
		out = append(out, PaperRecord{
			Source:   "epmc",
			ID:       r.ID,
			Title:    strings.Join(strings.Fields(r.Title), " "),
			Authors:  authors,
			Year:     year,
			URL:      paperURL,
			OAURL:    oaURL,
			Abstract: strings.Join(strings.Fields(r.AbstractText), " "),
		})
	}
	return out, nil
}

func searchS2Papers(client *http.Client, query string, maxResults int) ([]PaperRecord, error) {
	apiURL := fmt.Sprintf(
		"https://api.semanticscholar.org/graph/v1/paper/search?query=%s&limit=%d&fields=title,year,authors,url,openAccessPdf,abstract",
		url.QueryEscape(query),
		maxResults,
	)
	req, err := http.NewRequest(http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", rpc.CLIVersionSerial+" (zero-dep Go literature client)")
	if apiKey := strings.TrimSpace(os.Getenv("S2_API_KEY")); apiKey != "" {
		req.Header.Set("x-api-key", apiKey)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("s2 status %d", resp.StatusCode)
	}
	var parsed s2Response
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&parsed); err != nil {
		return nil, err
	}
	out := make([]PaperRecord, 0, len(parsed.Data))
	for _, r := range parsed.Data {
		authors := make([]string, 0, len(r.Authors))
		for _, a := range r.Authors {
			if a.Name != "" {
				authors = append(authors, a.Name)
			}
		}
		oa := ""
		if r.OpenAccessPDF != nil {
			oa = r.OpenAccessPDF.URL
		}
		out = append(out, PaperRecord{
			Source:   "s2",
			ID:       r.PaperID,
			Title:    strings.Join(strings.Fields(r.Title), " "),
			Authors:  authors,
			Year:     r.Year,
			URL:      r.URL,
			OAURL:    oa,
			Abstract: strings.Join(strings.Fields(r.Abstract), " "),
		})
	}
	return out, nil
}

func runMultiSourcePaperSearch(query, source string, maxPerSource int) (*PaperSearchReport, error) {
	if !rpc.IsAllowedPaperSource(source) {
		return nil, fmt.Errorf("invalid paper source %q (expected all|arxiv|openalex|epmc|s2)", source)
	}
	if maxPerSource < 1 {
		maxPerSource = 1
	}
	if maxPerSource > 15 {
		maxPerSource = 15
	}
	httpClient := &http.Client{Timeout: 15 * time.Second}
	sources := []string{source}
	if source == "all" {
		sources = []string{"arxiv", "openalex", "epmc", "s2"}
	}

	report := &PaperSearchReport{
		Query:                  query,
		Source:                 source,
		Papers:                 make([]PaperRecord, 0),
		ExternalMemoryPromoted: false,
	}

	for _, src := range sources {
		var (
			recs []PaperRecord
			err  error
		)
		switch src {
		case "arxiv":
			recs, err = searchArxivPapers(httpClient, query, maxPerSource)
		case "openalex":
			recs, err = searchOpenAlexPapers(httpClient, query, maxPerSource)
		case "epmc":
			recs, err = searchEPMCPapers(httpClient, query, maxPerSource)
		case "s2":
			recs, err = searchS2Papers(httpClient, query, maxPerSource)
		}
		if err != nil {
			report.SourceErrors = append(report.SourceErrors, fmt.Sprintf("%s: %v", src, err))
			continue
		}
		report.Papers = append(report.Papers, recs...)
	}
	report.TotalFound = len(report.Papers)
	return report, nil
}

func sanitizePaperFilename(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "paper"
	}
	if len(out) > 64 {
		return out[:64]
	}
	return out
}

func writePapersCorpus(report *PaperSearchReport, outDir string) (int, error) {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return 0, err
	}
	written := 0
	for idx, p := range report.Papers {
		name := fmt.Sprintf("%02d_%s_%s.txt", idx+1, p.Source, sanitizePaperFilename(p.ID))
		var b strings.Builder
		fmt.Fprintf(&b, "SOURCE: %s\nID: %s\nTITLE: %s\nYEAR: %d\nURL: %s\nOA_URL: %s\n\nABSTRACT:\n%s\n",
			p.Source, p.ID, p.Title, p.Year, p.URL, p.OAURL, p.Abstract)
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(b.String()), 0o644); err != nil {
			continue
		}
		written++
	}
	report.OutDir = outDir
	report.FilesWritten = written
	return written, nil
}

// detectFullTextExt classifies a downloaded open-access full-text payload into `.pdf`, `.xml`
// (Europe PMC JATS), or `.html` (ar5iv HTML5 + MathML) for graind's `doc_ingest` extractors.
func detectFullTextExt(oaURL, contentType string, body []byte) string {
	ct := strings.ToLower(contentType)
	lowerURL := strings.ToLower(oaURL)
	if len(body) >= 4 && string(body[:4]) == "%PDF" {
		return ".pdf"
	}
	if strings.Contains(ct, "application/pdf") || strings.HasSuffix(lowerURL, ".pdf") {
		return ".pdf"
	}
	prefix := strings.ToLower(string(body[:min(len(body), 512)]))
	if strings.Contains(lowerURL, "fulltextxml") ||
		strings.Contains(ct, "application/xml") ||
		strings.Contains(ct, "text/xml") ||
		strings.Contains(prefix, "<article") ||
		strings.Contains(prefix, "<jats:") {
		return ".xml"
	}
	if strings.Contains(lowerURL, "ar5iv.labs.arxiv.org") ||
		strings.Contains(ct, "text/html") ||
		strings.Contains(ct, "application/xhtml") ||
		strings.Contains(prefix, "<html") ||
		strings.Contains(prefix, "<math") {
		return ".html"
	}
	return ""
}

// fetchFullTextCorpus downloads full-text open-access documents (ar5iv MathML HTML, Europe PMC
// JATS XML, and OpenAlex/S2 OA PDFs) into `outDir` so `graind`'s `doc_ingest` pipeline receives
// real paper equations rather than abstracts alone.
func fetchFullTextCorpus(report *PaperSearchReport, outDir string, maxDownloads int) int {
	if report == nil || len(report.Papers) == 0 {
		return 0
	}
	if maxDownloads <= 0 {
		maxDownloads = 8
	}
	_ = os.MkdirAll(outDir, 0o755)
	httpClient := &http.Client{Timeout: 15 * time.Second}
	fetched := 0

	for idx, p := range report.Papers {
		if fetched >= maxDownloads {
			break
		}
		oaURL := strings.TrimSpace(p.OAURL)
		if oaURL == "" || (!strings.HasPrefix(oaURL, "http://") && !strings.HasPrefix(oaURL, "https://")) {
			continue
		}
		base := fmt.Sprintf("%02d_%s_%s", idx+1, p.Source, sanitizePaperFilename(p.ID))
		// Reuse already downloaded full-text file if cached in outDir
		alreadyCached := false
		for _, ext := range []string{".html", ".xml", ".pdf"} {
			if _, err := os.Stat(filepath.Join(outDir, base+ext)); err == nil {
				alreadyCached = true
				fetched++
				break
			}
		}
		if alreadyCached {
			continue
		}

		req, err := http.NewRequest(http.MethodGet, oaURL, nil)
		if err != nil {
			continue
		}
		req.Header.Set("User-Agent", rpc.CLIVersionSerial+" (zero-dep Go full-text doc_ingest fetcher)")
		resp, err := httpClient.Do(req)
		if err != nil {
			continue
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 6<<20))
		ct := resp.Header.Get("Content-Type")
		status := resp.StatusCode
		resp.Body.Close()
		if rerr != nil || status != http.StatusOK || len(body) == 0 {
			continue
		}
		ext := detectFullTextExt(oaURL, ct, body)
		if ext == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(outDir, base+ext), body, 0o644); err == nil {
			fetched++
			report.FilesWritten++
		}
	}
	report.FullTextFetched = fetched
	return fetched
}

func handlePapers(subArgs []string, pretty bool) error {
	if len(subArgs) == 0 {
		return fmt.Errorf("usage: grain papers <search|fetch> --query \"...\" [--source all|arxiv|openalex|epmc|s2] [--max 5] [--out <dir>]")
	}
	sub := subArgs[0]
	fs := flag.NewFlagSet("papers "+sub, flag.ContinueOnError)
	query := fs.String("query", "", "academic search query")
	source := fs.String("source", "all", "literature source (all|arxiv|openalex|epmc|s2)")
	maxRes := fs.Int("max", 3, "max results per source (1..15)")
	outDir := fs.String("out", "/tmp/grain_papers_corpus", "output corpus directory for fetch")
	if err := fs.Parse(subArgs[1:]); err != nil {
		return err
	}
	if strings.TrimSpace(*query) == "" {
		return fmt.Errorf("--query is required")
	}
	switch sub {
	case "search":
		rep, err := runMultiSourcePaperSearch(*query, *source, *maxRes)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(rep)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)
	case "fetch":
		rep, err := runMultiSourcePaperSearch(*query, *source, *maxRes)
		if err != nil {
			return err
		}
		if _, err := writePapersCorpus(rep, *outDir); err != nil {
			return err
		}
		// Fetch full-text ar5iv HTML/MathML, Europe PMC JATS XML, and OA PDFs for graind doc_ingest.
		fetchFullTextCorpus(rep, *outDir, min(*maxRes*4, 12))
		// If arXiv is included, also attempt .tex source fetch for formal Path-A equation extraction.
		if *source == "all" || *source == "arxiv" {
			_, _ = fetchArxivCorpus(*query, min(*maxRes, 3), filepath.Join(*outDir, "arxiv_tex"))
		}
		raw, err := json.Marshal(rep)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)
	default:
		return fmt.Errorf("unknown papers subcommand %q (expected search|fetch)", sub)
	}
}
