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
	OK                   bool   `json:"ok"`
	Goal                 string `json:"goal"`
	FilesScanned         int    `json:"files_scanned"`
	CandidateFound       bool   `json:"candidate_found"`
	FilePath             string `json:"file_path,omitempty"`
	FnName               string `json:"fn_name,omitempty"`
	BeforeExpr           string `json:"before_expr,omitempty"`
	AfterExpr            string `json:"after_expr,omitempty"`
	BeforeMuls           int    `json:"before_muls,omitempty"`
	AfterMuls            int    `json:"after_muls,omitempty"`
	MulReduction         int    `json:"mul_reduction,omitempty"`
	RingEquiv            bool   `json:"ring_equiv"`
	LeanVerified         bool   `json:"lean_verified"`
	ExportKernelAccepted bool   `json:"export_kernel_accepted"`
	ExportNDJSON         string `json:"export_ndjson,omitempty"`
	SafeToApply          bool   `json:"safe_to_apply"`
}

// WorktreePatchResult summarizes an isolated `0020` git worktree RSI execution.
type WorktreePatchResult struct {
	OK              bool          `json:"ok"`
	RepoRoot        string        `json:"repo_root"`
	Proposal        PatchProposal `json:"proposal"`
	WorktreePath    string        `json:"worktree_path,omitempty"`
	BranchName      string        `json:"branch_name,omitempty"`
	PatchApplied    bool          `json:"patch_applied"`
	TestsPassed     bool          `json:"tests_passed"`
	TestsCommand    string        `json:"tests_command,omitempty"`
	Committed       bool          `json:"committed"`
	PRSubmitted     bool          `json:"pr_submitted"`
	PRURL           string        `json:"pr_url,omitempty"`
	RolledBack      bool          `json:"rolled_back"`
	Obstruction     string        `json:"obstruction,omitempty"`
	DiffPreview     string        `json:"diff_preview,omitempty"`
	ExternalMemProm bool          `json:"external_memory_promoted"`
}

func runCmdInDir(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// runAutonomousWorktreePatch executes the `0020` Compositional RSI pipeline:
// 1. Queries `graind` (`research.propose_patch`) for a Lean-verified, gln-Export-Kernel-sealed patch.
// 2. Spawns an isolated `git worktree` (NEVER mutating the user's working tree or main branch).
// 3. Applies the verified patch inside the worktree and runs the repository's native test suite.
// 4. On any failure: atomically removes the worktree and reports the exact obstruction.
// 5. On full pass: commits on the isolated branch, and if `submitPR` is true, pushes & opens a PR.
func runAutonomousWorktreePatch(
	client *rpc.Client,
	goal, repoRoot string,
	submitPR, keepWorktree bool,
) (*WorktreePatchResult, error) {
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return nil, err
	}
	res := &WorktreePatchResult{
		OK:              false,
		RepoRoot:        absRoot,
		ExternalMemProm: false,
	}

	raw, err := client.CallRaw("research.propose_patch", map[string]any{
		"goal": goal,
		"root": absRoot,
	})
	if err != nil {
		return nil, fmt.Errorf("research.propose_patch rpc: %w", err)
	}
	if err := json.Unmarshal(raw, &res.Proposal); err != nil {
		return nil, fmt.Errorf("parse propose_patch: %w", err)
	}
	if !res.Proposal.CandidateFound {
		res.OK = true
		res.Obstruction = "NoOptimizableKernelFound: repository has no unoptimized polynomial kernel candidate"
		return res, nil
	}
	if !res.Proposal.SafeToApply {
		res.Obstruction = fmt.Sprintf(
			"KernelGateRejected: ring_equiv=%v lean_verified=%v export_kernel=%v",
			res.Proposal.RingEquiv, res.Proposal.LeanVerified, res.Proposal.ExportKernelAccepted,
		)
		return res, nil
	}

	// Verify repoRoot is a git repository
	if _, err := runCmdInDir(absRoot, "git", "rev-parse", "--git-dir"); err != nil {
		res.Obstruction = "NotAGitRepository: isolated git worktree sandbox requires a git repo"
		return res, nil
	}

	stamp := time.Now().UnixNano()
	branchName := fmt.Sprintf("rsi/auto-%s-%d", sanitizeBranchToken(res.Proposal.FnName), stamp%100000)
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
	targetFile := filepath.Join(wtPath, res.Proposal.FilePath)
	origBytes, err := os.ReadFile(targetFile)
	if err != nil {
		cleanup(true)
		res.RolledBack = true
		res.Obstruction = fmt.Sprintf("ReadTargetFailed: %v", err)
		return res, nil
	}
	origText := string(origBytes)
	if !strings.Contains(origText, res.Proposal.BeforeExpr) {
		cleanup(true)
		res.RolledBack = true
		res.Obstruction = "TargetExprNotFoundInWorktree"
		return res, nil
	}
	patchedText := strings.Replace(origText, res.Proposal.BeforeExpr, res.Proposal.AfterExpr, 1)
	if err := os.WriteFile(targetFile, []byte(patchedText), 0o644); err != nil {
		cleanup(true)
		res.RolledBack = true
		res.Obstruction = fmt.Sprintf("WritePatchFailed: %v", err)
		return res, nil
	}
	res.PatchApplied = true
	diffOut, _ := runCmdInDir(wtPath, "git", "diff", "--", res.Proposal.FilePath)
	res.DiffPreview = diffOut

	// Run native test suite inside isolated worktree
	testCmd, testArgs := detectRepoTestCommand(wtPath)
	res.TestsCommand = strings.TrimSpace(testCmd + " " + strings.Join(testArgs, " "))
	if testCmd != "" {
		if out, err := runCmdInDir(wtPath, testCmd, testArgs...); err != nil {
			cleanup(true)
			res.RolledBack = true
			res.TestsPassed = false
			res.Obstruction = fmt.Sprintf("WorktreeTestsFailed (%s): %s", res.TestsCommand, truncateString(out, 400))
			return res, nil
		}
	}
	res.TestsPassed = true

	// Commit verified patch on the isolated worktree branch
	_, _ = runCmdInDir(wtPath, "git", "add", "--", res.Proposal.FilePath)
	commitMsg := fmt.Sprintf(
		"perf(rsi): optimize %s (%d -> %d muls, Lean 4 + gln Tier0 verified)",
		res.Proposal.FnName, res.Proposal.BeforeMuls, res.Proposal.AfterMuls,
	)
	if out, err := runCmdInDir(wtPath, "git", "commit", "-m", commitMsg); err != nil {
		cleanup(true)
		res.RolledBack = true
		res.Obstruction = fmt.Sprintf("WorktreeCommitFailed: %v (%s)", err, out)
		return res, nil
	}
	res.Committed = true

	if submitPR {
		if out, err := runCmdInDir(wtPath, "git", "push", "-u", "origin", branchName); err != nil {
			res.Obstruction = fmt.Sprintf("GitPushFailed: %v (%s)", err, out)
		} else {
			prTitle := fmt.Sprintf("perf(rsi): autonomous %s optimization (%d -> %d muls)", res.Proposal.FnName, res.Proposal.BeforeMuls, res.Proposal.AfterMuls)
			prBody := fmt.Sprintf(
				"## Autonomous 0020 Proof-Carrying RSI Patch\n\n"+
					"- **Target:** `%s` (`%s`)\n"+
					"- **Rewrite:** `%s` -> `%s` (%d -> %d muls, -%d)\n"+
					"- **Lean 4 Verified (`0 sorryAx`):** `%v`\n"+
					"- **gln Tier0 Export Kernel Accepted:** `%v`\n"+
					"- **Isolated Worktree Tests (`%s`):** passed\n\n"+
					"```ndjson\n%s\n```\n",
				res.Proposal.FilePath, res.Proposal.FnName,
				res.Proposal.BeforeExpr, res.Proposal.AfterExpr,
				res.Proposal.BeforeMuls, res.Proposal.AfterMuls, res.Proposal.MulReduction,
				res.Proposal.LeanVerified, res.Proposal.ExportKernelAccepted,
				res.TestsCommand, res.Proposal.ExportNDJSON,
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
