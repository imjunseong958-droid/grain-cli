package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

// GhToolResult is the structured JSON output of an allowlisted GitHub CLI action.
type GhToolResult struct {
	OK     bool            `json:"ok"`
	Action string          `json:"action"`
	Repo   string          `json:"repo,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
	Text   string          `json:"text,omitempty"`
	Error  string          `json:"error,omitempty"`
}

func runGhCommand(args []string) ([]byte, error) {
	ghPath, err := exec.LookPath("gh")
	if err != nil {
		return nil, fmt.Errorf("gh CLI not found in PATH (install GitHub CLI from https://cli.github.com)")
	}
	cmd := exec.Command(ghPath, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("gh %s: %s", strings.Join(args, " "), msg)
	}
	return stdout.Bytes(), nil
}

func executeGhAction(action, repo, query, state, title, body string, limit int) (*GhToolResult, error) {
	if !rpc.IsAllowedGhAction(action) {
		return nil, fmt.Errorf("disallowed gh action %q (allowed: status|issues|prs|search-repos|search-code|issue-create)", action)
	}
	if limit < 1 {
		limit = 10
	}
	if limit > 30 {
		limit = 30
	}
	if state == "" {
		state = "open"
	}

	var args []string
	expectJSON := true

	switch action {
	case "status":
		args = []string{"auth", "status"}
		expectJSON = false
	case "issues":
		args = []string{"issue", "list", "--state", state, "--limit", strconv.Itoa(limit), "--json", "number,title,state,url,labels,updatedAt"}
		if repo != "" {
			args = append(args, "--repo", repo)
		}
	case "prs":
		args = []string{"pr", "list", "--state", state, "--limit", strconv.Itoa(limit), "--json", "number,title,state,url,headRefName,updatedAt"}
		if repo != "" {
			args = append(args, "--repo", repo)
		}
	case "search-repos":
		if strings.TrimSpace(query) == "" {
			return nil, fmt.Errorf("--query is required for search-repos")
		}
		args = []string{"search", "repos", query, "--limit", strconv.Itoa(limit), "--json", "fullName,description,url,stargazersCount,language"}
	case "search-code":
		if strings.TrimSpace(query) == "" {
			return nil, fmt.Errorf("--query is required for search-code")
		}
		args = []string{"search", "code", query, "--limit", strconv.Itoa(limit), "--json", "path,repository,url"}
		if repo != "" {
			args = append(args, "--repo", repo)
		}
	case "issue-create":
		if strings.TrimSpace(title) == "" {
			return nil, fmt.Errorf("--title is required for issue-create")
		}
		args = []string{"issue", "create", "--title", title, "--body", body}
		if repo != "" {
			args = append(args, "--repo", repo)
		}
		expectJSON = false
	}

	out, err := runGhCommand(args)
	if err != nil {
		return &GhToolResult{
			OK:     false,
			Action: action,
			Repo:   repo,
			Error:  err.Error(),
		}, nil
	}

	res := &GhToolResult{
		OK:     true,
		Action: action,
		Repo:   repo,
	}
	if expectJSON && json.Valid(out) {
		res.Data = json.RawMessage(bytes.TrimSpace(out))
	} else {
		res.Text = strings.TrimSpace(string(out))
	}
	return res, nil
}

func handleGh(subArgs []string, pretty bool) error {
	if len(subArgs) == 0 {
		return fmt.Errorf("usage: grain gh <status|issues|prs|search-repos|search-code|issue-create> [--repo owner/name] [--query \"...\"] [--limit 10]")
	}
	action := subArgs[0]
	fs := flag.NewFlagSet("gh "+action, flag.ContinueOnError)
	repo := fs.String("repo", "", "target repository (owner/name)")
	query := fs.String("query", "", "search query for search-repos or search-code")
	state := fs.String("state", "open", "issue/pr state (open|closed|all)")
	limit := fs.Int("limit", 10, "max items (1..30)")
	title := fs.String("title", "", "issue title for issue-create")
	body := fs.String("body", "", "issue body for issue-create")
	if err := fs.Parse(subArgs[1:]); err != nil {
		return err
	}
	res, err := executeGhAction(action, *repo, *query, *state, *title, *body, *limit)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return err
	}
	return printRawJSON(raw, pretty)
}
