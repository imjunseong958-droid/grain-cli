// Package rpc implements the zero-dependency NDJSON JSON-RPC 2.0 client (`grain-rpc/0000`)
// connecting `grain-cli` to the `graind` Rust runtime daemon over stdio, Unix sockets, or TCP.
package rpc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os/exec"
	"sync"
)

const (
	CLIVersionSerial = "grain-cli-0016"
	EngineTarget     = "grain-cog-0016"
	ProtocolVersion  = "grain-rpc/0016"
)

// ClampTreeDepth clamps Poincaré tree depth into [1, 10] (matching Lean 4 GrainCliProofs & grain-cog).
func ClampTreeDepth(d int) int {
	if d < 1 {
		return 1
	}
	if d > 10 {
		return 10
	}
	return d
}

// ClampChebDegree clamps Chebyshev spectral degree into [4, 256] (matching Lean 4 GrainCliProofs & grain-cog).
func ClampChebDegree(deg int) int {
	if deg < 4 {
		return 4
	}
	if deg > 256 {
		return 256
	}
	return deg
}

// IsValidBurnsideKind validates Burnside symmetry targets (matching Lean 4 GrainCliProofs & grain-cog).
func IsValidBurnsideKind(kind string) bool {
	switch kind {
	case "necklace", "cube", "graph":
		return true
	default:
		return false
	}
}

// ClampSweRounds clamps SWE localization rounds into [1, 5] (matching Lean 4 & grain-cog).
func ClampSweRounds(r int) int {
	if r < 1 {
		return 1
	}
	if r > 5 {
		return 5
	}
	return r
}

// ClampTapChannels clamps TAP-LLB channels into [8, 2048] (matching Lean 4 & grain-cog).
func ClampTapChannels(c int) int {
	if c < 8 {
		return 8
	}
	if c > 2048 {
		return 2048
	}
	return c
}

// ClampTapSteps clamps TAP-LLB steps into [1, 128] (matching Lean 4 & grain-cog).
func ClampTapSteps(k int) int {
	if k < 1 {
		return 1
	}
	if k > 128 {
		return 128
	}
	return k
}

// IsAllowedVerifierKind validates verifier allowlist (matching Lean 4 GrainCliProofs & grain-cog).
func IsAllowedVerifierKind(kind string) bool {
	switch kind {
	case "cargo_test", "cargo_clippy", "go_test", "go_vet", "lean_build":
		return true
	default:
		return false
	}
}

// ClampLoopSteps clamps autonomous SWE loop steps into [1, 8] (matching Lean 4 & grain-cog).
func ClampLoopSteps(s int) int {
	if s < 1 {
		return 1
	}
	if s > 8 {
		return 8
	}
	return s
}

// CanPromoteRSI checks the monotone zero-SGD/zero-KV RSI promotion gate (matching Lean 4 & grain-cog).
func CanPromoteRSI(prevPassed, currPassed int, sgdSteps, kvBytes uint64) bool {
	return prevPassed <= currPassed && sgdSteps == 0 && kvBytes == 0
}

// IsValidCommandGroup validates top-level CLI domain commands (matching Lean 4 GrainCliProofs).
func IsValidCommandGroup(cmd string) bool {
	switch cmd {
	case "version", "ping", "health", "verify", "daemon", "repl", "chat",
		"papers", "gh", "research", "core", "arxiv",
		"agent", "multimodal", "rsi", "cluster", "swarm", "verifier", "kernel", "swe", "pcwc",
		"router", "grounding", "memory", "causal", "percept", "compiler",
		"fock", "site", "port", "audio", "physics", "vision", "lang", "sym", "prover",
		"geo", "alg", "logic", "mem", "rpc":
		return true
	default:
		return false
	}
}

// IsAllowedPaperSource validates multi-source open academic literature sources (matching Lean 4).
func IsAllowedPaperSource(source string) bool {
	switch source {
	case "all", "arxiv", "openalex", "epmc", "s2":
		return true
	default:
		return false
	}
}

// IsAllowedGhAction validates allowlisted GitHub CLI tool actions (matching Lean 4).
func IsAllowedGhAction(action string) bool {
	switch action {
	case "status", "issues", "prs", "search-repos", "search-code", "issue-create":
		return true
	default:
		return false
	}
}

// ClampResearchRounds clamps autonomous research loop rounds into [1, 16] (matching Lean 4).
func ClampResearchRounds(r int) int {
	if r < 1 {
		return 1
	}
	if r > 16 {
		return 16
	}
	return r
}

// IsValidTransport validates wire transport modes (`stdio`, `unix`, `tcp`).
func IsValidTransport(t string) bool {
	switch t {
	case "stdio", "unix", "tcp":
		return true
	default:
		return false
	}
}

// RPCError represents a JSON-RPC 2.0 error returned by `graind`.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("grain-rpc error %d: %s", e.Code, e.Message)
}

type requestEnvelope struct {
	JSONRPC string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type responseEnvelope struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *RPCError       `json:"error"`
}

// Client is a concurrency-safe NDJSON JSON-RPC 2.0 client.
type Client struct {
	mu      sync.Mutex
	nextID  uint64
	writer  io.Writer
	reader  *bufio.Reader
	closers []func() error
}

// NewClient wraps an arbitrary bidirectional stream (used by Unix, TCP, stdio, and unit tests).
func NewClient(r io.Reader, w io.Writer, closers ...func() error) *Client {
	return &Client{
		reader:  bufio.NewReaderSize(r, 64*1024),
		writer:  w,
		closers: closers,
	}
}

// DialUnix connects to a running `graind serve --socket <path>` daemon.
func DialUnix(socketPath string) (*Client, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("dial graind unix socket %q: %w", socketPath, err)
	}
	return NewClient(conn, conn, conn.Close), nil
}

// DialTCP connects to a running `graind serve --tcp <addr>` daemon.
func DialTCP(addr string) (*Client, error) {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial graind tcp %q: %w", addr, err)
	}
	return NewClient(conn, conn, conn.Close), nil
}

// SpawnStdio launches `graind stdio` as a child subprocess and binds its stdin/stdout.
func SpawnStdio(graindBin string) (*Client, error) {
	cmd := exec.Command(graindBin, "stdio")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("graind stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("graind stdout pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start graind (%q): %w", graindBin, err)
	}
	return NewClient(stdout, stdin, stdin.Close, cmd.Wait), nil
}

// Close shuts down the underlying transport cleanly.
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var firstErr error
	for _, fn := range c.closers {
		if err := fn(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	c.closers = nil
	return firstErr
}

// CallRaw invokes a JSON-RPC 2.0 method and returns the raw JSON result payload.
func (c *Client) CallRaw(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if params == nil {
		params = map[string]any{}
	}
	c.nextID++
	req := requestEnvelope{
		JSONRPC: "2.0",
		ID:      c.nextID,
		Method:  method,
		Params:  params,
	}
	payload, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	payload = append(payload, '\n')
	if _, err := c.writer.Write(payload); err != nil {
		return nil, fmt.Errorf("write request: %w", err)
	}
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	var resp responseEnvelope
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("unmarshal response: %w", err)
	}
	if resp.Error != nil {
		return nil, resp.Error
	}
	if len(resp.Result) == 0 {
		return nil, errors.New("empty JSON-RPC result")
	}
	return resp.Result, nil
}

// Call invokes a JSON-RPC 2.0 method and decodes the result into `out`.
func (c *Client) Call(method string, params any, out any) error {
	raw, err := c.CallRaw(method, params)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("decode %s result: %w", method, err)
	}
	return nil
}
