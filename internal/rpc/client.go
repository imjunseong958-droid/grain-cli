package rpc

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
)

const (
	VersionSerial   = "grain-cli-0019"
	ProtocolVersion = "grain-rpc/0017"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Dynamics struct {
	PatchCount    int     `json:"patch_count"`
	RetrievalHits int     `json:"retrieval_hits"`
	MeanEntropy   float64 `json:"mean_entropy"`
	MaxNormSq     float64 `json:"max_norm_sq"`
	H1Obstruction float64 `json:"h1_obstruction"`
}

type ChatSendResult struct {
	Reply        Message   `json:"reply"`
	HistoryLen   int       `json:"history_len"`
	KvCacheBytes int       `json:"kv_cache_bytes"`
	Dynamics     *Dynamics `json:"dynamics,omitempty"`
}

type ChatHistoryResult struct {
	Messages []Message `json:"messages"`
}

type request struct {
	JSONRPC string `json:"jsonrpc"`
	ID      uint64 `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// Client speaks NDJSON JSON-RPC 2.0 to graind over stdio, Unix socket, or TCP.
type Client struct {
	mu      sync.Mutex
	nextID  atomic.Uint64
	reader  *bufio.Reader
	writer  io.WriteCloser
	closer  io.Closer
	cmd     *exec.Cmd
	encoder *json.Encoder
}

func newClient(r io.Reader, w io.WriteCloser, closer io.Closer, cmd *exec.Cmd) *Client {
	return &Client{
		reader:  bufio.NewReader(r),
		writer:  w,
		closer:  closer,
		cmd:     cmd,
		encoder: json.NewEncoder(w),
	}
}

func DialUnix(socketPath string) (*Client, error) {
	conn, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, err
	}
	return newClient(conn, conn, conn, nil), nil
}

func DialTCP(addr string) (*Client, error) {
	conn, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, err
	}
	return newClient(conn, conn, conn, nil), nil
}

func SpawnStdio(graindBin string) (*Client, error) {
	cmd := exec.Command(graindBin, "stdio")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, err
	}
	return newClient(stdout, stdin, stdin, cmd), nil
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	if c.closer != nil {
		err = c.closer.Close()
	}
	if c.cmd != nil {
		_ = c.cmd.Wait()
	}
	return err
}

func (c *Client) CallRaw(method string, params any) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	id := c.nextID.Add(1)
	if err := c.encoder.Encode(request{
		JSONRPC: "2.0",
		ID:      id,
		Method:  method,
		Params:  params,
	}); err != nil {
		return nil, fmt.Errorf("encode %s: %w", method, err)
	}

	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("read %s response: %w", method, err)
	}

	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, fmt.Errorf("decode %s response: %w", method, err)
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("rpc error %d: %s", resp.Error.Code, resp.Error.Message)
	}
	return resp.Result, nil
}

func (c *Client) ChatSend(message string) (ChatSendResult, error) {
	raw, err := c.CallRaw("chat.send", map[string]string{"message": message})
	if err != nil {
		return ChatSendResult{}, err
	}
	var res ChatSendResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ChatSendResult{}, err
	}
	return res, nil
}

// ChatStream sends a message via `chat.stream`, invoking onDelta for each streamed
// token/chunk notification before returning the final ChatSendResult. Falls back to
// `chat.send` automatically if the connected daemon does not implement `chat.stream`.
func (c *Client) ChatStream(message string, onDelta func(string)) (ChatSendResult, error) {
	c.mu.Lock()
	id := c.nextID.Add(1)
	if err := c.encoder.Encode(request{
		JSONRPC: "2.0",
		ID:      id,
		Method:  "chat.stream",
		Params:  map[string]string{"message": message},
	}); err != nil {
		c.mu.Unlock()
		return ChatSendResult{}, fmt.Errorf("encode chat.stream: %w", err)
	}

	for {
		line, err := c.reader.ReadBytes('\n')
		if err != nil {
			c.mu.Unlock()
			return ChatSendResult{}, fmt.Errorf("read chat.stream: %w", err)
		}
		var resp response
		if err := json.Unmarshal(line, &resp); err != nil {
			c.mu.Unlock()
			return ChatSendResult{}, fmt.Errorf("decode chat.stream: %w", err)
		}
		if resp.Method == "chat.delta" && len(resp.Params) > 0 {
			var p struct {
				Delta string `json:"delta"`
			}
			if json.Unmarshal(resp.Params, &p) == nil && p.Delta != "" && onDelta != nil {
				onDelta(p.Delta)
			}
			continue
		}
		if resp.Error != nil {
			c.mu.Unlock()
			// Method not found (-32601) -> graceful fallback to chat.send
			if resp.Error.Code == -32601 || strings.Contains(resp.Error.Message, "unknown method") {
				return c.ChatSend(message)
			}
			return ChatSendResult{}, fmt.Errorf("rpc error %d: %s", resp.Error.Code, resp.Error.Message)
		}
		c.mu.Unlock()
		var res ChatSendResult
		if err := json.Unmarshal(resp.Result, &res); err != nil {
			return ChatSendResult{}, err
		}
		return res, nil
	}
}

func (c *Client) ChatHistory() (ChatHistoryResult, error) {
	raw, err := c.CallRaw("chat.history", nil)
	if err != nil {
		return ChatHistoryResult{}, err
	}
	var res ChatHistoryResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return ChatHistoryResult{}, err
	}
	return res, nil
}

func (c *Client) ChatReset() error {
	_, err := c.CallRaw("chat.reset", nil)
	return err
}

func (c *Client) SearchIngest(id, text string) (json.RawMessage, error) {
	return c.CallRaw("search.ingest", map[string]string{"id": id, "text": text})
}

func (c *Client) SearchQuery(query string) (json.RawMessage, error) {
	return c.CallRaw("search.query", map[string]any{"query": query, "max_hits": 4})
}

func (c *Client) ModelInfo() (json.RawMessage, error) {
	return c.CallRaw("model.info", nil)
}
