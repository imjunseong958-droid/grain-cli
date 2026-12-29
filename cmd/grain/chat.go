package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func handleChat(client *rpc.Client, initialRoot string, pretty bool) error {
	activeRoot := initialRoot
	if activeRoot == "" {
		if wd, err := os.Getwd(); err == nil {
			activeRoot = wd
		}
	}

	fmt.Fprintf(os.Stderr, "\n╭─ GRAIN Research Agent (%s · %s · 0 SGD · KV=0B)\n",
		rpc.CLIVersionSerial, rpc.ProtocolVersion)
	fmt.Fprintf(os.Stderr, "│  Workspace : %s\n", activeRoot)
	fmt.Fprintf(os.Stderr, "│  Tools     : /research <goal> | /papers <query> | /gh <action> | /repo <path> | /verify | /rpc | /help\n")
	fmt.Fprintf(os.Stderr, "╰─ Type a research goal or question directly, or a slash command (/exit to quit).\n\n")

	scanner := bufio.NewScanner(os.Stdin)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	for {
		fmt.Fprintf(os.Stderr, "grain [%s]> ", filepath.Base(activeRoot))
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if line == "/exit" || line == "/quit" || line == "exit" || line == "quit" {
			break
		}

		if !strings.HasPrefix(line, "/") {
			// Natural language goal/question -> invoke graind research.plan
			params := map[string]any{"goal": line}
			if activeRoot != "" {
				params["root"] = activeRoot
			}
			raw, err := client.CallRaw("research.plan", params)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			var plan struct {
				SuggestedQueries []string `json:"suggested_queries"`
				Obstructions     []string `json:"obstructions"`
				WorkspaceHits    []struct {
					Path string `json:"path"`
				} `json:"workspace_hits"`
			}
			_ = json.Unmarshal(raw, &plan)
			fmt.Fprintf(os.Stderr, "\n[Plan] Suggested literature queries:\n")
			for i, q := range plan.SuggestedQueries {
				fmt.Fprintf(os.Stderr, "  %d. %s\n", i+1, q)
			}
			if len(plan.WorkspaceHits) > 0 {
				fmt.Fprintf(os.Stderr, "[Workspace] Matching files in %s:\n", filepath.Base(activeRoot))
				for _, h := range plan.WorkspaceHits {
					fmt.Fprintf(os.Stderr, "  - %s\n", h.Path)
				}
			}
			if len(plan.Obstructions) > 0 {
				fmt.Fprintf(os.Stderr, "[Obstructions]\n")
				for _, o := range plan.Obstructions {
					fmt.Fprintf(os.Stderr, "  ! %s\n", o)
				}
			}
			fmt.Fprintf(os.Stderr, "Next: run `/research %s` to fetch papers & verify, or `/papers %s` to browse papers.\n\n", line, line)
			continue
		}

		fields := strings.Fields(line)
		cmd := fields[0]
		rest := strings.TrimSpace(strings.TrimPrefix(line, cmd))

		switch cmd {
		case "/help":
			fmt.Fprintln(os.Stderr, `Slash commands:
  <any text>                 Plan research, find workspace hits, and recommend paper queries
  /research <goal>           Run multi-round autonomous literature fetch + graind verification loop
  /papers <query>            Search free open journals (arXiv, OpenAlex, Europe PMC, Semantic Scholar)
  /gh <status|issues|prs|search-repos|search-code> [args]
                             Run allowlisted GitHub CLI tools
  /repo <path>               Switch active target repository
  /verify                    Run full 87/87 graind self-verification suite
  /health | /version         Check graind kernel health/version
  /tools                     List available agent tools
  /rpc <method> [json]       Call any graind JSON-RPC 2.0 method directly
  /exit                      Exit chat`)
		case "/tools":
			fmt.Fprintln(os.Stderr, "Active tools: research (plan/run), papers (arxiv/openalex/epmc/s2), gh (status/issues/prs/search-repos/search-code/issue-create), graind RPC (SiteCache, SWE, Prover, Verifier, RSI)")
		case "/repo":
			if rest == "" {
				fmt.Fprintf(os.Stderr, "active repo: %s\n", activeRoot)
				continue
			}
			if info, err := os.Stat(rest); err != nil || !info.IsDir() {
				fmt.Fprintf(os.Stderr, "not a directory: %s\n", rest)
				continue
			}
			activeRoot = rest
			fmt.Fprintf(os.Stderr, "switched active repo to: %s\n", activeRoot)
		case "/health":
			raw, err := client.CallRaw("grain.health", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			_ = printRawJSON(raw, pretty)
		case "/version":
			raw, err := client.CallRaw("grain.version", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			_ = printRawJSON(raw, pretty)
		case "/verify":
			raw, err := client.CallRaw("grain.verify_all", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			_ = printRawJSON(raw, pretty)
		case "/papers":
			if rest == "" {
				fmt.Fprintln(os.Stderr, "usage: /papers <query>")
				continue
			}
			rep, err := runMultiSourcePaperSearch(rest, "all", 2)
			if err != nil {
				fmt.Fprintf(os.Stderr, "papers error: %v\n", err)
				continue
			}
			fmt.Fprintf(os.Stderr, "\n[Papers] Found %d papers across open sources:\n", rep.TotalFound)
			for i, p := range rep.Papers {
				fmt.Fprintf(os.Stderr, "  %2d. [%s] (%d) %s\n      %s\n", i+1, p.Source, p.Year, p.Title, p.URL)
			}
			if len(rep.SourceErrors) > 0 {
				fmt.Fprintf(os.Stderr, "  (source notes: %s)\n", strings.Join(rep.SourceErrors, "; "))
			}
			fmt.Fprintln(os.Stderr)
		case "/research":
			if rest == "" {
				fmt.Fprintln(os.Stderr, "usage: /research <goal>")
				continue
			}
			fmt.Fprintf(os.Stderr, "[Research] Running 2-round autonomous loop for %q...\n", rest)
			summary, err := runAutonomousResearch(client, rest, "all", activeRoot, "/tmp/grain_research_session", 2, 2)
			if err != nil {
				fmt.Fprintf(os.Stderr, "research error: %v\n", err)
				continue
			}
			raw, _ := json.Marshal(summary)
			_ = printRawJSON(raw, pretty)
		case "/gh":
			if len(fields) < 2 {
				fmt.Fprintln(os.Stderr, "usage: /gh <status|issues|prs|search-repos|search-code> [query]")
				continue
			}
			action := fields[1]
			queryArg := strings.TrimSpace(strings.TrimPrefix(rest, action))
			res, err := executeGhAction(action, "", queryArg, "open", "", "", 10)
			if err != nil {
				fmt.Fprintf(os.Stderr, "gh error: %v\n", err)
				continue
			}
			raw, _ := json.Marshal(res)
			_ = printRawJSON(raw, pretty)
		case "/rpc":
			if len(fields) < 2 {
				fmt.Fprintln(os.Stderr, "usage: /rpc <method> ['<json>']")
				continue
			}
			method := fields[1]
			var params any
			if len(fields) >= 3 {
				jsonPart := strings.TrimSpace(strings.TrimPrefix(rest, method))
				if err := json.Unmarshal([]byte(jsonPart), &params); err != nil {
					fmt.Fprintf(os.Stderr, "invalid json: %v\n", err)
					continue
				}
			}
			raw, err := client.CallRaw(method, params)
			if err != nil {
				fmt.Fprintf(os.Stderr, "rpc error: %v\n", err)
				continue
			}
			_ = printRawJSON(raw, pretty)
		default:
			fmt.Fprintf(os.Stderr, "unknown slash command %q (type /help)\n", cmd)
		}
	}
	return scanner.Err()
}
