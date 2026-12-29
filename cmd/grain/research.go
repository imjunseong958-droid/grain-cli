package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

type researchRoundTrace struct {
	Round       int             `json:"round"`
	QueryUsed   string          `json:"query_used"`
	PapersFound int             `json:"papers_found"`
	CorpusDir   string          `json:"corpus_dir"`
	StepResult  json.RawMessage `json:"step_result"`
}

type researchRunSummary struct {
	OK                     bool                 `json:"ok"`
	Goal                   string               `json:"goal"`
	Source                 string               `json:"source"`
	Root                   string               `json:"root,omitempty"`
	MaxRounds              int                  `json:"max_rounds"`
	RoundsExecuted         int                  `json:"rounds_executed"`
	Converged              bool                 `json:"converged"`
	Plan                   json.RawMessage      `json:"plan"`
	Rounds                 []researchRoundTrace `json:"rounds"`
	ExternalMemoryPromoted bool                 `json:"external_memory_promoted"`
}

func runAutonomousResearch(
	client *rpc.Client,
	goal, source, root, outDir string,
	rounds, maxPapers int,
) (*researchRunSummary, error) {
	rounds = rpc.ClampResearchRounds(rounds)
	if !rpc.IsAllowedPaperSource(source) {
		return nil, fmt.Errorf("invalid source %q", source)
	}
	planParams := map[string]any{"goal": goal}
	if root != "" {
		planParams["root"] = root
	}
	planRaw, err := client.CallRaw("research.plan", planParams)
	if err != nil {
		return nil, err
	}

	var planParsed struct {
		SuggestedQueries []string `json:"suggested_queries"`
	}
	_ = json.Unmarshal(planRaw, &planParsed)
	currentQuery := goal
	if len(planParsed.SuggestedQueries) > 0 && strings.TrimSpace(planParsed.SuggestedQueries[0]) != "" {
		currentQuery = planParsed.SuggestedQueries[0]
	}

	summary := &researchRunSummary{
		OK:                     true,
		Goal:                   goal,
		Source:                 source,
		Root:                   root,
		MaxRounds:              rounds,
		Plan:                   planRaw,
		Rounds:                 make([]researchRoundTrace, 0, rounds),
		ExternalMemoryPromoted: false,
	}

	for r := 1; r <= rounds; r++ {
		roundDir := filepath.Join(outDir, fmt.Sprintf("round_%02d", r))
		rep, err := runMultiSourcePaperSearch(currentQuery, source, maxPapers)
		papersFound := 0
		if err == nil && rep != nil {
			papersFound = rep.TotalFound
			_, _ = writePapersCorpus(rep, roundDir)
			// Fetch full-text ar5iv MathML HTML, Europe PMC JATS XML, and OA PDFs for graind doc_ingest
			fetchFullTextCorpus(rep, roundDir, min(maxPapers*3, 8))
			if source == "all" || source == "arxiv" {
				_, _ = fetchArxivCorpus(currentQuery, min(maxPapers, 2), filepath.Join(roundDir, "arxiv_tex"))
			}
		}

		stepParams := map[string]any{
			"goal":       goal,
			"corpus_dir": roundDir,
			"round":      r,
		}
		if root != "" {
			stepParams["root"] = root
		}
		stepRaw, err := client.CallRaw("research.step", stepParams)
		if err != nil {
			return nil, err
		}

		summary.Rounds = append(summary.Rounds, researchRoundTrace{
			Round:       r,
			QueryUsed:   currentQuery,
			PapersFound: papersFound,
			CorpusDir:   roundDir,
			StepResult:  stepRaw,
		})
		summary.RoundsExecuted = r

		var stepParsed struct {
			Converged       bool     `json:"converged"`
			FollowupQueries []string `json:"followup_queries"`
		}
		_ = json.Unmarshal(stepRaw, &stepParsed)
		if stepParsed.Converged {
			summary.Converged = true
			break
		}
		if len(stepParsed.FollowupQueries) > 0 {
			nextIdx := r % len(stepParsed.FollowupQueries)
			if q := strings.TrimSpace(stepParsed.FollowupQueries[nextIdx]); q != "" {
				currentQuery = q
			}
		}
	}

	return summary, nil
}

func handleResearch(subArgs []string, sock, tcpAddr, graindBin string, useSocket, pretty bool) error {
	if len(subArgs) == 0 {
		return fmt.Errorf("usage: grain research <plan|run|patch> --goal \"...\" [--rounds 3] [--source all|arxiv|openalex|epmc|s2] [--root .] [--submit-pr]")
	}
	sub := subArgs[0]
	fs := flag.NewFlagSet("research "+sub, flag.ContinueOnError)
	goal := fs.String("goal", "", "research topic or engineering objective")
	root := fs.String("root", ".", "target workspace repository path")
	corpus := fs.String("corpus", "", "optional local corpus directory")
	rounds := fs.Int("rounds", 2, "autonomous research rounds (1..16)")
	source := fs.String("source", "all", "literature source (all|arxiv|openalex|epmc|s2)")
	maxPapers := fs.Int("max-papers", 3, "papers per source per round")
	outDir := fs.String("out", "/tmp/grain_research_session", "corpus output directory")
	submitPR := fs.Bool("submit-pr", false, "push verified worktree branch and open GitHub PR (0020)")
	keepWT := fs.Bool("keep-worktree", false, "keep isolated git worktree directory after run")
	maxAttempts := fs.Int("max-attempts", 5, "max patch candidates to attempt before stopping (0020)")
	obstructionMem := fs.String("obstruction-memory", filepath.Join(os.TempDir(), "grain_rsi_obstructions.json"), "path to Obstruction Memory blacklist file (0020)")
	if err := fs.Parse(subArgs[1:]); err != nil {
		return err
	}
	if sub != "patch" && strings.TrimSpace(*goal) == "" {
		return fmt.Errorf("--goal is required")
	}
	if strings.TrimSpace(*goal) == "" {
		*goal = "optimize workspace kernels"
	}

	c, err := connect(sock, tcpAddr, graindBin, useSocket)
	if err != nil {
		return err
	}
	defer c.Close()

	switch sub {
	case "plan":
		params := map[string]any{"goal": *goal}
		if *root != "" {
			params["root"] = *root
		}
		if *corpus != "" {
			params["corpus_dir"] = *corpus
		}
		raw, err := c.CallRaw("research.plan", params)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)
	case "run":
		summary, err := runAutonomousResearch(c, *goal, *source, *root, *outDir, *rounds, *maxPapers)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)
	case "patch":
		res, err := runAutonomousWorktreePatch(c, *goal, *root, *submitPR, *keepWT, *maxAttempts, *obstructionMem)
		if err != nil {
			return err
		}
		raw, err := json.Marshal(res)
		if err != nil {
			return err
		}
		return printRawJSON(raw, pretty)
	default:
		return fmt.Errorf("unknown research subcommand %q (expected plan|run|patch)", sub)
	}
}
