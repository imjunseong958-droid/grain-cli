package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

// ANSI styling helpers (automatically disabled when NO_COLOR is set or stderr is not a TTY).
type uiTheme struct {
	color bool
}

func newUITheme() uiTheme {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return uiTheme{color: false}
	}
	fi, err := os.Stderr.Stat()
	if err != nil {
		return uiTheme{color: false}
	}
	return uiTheme{color: (fi.Mode() & os.ModeCharDevice) != 0}
}

func (u uiTheme) wrap(code, s string) string {
	if !u.color {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (u uiTheme) bold(s string) string   { return u.wrap("1", s) }
func (u uiTheme) dim(s string) string    { return u.wrap("2", s) }
func (u uiTheme) cyan(s string) string   { return u.wrap("36", s) }
func (u uiTheme) green(s string) string  { return u.wrap("32", s) }
func (u uiTheme) yellow(s string) string { return u.wrap("33", s) }
func (u uiTheme) red(s string) string    { return u.wrap("31", s) }

func detectGitBranch(dir string) string {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD")
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func containsKorean(s string) bool {
	for _, r := range s {
		if (r >= 0xAC00 && r <= 0xD7AF) || (r >= 0x3130 && r <= 0x318F) {
			return true
		}
	}
	return false
}

func isGreeting(low string) bool {
	trimmed := strings.Trim(low, " !?.,~")
	greetings := []string{
		"hi", "hello", "hey", "yo", "sup", "good morning", "good evening",
		"안녕", "안녕하세요", "하이", "ㅎㅇ", "헬로", "반가워", "여보세요", "있어",
	}
	for _, g := range greetings {
		if trimmed == g || strings.HasPrefix(trimmed, g+" ") {
			return true
		}
	}
	return false
}

func isCapabilityQuestion(low string) bool {
	keys := []string{
		"what can you do", "who are you", "help me", "how to use",
		"뭐할수", "뭐 할 수", "무엇을 할 수", "어떻게 써", "사용법", "기능", "도움말", "소개",
	}
	for _, k := range keys {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

func isVerifyIntent(low string) bool {
	keys := []string{"verify", "self-test", "health", "검증", "테스트 돌려", "상태 확인", "헬스"}
	for _, k := range keys {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

func isGitIntent(low string) bool {
	keys := []string{"git status", "open pr", "pull request", "github issue", "pr 목록", "이슈 목록", "깃 상태", "브랜치"}
	for _, k := range keys {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

func isPaperSearchIntent(low string) bool {
	keys := []string{"find papers", "search papers", "arxiv", "논문 찾아", "논문 검색", "문헌 검색", "논문 좀"}
	for _, k := range keys {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

func isRunResearchIntent(low string) bool {
	keys := []string{"run research", "start research", "research loop", "연구 돌려", "루프 돌려", "연구 시작", "자율 연구"}
	for _, k := range keys {
		if strings.Contains(low, k) {
			return true
		}
	}
	return false
}

func printBanner(ui uiTheme, activeRoot string, daemonOK bool) {
	branch := detectGitBranch(activeRoot)
	repoLabel := activeRoot
	if branch != "" {
		repoLabel = fmt.Sprintf("%s %s", activeRoot, ui.dim("("+branch+")"))
	}
	status := ui.green("● connected")
	if !daemonOK {
		status = ui.yellow("● offline")
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintf(os.Stderr, "%s\n", ui.cyan("╭──────────────────────────────────────────────────────────────────────╮"))
	fmt.Fprintf(os.Stderr, "%s  %s  %s\n",
		ui.cyan("│"),
		ui.bold("GRAIN Research Agent"),
		ui.dim(fmt.Sprintf("%s · %s · 0 SGD · KV=0B", rpc.CLIVersionSerial, rpc.ProtocolVersion)),
	)
	fmt.Fprintf(os.Stderr, "%s  %s %s   %s %s\n",
		ui.cyan("│"),
		ui.dim("Kernel:"), status,
		ui.dim("Workspace:"), repoLabel,
	)
	fmt.Fprintf(os.Stderr, "%s  %s\n",
		ui.cyan("│"),
		ui.dim("Commands: /research <goal> · /papers <q> · /gh <act> · /verify · /json · /help"),
	)
	fmt.Fprintf(os.Stderr, "%s\n\n", ui.cyan("╰──────────────────────────────────────────────────────────────────────╯"))
}

func renderVerifySummary(ui uiTheme, raw json.RawMessage, rawJSON bool, pretty bool) {
	if rawJSON {
		_ = printRawJSON(raw, pretty)
		return
	}
	var parsed struct {
		OK            bool `json:"ok"`
		Total         int  `json:"total"`
		Passed        int  `json:"passed"`
		KVBytes       int  `json:"kv_cache_bytes"`
		SGDSteps      int  `json:"sgd_steps"`
		EnginesPassed int  `json:"engines_passed"`
		EnginesTotal  int  `json:"engines_total"`
	}
	_ = json.Unmarshal(raw, &parsed)
	passed := parsed.Passed
	total := parsed.Total
	if total == 0 {
		passed = parsed.EnginesPassed
		total = parsed.EnginesTotal
	}
	if parsed.OK || (total > 0 && passed == total) {
		fmt.Fprintf(os.Stderr, "  %s %s (%d/%d engines · SGD=%d · KV=%dB)\n\n",
			ui.green("✓"), ui.bold("Kernel verification passed"), passed, total, parsed.SGDSteps, parsed.KVBytes)
	} else {
		fmt.Fprintf(os.Stderr, "  %s %s (%d/%d)\n\n", ui.red("✗"), ui.bold("Verification reported failures"), passed, total)
		_ = printRawJSON(raw, pretty)
	}
}

func renderPapersList(ui uiTheme, rep *PaperSearchReport) {
	fmt.Fprintf(os.Stderr, "\n  %s %s (%d results)\n",
		ui.cyan("◆"), ui.bold("Open Literature Results"), rep.TotalFound)
	for i, p := range rep.Papers {
		yr := ""
		if p.Year > 0 {
			yr = fmt.Sprintf("%d", p.Year)
		}
		fmt.Fprintf(os.Stderr, "  %s %s %s %s\n",
			ui.dim(fmt.Sprintf("%2d.", i+1)),
			ui.cyan("["+p.Source+"]"),
			ui.dim(yr),
			ui.bold(p.Title),
		)
		if p.URL != "" {
			fmt.Fprintf(os.Stderr, "      %s\n", ui.dim(p.URL))
		}
	}
	if len(rep.SourceErrors) > 0 {
		fmt.Fprintf(os.Stderr, "  %s %s\n", ui.yellow("!"), ui.dim(strings.Join(rep.SourceErrors, "; ")))
	}
	fmt.Fprintln(os.Stderr)
}

func renderResearchSummary(ui uiTheme, summary *researchRunSummary, elapsed time.Duration, rawJSON bool, pretty bool) {
	if rawJSON {
		raw, _ := json.Marshal(summary)
		_ = printRawJSON(raw, pretty)
		return
	}
	badge := ui.yellow("● partial")
	if summary.Converged {
		badge = ui.green("✓ converged")
	}
	fmt.Fprintf(os.Stderr, "\n  %s %s  %s %s\n",
		ui.cyan("◆"),
		ui.bold("Research Loop Complete"),
		badge,
		ui.dim(fmt.Sprintf("(%d/%d rounds · %s · KV=0B)", summary.RoundsExecuted, summary.MaxRounds, elapsed.Round(time.Millisecond))),
	)
	for _, r := range summary.Rounds {
		var st struct {
			EquationsExtracted int      `json:"equations_extracted"`
			EquationsVerified  int      `json:"equations_verified"`
			Obstructions       []string `json:"obstructions"`
		}
		_ = json.Unmarshal(r.StepResult, &st)
		fmt.Fprintf(os.Stderr, "  %s Round %d · query=%q · papers=%d · eq=%d/%d\n",
			ui.dim("├─"), r.Round, r.QueryUsed, r.PapersFound, st.EquationsVerified, st.EquationsExtracted)
		for _, ob := range st.Obstructions {
			fmt.Fprintf(os.Stderr, "  %s %s\n", ui.yellow("│  !"), ui.dim(ob))
		}
	}
	fmt.Fprintf(os.Stderr, "  %s Tip: run %s to inspect raw JSON output.\n\n", ui.dim("╰─"), ui.cyan("/json"))
}

func handleChat(client *rpc.Client, initialRoot string, pretty bool) error {
	ui := newUITheme()
	activeRoot := initialRoot
	if activeRoot == "" {
		if wd, err := os.Getwd(); err == nil {
			activeRoot = wd
		}
	}
	rawJSON := false
	daemonOK := true
	if _, err := client.CallRaw("grain.health", nil); err != nil {
		daemonOK = false
	}

	printBanner(ui, activeRoot, daemonOK)

	scanner := bufio.NewScanner(os.Stdin)
	buf := make([]byte, 0, 64*1024)
	scanner.Buffer(buf, 1024*1024)

	for {
		fmt.Fprintf(os.Stderr, "%s %s ", ui.cyan("grain"), ui.dim("["+filepath.Base(activeRoot)+"]❯"))
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		low := strings.ToLower(line)
		if low == "/exit" || low == "/quit" || low == "exit" || low == "quit" {
			fmt.Fprintf(os.Stderr, "%s\n", ui.dim("Session closed (KV=0B)."))
			break
		}

		// Natural-language conversational router (Zero-SGD, EN/KO)
		if !strings.HasPrefix(line, "/") {
			ko := containsKorean(line)
			switch {
			case isGreeting(low) || isCapabilityQuestion(low):
				if ko {
					fmt.Fprintf(os.Stderr, "\n  %s 안녕하세요! 저는 %s (0 SGD · KV=0B) 연구 에이전트입니다.\n",
						ui.green("●"), ui.bold("GRAIN"))
					fmt.Fprintf(os.Stderr, "  현재 워크스페이스: %s\n\n", ui.cyan(activeRoot))
					fmt.Fprintf(os.Stderr, "  바로 이렇게 물어보시거나 명령어를 입력해 보세요:\n")
					fmt.Fprintf(os.Stderr, "    %s  무료 4대 학술지(arXiv/OpenAlex/EPMC/S2) 논문 검색\n", ui.cyan("/papers <주제>"))
					fmt.Fprintf(os.Stderr, "    %s  목표 기반 다중 라운드 문헌 수집 + graind 수식 검증 루프\n", ui.cyan("/research <목표>"))
					fmt.Fprintf(os.Stderr, "    %s  워크스페이스 87엔진 자가 검증 실행\n", ui.cyan("/verify"))
					fmt.Fprintf(os.Stderr, "    %s  GitHub 상태·이슈·PR 조회\n\n", ui.cyan("/gh status"))
				} else {
					fmt.Fprintf(os.Stderr, "\n  %s Hello! I'm %s (0 SGD · KV=0B) connected to %s.\n\n",
						ui.green("●"), ui.bold("GRAIN"), ui.cyan(activeRoot))
					fmt.Fprintf(os.Stderr, "  Try a natural question or one of these commands:\n")
					fmt.Fprintf(os.Stderr, "    %s  Search open literature (arXiv, OpenAlex, EPMC, S2)\n", ui.cyan("/papers <query>"))
					fmt.Fprintf(os.Stderr, "    %s  Run multi-round literature + graind verification loop\n", ui.cyan("/research <goal>"))
					fmt.Fprintf(os.Stderr, "    %s  Run kernel self-verification suite\n", ui.cyan("/verify"))
					fmt.Fprintf(os.Stderr, "    %s  Inspect GitHub repo status, issues, and PRs\n\n", ui.cyan("/gh status"))
				}
				continue

			case isVerifyIntent(low):
				fmt.Fprintf(os.Stderr, "  %s Running graind self-verification...\n", ui.dim("●"))
				raw, err := client.CallRaw("grain.verify_all", nil)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  %s %v\n\n", ui.red("✗"), err)
					continue
				}
				renderVerifySummary(ui, raw, rawJSON, pretty)
				continue

			case isGitIntent(low):
				action := "status"
				if strings.Contains(low, "pr") {
					action = "prs"
				} else if strings.Contains(low, "issue") || strings.Contains(low, "이슈") {
					action = "issues"
				}
				res, err := executeGhAction(action, "", "", "open", "", "", 10)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  %s gh %s error: %v\n\n", ui.red("✗"), action, err)
					continue
				}
				raw, _ := json.Marshal(res)
				_ = printRawJSON(raw, pretty)
				fmt.Fprintln(os.Stderr)
				continue

			case isPaperSearchIntent(low):
				q := strings.TrimSpace(line)
				for _, prefix := range []string{"find papers", "search papers", "논문 찾아줘", "논문 검색", "논문 좀 찾아줘", "논문"} {
					q = strings.TrimSpace(strings.TrimPrefix(q, prefix))
				}
				if q == "" {
					q = line
				}
				fmt.Fprintf(os.Stderr, "  %s Searching open journals for %q...\n", ui.dim("●"), q)
				rep, err := runMultiSourcePaperSearch(q, "all", 3)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  %s %v\n\n", ui.red("✗"), err)
					continue
				}
				renderPapersList(ui, rep)
				continue

			case isRunResearchIntent(low):
				fmt.Fprintf(os.Stderr, "  %s Running autonomous research loop for %q...\n", ui.dim("●"), line)
				t0 := time.Now()
				summary, err := runAutonomousResearch(client, line, "all", activeRoot, "/tmp/grain_research_session", 2, 2)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  %s research error: %v\n\n", ui.red("✗"), err)
					continue
				}
				renderResearchSummary(ui, summary, time.Since(t0), rawJSON, pretty)
				continue
			}

			// Default: Goal-driven research plan + workspace code search
			params := map[string]any{"goal": line}
			if activeRoot != "" {
				params["root"] = activeRoot
			}
			raw, err := client.CallRaw("research.plan", params)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s %v\n\n", ui.red("✗"), err)
				continue
			}
			if rawJSON {
				_ = printRawJSON(raw, pretty)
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
			fmt.Fprintf(os.Stderr, "\n  %s %s\n", ui.cyan("◆"), ui.bold("Research Plan"))
			if len(plan.WorkspaceHits) > 0 {
				fmt.Fprintf(os.Stderr, "  %s Workspace hits in %s:\n", ui.dim("├─"), ui.bold(filepath.Base(activeRoot)))
				for i, h := range plan.WorkspaceHits {
					if i >= 5 {
						fmt.Fprintf(os.Stderr, "  %s   … (+%d more)\n", ui.dim("│"), len(plan.WorkspaceHits)-5)
						break
					}
					fmt.Fprintf(os.Stderr, "  %s   • %s\n", ui.dim("│"), h.Path)
				}
			}
			if len(plan.SuggestedQueries) > 0 {
				fmt.Fprintf(os.Stderr, "  %s Suggested literature queries:\n", ui.dim("├─"))
				for i, q := range plan.SuggestedQueries {
					fmt.Fprintf(os.Stderr, "  %s   %d. %s\n", ui.dim("│"), i+1, q)
				}
			}
			if len(plan.Obstructions) > 0 {
				for _, o := range plan.Obstructions {
					fmt.Fprintf(os.Stderr, "  %s %s\n", ui.yellow("├─ !"), ui.dim(o))
				}
			}
			fmt.Fprintf(os.Stderr, "  %s Next: %s  or  %s\n\n",
				ui.dim("╰─"),
				ui.cyan("/research "+line),
				ui.cyan("/papers "+line),
			)
			continue
		}

		fields := strings.Fields(line)
		cmd := fields[0]
		rest := strings.TrimSpace(strings.TrimPrefix(line, cmd))

		switch cmd {
		case "/help":
			fmt.Fprintf(os.Stderr, "\n  %s\n", ui.bold("Slash Commands"))
			fmt.Fprintln(os.Stderr, `    <any message>             Conversational routing (EN/KO) or research.plan
    /research <goal>          Run multi-round literature fetch + graind verification loop
    /patch [--submit-pr]      Run 0020 isolated git worktree RSI patch + Lean/test gate + optional PR
    /papers <query>           Search free open journals (arXiv, OpenAlex, EPMC, S2)
    /gh <status|issues|prs|search-repos|search-code> [query]
                              Run allowlisted GitHub CLI tools
    /repo <path>              Switch active target repository
    /verify                   Run graind self-verification suite
    /health | /version        Check graind kernel health/version
    /json                     Toggle readable card output vs raw JSON output
    /clear                    Clear screen and redraw header
    /rpc <method> [json]      Call any graind JSON-RPC 2.0 method directly
    /exit                     Exit chat`)
			fmt.Fprintln(os.Stderr)
		case "/clear":
			fmt.Fprint(os.Stderr, "\x1b[2J\x1b[H")
			printBanner(ui, activeRoot, daemonOK)
		case "/json":
			rawJSON = !rawJSON
			mode := "readable cards"
			if rawJSON {
				mode = "raw JSON"
			}
			fmt.Fprintf(os.Stderr, "  %s Output mode switched to %s.\n\n", ui.cyan("●"), ui.bold(mode))
		case "/tools":
			fmt.Fprintf(os.Stderr, "  %s Active tools: research (plan/run), papers (arxiv/openalex/epmc/s2), gh, SiteCache, SWE, Prover, Verifier, RSI\n\n", ui.cyan("●"))
		case "/repo":
			if rest == "" {
				fmt.Fprintf(os.Stderr, "  %s active repo: %s\n\n", ui.cyan("●"), activeRoot)
				continue
			}
			if info, err := os.Stat(rest); err != nil || !info.IsDir() {
				fmt.Fprintf(os.Stderr, "  %s not a directory: %s\n\n", ui.red("✗"), rest)
				continue
			}
			activeRoot = rest
			fmt.Fprintf(os.Stderr, "  %s switched active repo to: %s\n\n", ui.green("✓"), activeRoot)
		case "/health":
			raw, err := client.CallRaw("grain.health", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s %v\n\n", ui.red("✗"), err)
				continue
			}
			_ = printRawJSON(raw, pretty)
			fmt.Fprintln(os.Stderr)
		case "/version":
			raw, err := client.CallRaw("grain.version", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s %v\n\n", ui.red("✗"), err)
				continue
			}
			_ = printRawJSON(raw, pretty)
			fmt.Fprintln(os.Stderr)
		case "/verify":
			fmt.Fprintf(os.Stderr, "  %s Running graind self-verification...\n", ui.dim("●"))
			raw, err := client.CallRaw("grain.verify_all", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s %v\n\n", ui.red("✗"), err)
				continue
			}
			renderVerifySummary(ui, raw, rawJSON, pretty)
		case "/papers":
			if rest == "" {
				fmt.Fprintf(os.Stderr, "  %s usage: /papers <query>\n\n", ui.yellow("!"))
				continue
			}
			fmt.Fprintf(os.Stderr, "  %s Searching arXiv, OpenAlex, Europe PMC, Semantic Scholar...\n", ui.dim("●"))
			rep, err := runMultiSourcePaperSearch(rest, "all", 3)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s papers error: %v\n\n", ui.red("✗"), err)
				continue
			}
			if rawJSON {
				raw, _ := json.Marshal(rep)
				_ = printRawJSON(raw, pretty)
			} else {
				renderPapersList(ui, rep)
			}
		case "/patch":
			submitPR := strings.Contains(rest, "--submit-pr")
			goal := strings.TrimSpace(strings.ReplaceAll(rest, "--submit-pr", ""))
			if goal == "" {
				goal = "optimize workspace kernels"
			}
			fmt.Fprintf(os.Stderr, "  %s Running 0020 isolated git worktree RSI patch pipeline...\n", ui.dim("●"))
			res, err := runAutonomousWorktreePatch(client, goal, activeRoot, submitPR, false, 5, filepath.Join(os.TempDir(), "grain_rsi_obstructions.json"))
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s patch error: %v\n\n", ui.red("✗"), err)
				continue
			}
			if rawJSON {
				raw, _ := json.Marshal(res)
				_ = printRawJSON(raw, pretty)
				fmt.Fprintln(os.Stderr)
			} else if !res.Proposal.CandidateFound {
				fmt.Fprintf(os.Stderr, "  %s %s (scanned %d Rust files)\n\n",
					ui.yellow("●"), res.Obstruction, res.Proposal.FilesScanned)
			} else if !res.OK {
				fmt.Fprintf(os.Stderr, "  %s Rolled back: %s\n\n", ui.red("✗"), res.Obstruction)
			} else {
				fmt.Fprintf(os.Stderr, "\n  %s %s  %s\n",
					ui.green("✓"),
					ui.bold("0020 Proof-Carrying RSI Patch Verified"),
					ui.dim(fmt.Sprintf("(%s · %d -> %d muls · Lean=%v · glnTier0=%v)",
						res.Proposal.FnName, res.Proposal.BeforeMuls, res.Proposal.AfterMuls,
						res.Proposal.LeanVerified, res.Proposal.ExportKernelAccepted)),
				)
				fmt.Fprintf(os.Stderr, "  %s Branch: %s (committed=%v, tests=%v)\n",
					ui.dim("├─"), ui.cyan(res.BranchName), res.Committed, res.TestsPassed)
				if res.PRSubmitted {
					fmt.Fprintf(os.Stderr, "  %s PR: %s\n", ui.dim("╰─"), ui.green(res.PRURL))
				} else {
					fmt.Fprintf(os.Stderr, "  %s Tip: pass %s to push & open a GitHub PR.\n",
						ui.dim("╰─"), ui.cyan("/patch --submit-pr"))
				}
				fmt.Fprintln(os.Stderr)
			}
		case "/research":
			if rest == "" {
				fmt.Fprintf(os.Stderr, "  %s usage: /research <goal>\n\n", ui.yellow("!"))
				continue
			}
			fmt.Fprintf(os.Stderr, "  %s Running 2-round autonomous research loop for %q...\n", ui.dim("●"), rest)
			t0 := time.Now()
			summary, err := runAutonomousResearch(client, rest, "all", activeRoot, "/tmp/grain_research_session", 2, 2)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s research error: %v\n\n", ui.red("✗"), err)
				continue
			}
			renderResearchSummary(ui, summary, time.Since(t0), rawJSON, pretty)
		case "/gh":
			if len(fields) < 2 {
				fmt.Fprintf(os.Stderr, "  %s usage: /gh <status|issues|prs|search-repos|search-code> [query]\n\n", ui.yellow("!"))
				continue
			}
			action := fields[1]
			queryArg := strings.TrimSpace(strings.TrimPrefix(rest, action))
			res, err := executeGhAction(action, "", queryArg, "open", "", "", 10)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s gh error: %v\n\n", ui.red("✗"), err)
				continue
			}
			raw, _ := json.Marshal(res)
			_ = printRawJSON(raw, pretty)
			fmt.Fprintln(os.Stderr)
		case "/rpc":
			if len(fields) < 2 {
				fmt.Fprintf(os.Stderr, "  %s usage: /rpc <method> ['<json>']\n\n", ui.yellow("!"))
				continue
			}
			method := fields[1]
			var params any
			if len(fields) >= 3 {
				jsonPart := strings.TrimSpace(strings.TrimPrefix(rest, method))
				if err := json.Unmarshal([]byte(jsonPart), &params); err != nil {
					fmt.Fprintf(os.Stderr, "  %s invalid json: %v\n\n", ui.red("✗"), err)
					continue
				}
			}
			raw, err := client.CallRaw(method, params)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  %s rpc error: %v\n\n", ui.red("✗"), err)
				continue
			}
			_ = printRawJSON(raw, pretty)
			fmt.Fprintln(os.Stderr)
		default:
			fmt.Fprintf(os.Stderr, "  %s unknown slash command %q (type /help)\n\n", ui.yellow("!"), cmd)
		}
	}
	return scanner.Err()
}
