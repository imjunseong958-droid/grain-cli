package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

// handleRepl runs a persistent-session Zero-KV interactive REPL over a single graind connection.
func handleRepl(client *rpc.Client, pretty bool) error {
	fmt.Fprintf(os.Stderr, "grain repl (%s · %s) — type 'help', 'verify', 'version', 'cluster', 'multimodal', 'rsi', 'rpc <method> [json]', or 'exit'\n",
		rpc.CLIVersionSerial, rpc.ProtocolVersion)
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Fprint(os.Stderr, "grain> ")
		if !scanner.Scan() {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "exit" || line == "quit" {
			break
		}
		if line == "help" {
			fmt.Fprintln(os.Stderr, "commands: version | health | verify | core-retrieve | core-rsi | cluster | multimodal | rsi | rpc <method> [json] | exit")
			continue
		}
		parts := strings.Fields(line)
		var method string
		var params any
		switch parts[0] {
		case "version":
			method = "grain.version"
		case "health", "ping":
			method = "grain.health"
		case "verify":
			method = "grain.verify_all"
		case "core-retrieve":
			method = "core.retrieve_specialize"
		case "core-rsi":
			method = "core.rsi_self_rewrite"
		case "cluster":
			method = "cluster.consensus"
			params = map[string]any{"msg": []int{17, 42, 108, 255}, "corrupt_indices": []int{1, 6}}
		case "multimodal":
			method = "multimodal.step"
			params = map[string]any{"text": "repl multimodal fusion", "audio_freq_hz": 137.4285}
		case "rsi":
			method = "rsi.certify"
			params = map[string]any{"prev_passed": 34}
		case "rpc":
			if len(parts) < 2 {
				fmt.Fprintln(os.Stderr, "usage: rpc <method> ['<json-params>']")
				continue
			}
			method = parts[1]
			if len(parts) >= 3 {
				rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "rpc"), " "))
				rest = strings.TrimSpace(strings.TrimPrefix(rest, method))
				var p any
				if err := json.Unmarshal([]byte(rest), &p); err != nil {
					fmt.Fprintf(os.Stderr, "invalid json params: %v\n", err)
					continue
				}
				params = p
			}
		default:
			fmt.Fprintf(os.Stderr, "unknown repl command %q (type 'help')\n", parts[0])
			continue
		}
		raw, err := client.CallRaw(method, params)
		if err != nil {
			fmt.Fprintf(os.Stderr, "error: %v\n", err)
			continue
		}
		if err := printRawJSON(raw, pretty); err != nil {
			fmt.Fprintf(os.Stderr, "format error: %v\n", err)
		}
	}
	return scanner.Err()
}
