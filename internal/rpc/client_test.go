package rpc

import (
	"bufio"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestClientRoundTrip(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	go func() {
		r := bufio.NewReader(c2)
		w := json.NewEncoder(c2)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			var req request
			if err := json.Unmarshal(line, &req); err != nil {
				return
			}
			switch req.Method {
			case "chat.send":
				_ = w.Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"reply":       map[string]string{"role": "assistant", "content": "ok"},
						"history_len": 2,
					},
				})
			case "chat.stream":
				_ = w.Encode(map[string]any{
					"jsonrpc": "2.0",
					"method":  "chat.delta",
					"params":  map[string]string{"delta": "hel"},
				})
				_ = w.Encode(map[string]any{
					"jsonrpc": "2.0",
					"method":  "chat.delta",
					"params":  map[string]string{"delta": "lo"},
				})
				_ = w.Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result": map[string]any{
						"reply":       map[string]string{"role": "assistant", "content": "hello"},
						"history_len": 2,
					},
				})
			case "chat.reset":
				_ = w.Encode(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]bool{"reset": true},
				})
			}
		}
	}()

	client := newClient(c1, c1, c1, nil)
	res, err := client.ChatSend("hi")
	if err != nil {
		t.Fatalf("ChatSend failed: %v", err)
	}
	if res.Reply.Content != "ok" || res.HistoryLen != 2 {
		t.Fatalf("unexpected ChatSend result: %+v", res)
	}

	var streamed strings.Builder
	sres, err := client.ChatStream("hi", func(d string) {
		streamed.WriteString(d)
	})
	if err != nil {
		t.Fatalf("ChatStream failed: %v", err)
	}
	if streamed.String() != "hello" || sres.Reply.Content != "hello" {
		t.Fatalf("unexpected ChatStream result: streamed=%q final=%q", streamed.String(), sres.Reply.Content)
	}

	if err := client.ChatReset(); err != nil {
		t.Fatalf("ChatReset failed: %v", err)
	}
}
