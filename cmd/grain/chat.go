package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func runChat(client *rpc.Client) error {
	modelLabel := "no model loaded"
	if raw, err := client.CallRaw("grain.health", nil); err == nil {
		var h struct {
			Model *string `json:"model"`
		}
		if json.Unmarshal(raw, &h) == nil && h.Model != nil && *h.Model != "" {
			modelLabel = *h.Model
		}
	}

	fmt.Printf("grain %s (%s) · %s\n", rpc.VersionSerial, rpc.ProtocolVersion, modelLabel)
	fmt.Println("Commands: /ingest <fact>, /search <query>, /mode <llg_zero_kv|standard_gqa>, /prune <0.7>, /reset, /exit")

	scanner := bufio.NewScanner(os.Stdin)
	docSeq := 0
	for {
		fmt.Print("\n> ")
		if !scanner.Scan() {
			return scanner.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "/ingest ") {
			text := strings.TrimSpace(strings.TrimPrefix(line, "/ingest "))
			docSeq++
			raw, err := client.SearchIngest(fmt.Sprintf("user-%d", docSeq), text)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			fmt.Printf("(indexed: %s)\n", string(raw))
			continue
		}
		if strings.HasPrefix(line, "/search ") {
			q := strings.TrimSpace(strings.TrimPrefix(line, "/search "))
			raw, err := client.SearchQuery(q)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			_ = printRawJSON(raw, true)
			continue
		}
		if strings.HasPrefix(line, "/mode ") {
			m := strings.TrimSpace(strings.TrimPrefix(line, "/mode "))
			raw, err := client.ModelSetMode(m)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			fmt.Printf("(mode: %s)\n", string(raw))
			continue
		}
		if strings.HasPrefix(line, "/prune ") {
			valStr := strings.TrimSpace(strings.TrimPrefix(line, "/prune "))
			ratio, err := strconv.ParseFloat(valStr, 64)
			if err != nil {
				fmt.Fprintf(os.Stderr, "invalid ratio: %v\n", err)
				continue
			}
			raw, err := client.ModelPruneMlp(ratio)
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			fmt.Printf("(pruned: %s)\n", string(raw))
			continue
		}

		switch line {
		case "/exit", "/quit":
			return nil
		case "/reset":
			if err := client.ChatReset(); err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			fmt.Println("(history cleared)")
			continue
		case "/history":
			hist, err := client.ChatHistory()
			if err != nil {
				fmt.Fprintf(os.Stderr, "error: %v\n", err)
				continue
			}
			for _, m := range hist.Messages {
				fmt.Printf("[%s] %s\n", m.Role, m.Content)
			}
			continue
		}

		res, err := client.ChatSend(line)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			continue
		}
		fmt.Println(res.Reply.Content)
	}
}
