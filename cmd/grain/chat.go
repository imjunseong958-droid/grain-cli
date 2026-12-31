package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

type ansiTheme struct {
	enabled bool
}

func detectTheme() ansiTheme {
	if os.Getenv("NO_COLOR") != "" {
		return ansiTheme{enabled: false}
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return ansiTheme{enabled: false}
	}
	return ansiTheme{enabled: (fi.Mode() & os.ModeCharDevice) != 0}
}

func (t ansiTheme) wrap(code, s string) string {
	if !t.enabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (t ansiTheme) bold(s string) string   { return t.wrap("1", s) }
func (t ansiTheme) dim(s string) string    { return t.wrap("2", s) }
func (t ansiTheme) cyan(s string) string   { return t.wrap("36", s) }
func (t ansiTheme) green(s string) string  { return t.wrap("32", s) }
func (t ansiTheme) yellow(s string) string { return t.wrap("33", s) }
func (t ansiTheme) red(s string) string    { return t.wrap("31", s) }
func (t ansiTheme) purple(s string) string { return t.wrap("35", s) }

func renderAssistantText(t ansiTheme, text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	inCode := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
			if inCode {
				lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
				if lang == "" {
					lang = "code"
				}
				out = append(out, t.dim("  ┌─ "+lang))
			} else {
				out = append(out, t.dim("  └─"))
			}
			continue
		}
		if inCode {
			out = append(out, t.dim("  │ ")+t.cyan(line))
			continue
		}
		if strings.HasPrefix(line, "[Verified]") {
			rest := strings.TrimPrefix(line, "[Verified]")
			out = append(out, "  "+t.green("✓ Verified")+rest)
			continue
		}
		out = append(out, "  "+line)
	}
	return strings.Join(out, "\n")
}

func printBanner(t ansiTheme, modelLabel, gpuLabel string) {
	border := t.dim("──────────────────────────────────────────────────────────────────")
	fmt.Println(border)
	fmt.Printf("  %s %s  %s  %s\n",
		t.bold(t.purple("◆ GRAIN")),
		t.dim(rpc.VersionSerial),
		t.cyan(modelLabel),
		t.green(gpuLabel),
	)
	fmt.Println(t.dim("  Type a message, or /help for slash commands (/metal, /1p, /ingest, /prove, /reset)"))
	fmt.Println(border)
}

func printSlashHelp(t ansiTheme) {
	fmt.Println()
	fmt.Println(t.bold("  Slash Commands"))
	cmds := [][2]string{
		{"/help", "Show this command reference"},
		{"/status", "Show loaded model, KV cache, and Metal Q4 GPU status"},
		{"/metal [n]", "Run live Apple Silicon Metal Q4 inference bench (default 100 tok)"},
		{"/1p [n]", "Run live 1.07P GPU atlas query bench (default 1000 queries)"},
		{"/ingest <text>", "Index a document/fact into live FM-Index search"},
		{"/search <query>", "Query live FM-Index memory"},
		{"/prove", "Run E-Graph algebraic proof synthesis"},
		{"/premise <goal>", "Retrieve top Lean 4 premises via OT-Boxcar"},
		{"/multihop [k]", "Run k-hop emergent compositional reasoning (default 8)"},
		{"/cocycle", "Verify Cech 1-cocycle multi-model gluing holonomy"},
		{"/video [w] [h]", "Generate 0-KV Haar wavelet video frame (default 32x32)"},
		{"/audio", "Synthesize 16kHz Constant-Q PCM16 WAV stats"},
		{"/history", "Print current conversation turns"},
		{"/reset", "Clear conversation history and reset core state"},
		{"/clear", "Clear terminal screen"},
		{"/exit", "Quit GRAIN CLI"},
	}
	for _, c := range cmds {
		fmt.Printf("  %-18s %s\n", t.cyan(c[0]), t.dim(c[1]))
	}
}

func runChat(client *rpc.Client) error {
	t := detectTheme()
	modelLabel := "no model loaded"
	if raw, err := client.CallRaw("grain.health", nil); err == nil {
		var h struct {
			Model *string `json:"model"`
		}
		if json.Unmarshal(raw, &h) == nil && h.Model != nil && *h.Model != "" {
			modelLabel = *h.Model
		}
	}
	gpuLabel := "CPU"
	if raw, err := client.MetalStatus(); err == nil {
		var m struct {
			Available bool   `json:"available"`
			Device    string `json:"device"`
		}
		if json.Unmarshal(raw, &m) == nil && m.Available {
			gpuLabel = "⚡ " + m.Device + " Metal Q4"
		}
	}

	printBanner(t, modelLabel, gpuLabel)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	docSeq := 0
	for {
		fmt.Printf("\n%s ", t.bold(t.cyan("❯")))
		if !scanner.Scan() {
			return scanner.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}

		// Slash commands
		if strings.HasPrefix(line, "/") {
			fields := strings.Fields(line)
			cmd := strings.ToLower(fields[0])
			arg := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))

			switch cmd {
			case "/exit", "/quit", "/q":
				fmt.Println(t.dim("  bye."))
				return nil
			case "/help", "/?":
				printSlashHelp(t)
				continue
			case "/clear":
				if t.enabled {
					fmt.Print("\x1b[2J\x1b[H")
				}
				printBanner(t, modelLabel, gpuLabel)
				continue
			case "/status":
				if raw, err := client.ModelInfo(); err == nil {
					fmt.Println(t.dim("  model.info:"))
					_ = printRawJSON(raw, true)
				}
				if raw, err := client.MetalStatus(); err == nil {
					fmt.Println(t.dim("  metal.status:"))
					_ = printRawJSON(raw, true)
				}
				continue
			case "/metal":
				n := 100
				if arg != "" {
					if v, err := strconv.Atoi(arg); err == nil && v > 0 {
						n = v
					}
				}
				raw, err := client.MetalInferQ4(n)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				var r struct {
					Device       string  `json:"device"`
					NTokens      int     `json:"n_tokens"`
					ElapsedMs    float64 `json:"elapsed_ms"`
					TokPerS      float64 `json:"tok_per_s"`
					KvCacheBytes int     `json:"kv_cache_bytes"`
				}
				if json.Unmarshal(raw, &r) == nil {
					fmt.Printf("  %s %s · %d tok in %.2f ms · %s · KV %d B\n",
						t.green("⚡ Metal Q4"), r.Device, r.NTokens, r.ElapsedMs,
						t.bold(fmt.Sprintf("%.1f tok/s", r.TokPerS)), r.KvCacheBytes)
				} else {
					_ = printRawJSON(raw, true)
				}
				continue
			case "/1p":
				n := 1000
				if arg != "" {
					if v, err := strconv.Atoi(arg); err == nil && v > 0 {
						n = v
					}
				}
				raw, err := client.MetalQuery1P(n)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				var r struct {
					Device     string  `json:"device"`
					NQueries   int     `json:"n_queries"`
					UsPerQuery float64 `json:"us_per_query"`
					BestExpert int     `json:"best_expert"`
				}
				if json.Unmarshal(raw, &r) == nil {
					fmt.Printf("  %s %s · %d queries · %s · top expert #%d\n",
						t.purple("◆ 1.07P Atlas"), r.Device, r.NQueries,
						t.bold(fmt.Sprintf("%.2f µs/q", r.UsPerQuery)), r.BestExpert)
				} else {
					_ = printRawJSON(raw, true)
				}
				continue
			case "/ingest":
				if arg == "" {
					fmt.Println(t.yellow("  usage: /ingest <text>"))
					continue
				}
				docSeq++
				raw, err := client.SearchIngest(fmt.Sprintf("user-%d", docSeq), arg)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				fmt.Printf("  %s %s\n", t.green("✓ indexed"), t.dim(string(raw)))
				continue
			case "/search":
				if arg == "" {
					fmt.Println(t.yellow("  usage: /search <query>"))
					continue
				}
				raw, err := client.SearchQuery(arg)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/prove":
				raw, err := client.EgraphProve(2048)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/premise":
				if arg == "" {
					arg = "banach contraction"
				}
				raw, err := client.PremiseSelect(arg, 4)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/multihop":
				hops := 8
				if arg != "" {
					if v, err := strconv.Atoi(arg); err == nil && v > 0 {
						hops = v
					}
				}
				raw, err := client.MultiHopReason(hops)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/cocycle":
				raw, err := client.CocycleVerify(8)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/video":
				w, h := 32, 32
				if len(fields) >= 3 {
					if v, err := strconv.Atoi(fields[1]); err == nil {
						w = v
					}
					if v, err := strconv.Atoi(fields[2]); err == nil {
						h = v
					}
				}
				raw, err := client.VideoGenerateFrame(w, h)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/audio":
				raw, err := client.AudioSynthesize(16000, 1600)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				continue
			case "/mode":
				raw, err := client.ModelSetMode(arg)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				fmt.Printf("  %s %s\n", t.green("✓ mode"), t.dim(string(raw)))
				continue
			case "/prune":
				ratio, err := strconv.ParseFloat(arg, 64)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s invalid ratio: %v\n", t.red("  error:"), err)
					continue
				}
				raw, err := client.ModelPruneMlp(ratio)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				fmt.Printf("  %s %s\n", t.green("✓ pruned"), t.dim(string(raw)))
				continue
			case "/reset":
				if err := client.ChatReset(); err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				fmt.Println(t.dim("  ✓ conversation history cleared"))
				continue
			case "/history":
				hist, err := client.ChatHistory()
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
					continue
				}
				for _, m := range hist.Messages {
					tag := t.cyan("you")
					if m.Role != "user" {
						tag = t.purple("grain")
					}
					fmt.Printf("  [%s] %s\n", tag, m.Content)
				}
				continue
			default:
				fmt.Printf("  %s unknown command %q (try /help)\n", t.yellow("!"), cmd)
				continue
			}
		}

		t0 := time.Now()
		res, err := client.ChatSend(line)
		elapsedMs := float64(time.Since(t0).Microseconds()) / 1000.0
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s %v\n", t.red("  error:"), err)
			continue
		}
		fmt.Println()
		fmt.Println(renderAssistantText(t, res.Reply.Content))
		meta := fmt.Sprintf("  %.1fms · KV %d B", elapsedMs, res.KvCacheBytes)
		if res.Dynamics != nil {
			meta += fmt.Sprintf(" · H¹ %.3f · FM hits %d · patches %d",
				res.Dynamics.H1Obstruction, res.Dynamics.RetrievalHits, res.Dynamics.PatchCount)
		}
		fmt.Println(t.dim(meta))
	}
}
