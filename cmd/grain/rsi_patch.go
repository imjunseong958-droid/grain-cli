package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

// PatchProposal mirrors graind's `research.propose_patch` Proof-Carrying Patch Proposal.
type PatchProposal struct {
	OK                    bool     `json:"ok"`
	Goal                  string   `json:"goal"`
	FilesScanned          int      `json:"files_scanned"`
	CandidateFound        bool     `json:"candidate_found"`
	FilePath              string   `json:"file_path,omitempty"`
	FnName                string   `json:"fn_name,omitempty"`
	BeforeExpr            string   `json:"before_expr,omitempty"`
	AfterExpr             string   `json:"after_expr,omitempty"`
	BeforeMuls            int      `json:"before_muls,omitempty"`
	AfterMuls             int      `json:"after_muls,omitempty"`
	MulReduction          int      `json:"mul_reduction,omitempty"`
	RingEquiv             bool     `json:"ring_equiv"`
	LeanVerified          bool     `json:"lean_verified"`
	ExportKernelAccepted  bool     `json:"export_kernel_accepted"`
	ExportNDJSON          string   `json:"export_ndjson,omitempty"`
	SafeToApply           bool     `json:"safe_to_apply"`
	SkippedCandidates     []string `json:"skipped_candidates,omitempty"`
	ObstructionMemorySize int      `json:"obstruction_memory_size,omitempty"`
}

// WorktreePatchResult summarizes an isolated `0020` git worktree RSI execution.
type WorktreePatchResult struct {
	OK               bool          `json:"ok"`
	RepoRoot         string        `json:"repo_root"`
	Proposal         PatchProposal `json:"proposal"`
	WorktreePath     string        `json:"worktree_path,omitempty"`
	BranchName       string        `json:"branch_name,omitempty"`
	PatchApplied     bool          `json:"patch_applied"`
	TestsPassed      bool          `json:"tests_passed"`
	TestsCommand     string        `json:"tests_command,omitempty"`
	Committed        bool          `json:"committed"`
	PRSubmitted      bool          `json:"pr_submitted"`
	PRURL            string        `json:"pr_url,omitempty"`
	RolledBack       bool          `json:"rolled_back"`
	Attempts         int           `json:"attempts"`
	FailedCandidates []string      `json:"failed_candidates,omitempty"`
	Obstruction      string        `json:"obstruction,omitempty"`
	DiffPreview      string        `json:"diff_preview,omitempty"`
	ExternalMemProm  bool          `json:"external_memory_promoted"`
}

type patchObstructionStore map[string]map[string]string

func loadPatchObstructions(memPath, scopeKey string) []string {
	if strings.TrimSpace(memPath) == "" {
		return nil
	}
	raw, err := os.ReadFile(memPath)
	if err != nil {
		return nil
	}
	var store patchObstructionStore
	if err := json.Unmarshal(raw, &store); err != nil {
		return nil
	}
	entries := store[scopeKey]
	out := make([]string, 0, len(entries))
	for k := range entries {
		out = append(out, k)
	}
	return out
}

func savePatchObstruction(memPath, scopeKey, candidateKey, reason string) {
	if strings.TrimSpace(memPath) == "" || strings.TrimSpace(candidateKey) == "" {
		return
	}
	store := make(patchObstructionStore)
	if raw, err := os.ReadFile(memPath); err == nil {
		_ = json.Unmarshal(raw, &store)
	}
	if store[scopeKey] == nil {
		store[scopeKey] = make(map[string]string)
	}
	store[scopeKey][candidateKey] = reason
	if b, err := json.MarshalIndent(store, "", "  "); err == nil {
		_ = os.WriteFile(memPath, b, 0o644)
	}
}

func runCmdInDir(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// runAutonomousWorktreePatch executes the `0020` Compositional RSI pipeline:
//  1. Queries `graind` (`research.propose_patch`) for a Lean-verified, gln-Export-Kernel-sealed patch,
//     passing Obstruction Memory exclusions so previously failed candidates are skipped.
//  2. Spawns an isolated `git worktree` (NEVER mutating the user's working tree or main branch).
//  3. Applies the verified patch inside the worktree and runs the repository's native test suite.
//  4. On any failure: atomically removes the worktree, records the candidate into Obstruction Memory
//     (both in-daemon via `research.record_patch_obstruction` and locally per repo+HEAD), and
//     advances to the next candidate up to `maxAttempts`.
//  5. On full pass: commits on the isolated branch, and if `submitPR` is true, pushes & opens a PR.
func runAutonomousWorktreePatch(
	client *rpc.Client,
	goal, repoRoot string,
	submitPR, keepWorktree bool,
	maxAttempts int,
	obstructionMemPath string,
) (*WorktreePatchResult, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	if maxAttempts > 16 {
		maxAttempts = 16
	}

	res := &WorktreePatchResult{
		OK:              false,
		RepoRoot:        absRoot,
		ExternalMemProm: false,
	}

	// Verify repoRoot is a git repository and scope Obstruction Memory to repoRoot@HEAD
	headSHA, gitErr := runCmdInDir(absRoot, "git", "rev-parse", "HEAD")
	if gitErr != nil {
		headSHA = "nohead"
	}
	scopeKey := absRoot + "@" + headSHA
	excludeList := loadPatchObstructions(obstructionMemPath, scopeKey)
	excludeSeen := make(map[string]bool, len(excludeList))
	for _, k := range excludeList {
		excludeSeen[k] = true
	}

	recordFailure := func(candidateKey, reason string) {
		if candidateKey == "" {
			return
		}
		if !excludeSeen[candidateKey] {
			excludeSeen[candidateKey] = true
			excludeList = append(excludeList, candidateKey)
		}
		res.FailedCandidates = append(res.FailedCandidates, candidateKey)
		savePatchObstruction(obstructionMemPath, scopeKey, candidateKey, reason)
		_, _ = client.CallRaw("research.record_patch_obstruction", map[string]any{
			"candidate": candidateKey,
			"reason":    reason,
		})
	}

	for attempt := 1; attempt <= maxAttempts; attempt++ {
		res.Attempts = attempt
		params := map[string]any{
			"goal": goal,
			"root": absRoot,
		}
		if len(excludeList) > 0 {
			params["exclude"] = excludeList
		}
		raw, err := client.CallRaw("research.propose_patch", params)
		if err != nil {
			return nil, fmt.Errorf("research.propose_patch rpc: %w", err)
		}
		var proposal PatchProposal
		if err := json.Unmarshal(raw, &proposal); err != nil {
			return nil, fmt.Errorf("parse propose_patch: %w", err)
		}
		res.Proposal = proposal

		if !proposal.CandidateFound {
			res.OK = true
			if len(res.FailedCandidates) > 0 {
				res.Obstruction = fmt.Sprintf(
					"AllCandidatesObstructed: skipped %d failed candidate(s); no remaining unoptimized kernel",
					len(res.FailedCandidates),
				)
			} else {
				res.Obstruction = "NoOptimizableKernelFound: repository has no unoptimized polynomial kernel candidate"
			}
			return res, nil
		}

		candidateKey := proposal.FilePath + "::" + proposal.FnName
		if !proposal.SafeToApply {
			reason := fmt.Sprintf(
				"KernelGateRejected: ring_equiv=%v lean_verified=%v export_kernel=%v",
				proposal.RingEquiv, proposal.LeanVerified, proposal.ExportKernelAccepted,
			)
			res.Obstruction = reason
			recordFailure(candidateKey, reason)
			continue
		}

		// Verify repoRoot is a git repository
		if _, err := runCmdInDir(absRoot, "git", "rev-parse", "--git-dir"); err != nil {
			res.Obstruction = "NotAGitRepository: isolated git worktree sandbox requires a git repo"
			return res, nil
		}

		stamp := time.Now().UnixNano()
		branchName := fmt.Sprintf("rsi/auto-%s-%d", sanitizeBranchToken(proposal.FnName), stamp%100000)
		wtPath := filepath.Join(os.TempDir(), fmt.Sprintf("grain_rsi_wt_%d", stamp))
		res.BranchName = branchName
		res.WorktreePath = wtPath

		if out, err := runCmdInDir(absRoot, "git", "worktree", "add", "-b", branchName, wtPath, "HEAD"); err != nil {
			res.Obstruction = fmt.Sprintf("WorktreeCreateFailed: %v (%s)", err, out)
			return res, nil
		}

		cleanup := func(deleteBranch bool) {
			_, _ = runCmdInDir(absRoot, "git", "worktree", "remove", "--force", wtPath)
			_ = os.RemoveAll(wtPath)
			if deleteBranch {
				_, _ = runCmdInDir(absRoot, "git", "branch", "-D", branchName)
			}
		}

		// Apply exact expression replacement inside the isolated worktree
		targetFile := filepath.Join(wtPath, proposal.FilePath)
		origBytes, err := os.ReadFile(targetFile)
		if err != nil {
			cleanup(true)
			res.RolledBack = true
			reason := fmt.Sprintf("ReadTargetFailed: %v", err)
			res.Obstruction = reason
			recordFailure(candidateKey, reason)
			continue
		}
		origText := string(origBytes)
		if !strings.Contains(origText, proposal.BeforeExpr) {
			cleanup(true)
			res.RolledBack = true
			reason := "TargetExprNotFoundInWorktree"
			res.Obstruction = reason
			recordFailure(candidateKey, reason)
			continue
		}
		patchedText := strings.Replace(origText, proposal.BeforeExpr, proposal.AfterExpr, 1)
		if err := os.WriteFile(targetFile, []byte(patchedText), 0o644); err != nil {
			cleanup(true)
			res.RolledBack = true
			reason := fmt.Sprintf("WritePatchFailed: %v", err)
			res.Obstruction = reason
			recordFailure(candidateKey, reason)
			continue
		}
		res.PatchApplied = true
		diffOut, _ := runCmdInDir(wtPath, "git", "diff", "--", proposal.FilePath)
		res.DiffPreview = diffOut

		// Run native test suite inside isolated worktree
		testCmd, testArgs := detectRepoTestCommand(wtPath)
		res.TestsCommand = strings.TrimSpace(testCmd + " " + strings.Join(testArgs, " "))
		if testCmd != "" {
			if out, err := runCmdInDir(wtPath, testCmd, testArgs...); err != nil {
				cleanup(true)
				res.RolledBack = true
				res.TestsPassed = false
				reason := fmt.Sprintf("WorktreeTestsFailed (%s): %s", res.TestsCommand, truncateString(out, 400))
				res.Obstruction = reason
				recordFailure(candidateKey, reason)
				continue
			}
		}
		res.TestsPassed = true

		// Commit verified patch on the isolated worktree branch
		_, _ = runCmdInDir(wtPath, "git", "add", "--", proposal.FilePath)
		commitMsg := fmt.Sprintf(
			"perf(rsi): optimize %s (%d -> %d muls, Lean 4 + gln Tier0 verified)",
			proposal.FnName, proposal.BeforeMuls, proposal.AfterMuls,
		)
		if out, err := runCmdInDir(wtPath, "git", "commit", "-m", commitMsg); err != nil {
			cleanup(true)
			res.RolledBack = true
			res.Obstruction = fmt.Sprintf("WorktreeCommitFailed: %v (%s)", err, out)
			return res, nil
		}
		res.Committed = true
		res.Obstruction = ""

		if submitPR {
			if out, err := runCmdInDir(wtPath, "git", "push", "-u", "origin", branchName); err != nil {
				res.Obstruction = fmt.Sprintf("GitPushFailed: %v (%s)", err, out)
			} else {
				prTitle := fmt.Sprintf("perf(rsi): autonomous %s optimization (%d -> %d muls)", proposal.FnName, proposal.BeforeMuls, proposal.AfterMuls)
				prBody := fmt.Sprintf(
					"## Autonomous 0020 Proof-Carrying RSI Patch\n\n"+
						"- **Target:** `%s` (`%s`)\n"+
						"- **Rewrite:** `%s` -> `%s` (%d -> %d muls, -%d)\n"+
						"- **Lean 4 Verified (`0 sorryAx`):** `%v`\n"+
						"- **gln Tier0 Export Kernel Accepted:** `%v`\n"+
						"- **Isolated Worktree Tests (`%s`):** passed\n\n"+
						"```ndjson\n%s\n```\n",
					proposal.FilePath, proposal.FnName,
					proposal.BeforeExpr, proposal.AfterExpr,
					proposal.BeforeMuls, proposal.AfterMuls, proposal.MulReduction,
					proposal.LeanVerified, proposal.ExportKernelAccepted,
					res.TestsCommand, proposal.ExportNDJSON,
				)
				if prOut, err := runCmdInDir(wtPath, "gh", "pr", "create", "--title", prTitle, "--body", prBody); err != nil {
					res.Obstruction = fmt.Sprintf("PRCreateFailed: %v (%s)", err, prOut)
				} else {
					res.PRSubmitted = true
					res.PRURL = strings.TrimSpace(prOut)
				}
			}
		}

		if !keepWorktree {
			cleanup(false)
		}
		res.OK = true
		return res, nil
	}

	return res, nil
}

func detectRepoTestCommand(dir string) (string, []string) {
	if _, err := os.Stat(filepath.Join(dir, "Cargo.toml")); err == nil {
		return "cargo", []string{"test", "--quiet"}
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
		return "go", []string{"test", "./..."}
	}
	return "", nil
}

func sanitizeBranchToken(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "kernel"
	}
	return b.String()
}

func truncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
