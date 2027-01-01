package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

type ansiTheme struct {
	enabled bool
	width   int
}

func detectTheme() ansiTheme {
	w := detectTermWidth()
	if os.Getenv("NO_COLOR") != "" {
		return ansiTheme{enabled: false, width: w}
	}
	fi, err := os.Stdout.Stat()
	if err != nil {
		return ansiTheme{enabled: false, width: w}
	}
	return ansiTheme{enabled: (fi.Mode() & os.ModeCharDevice) != 0, width: w}
}

func detectTermWidth() int {
	if cols := os.Getenv("COLUMNS"); cols != "" {
		if v, err := strconv.Atoi(cols); err == nil && v >= 50 {
			return v
		}
	}
	cmd := exec.Command("stty", "size")
	if tty, err := os.Open("/dev/tty"); err == nil {
		defer tty.Close()
		cmd.Stdin = tty
		if out, err := cmd.Output(); err == nil {
			parts := strings.Fields(string(out))
			if len(parts) == 2 {
				if v, err := strconv.Atoi(parts[1]); err == nil && v >= 50 {
					return v
				}
			}
		}
	}
	return 84
}

func (t ansiTheme) boxWidth() int {
	w := t.width - 2
	if w > 92 {
		w = 92
	}
	if w < 52 {
		w = 52
	}
	return w
}

func (t ansiTheme) wrap(code, s string) string {
	if !t.enabled {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (t ansiTheme) bold(s string) string      { return t.wrap("1", s) }
func (t ansiTheme) dim(s string) string       { return t.wrap("2", s) }
func (t ansiTheme) cyan(s string) string      { return t.wrap("36", s) }
func (t ansiTheme) green(s string) string     { return t.wrap("32", s) }
func (t ansiTheme) yellow(s string) string    { return t.wrap("33", s) }
func (t ansiTheme) red(s string) string       { return t.wrap("31", s) }
func (t ansiTheme) violet(s string) string    { return t.wrap("38;5;141", s) }
func (t ansiTheme) slate(s string) string     { return t.wrap("38;5;244", s) }
func (t ansiTheme) borderCol(s string) string { return t.wrap("38;5;239", s) }
func (t ansiTheme) userBg(s string) string    { return t.wrap("38;5;255;48;5;236", s) }

func renderHeader(t ansiTheme, modelLabel string) {
	if t.enabled {
		fmt.Print("\x1b[2J\x1b[H")
	}
	bw := t.boxWidth()
	inner := bw - 2
	top := "╭" + strings.Repeat("─", inner) + "╮"
	bot := "╰" + strings.Repeat("─", inner) + "╯"

	leftPlain := fmt.Sprintf(" ◆ GRAIN   %s", modelLabel)
	rightPlain := "● Ready "
	pad := inner - len([]rune(leftPlain)) - len([]rune(rightPlain))
	if pad < 2 {
		pad = 2
	}

	fmt.Println(t.borderCol(top))
	fmt.Printf("%s %s   %s%s%s %s\n",
		t.borderCol("│"),
		t.bold(t.violet("◆ GRAIN")),
		t.slate(modelLabel),
		strings.Repeat(" ", pad),
		t.green("●")+" "+t.slate("Ready"),
		t.borderCol("│"),
	)
	fmt.Println(t.borderCol(bot))
	fmt.Println()
	fmt.Println("  " + t.bold("How can I help you today?"))
	fmt.Println("  " + t.slate("Type a message to chat, or /help for commands."))
	fmt.Println()
}

func renderUserMessage(t ansiTheme, text string) {
	fmt.Printf("  %s\n", t.bold(t.cyan("You")))
	for _, line := range strings.Split(text, "\n") {
		fmt.Printf("  %s %s\n", t.borderCol("│"), t.userBg(" "+line+" "))
	}
	fmt.Println()
}

func renderAssistantHeader(t ansiTheme) {
	fmt.Printf("  %s\n", t.bold(t.violet("◆ GRAIN")))
}

func renderAssistantBody(t ansiTheme, text string) {
	lines := strings.Split(text, "\n")
	inCode := false
	bw := t.boxWidth() - 6
	if bw < 40 {
		bw = 40
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inCode = !inCode
			if inCode {
				lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
				if lang == "" {
					lang = "code"
				}
				dashCount := bw - len(lang) - 4
				if dashCount < 4 {
					dashCount = 4
				}
				fmt.Printf("  %s\n", t.borderCol("╭─ "+lang+" "+strings.Repeat("─", dashCount)))
			} else {
				fmt.Printf("  %s\n", t.borderCol("╰"+strings.Repeat("─", bw)))
			}
			continue
		}
		if inCode {
			fmt.Printf("  %s %s\n", t.borderCol("│"), t.cyan(line))
			continue
		}
		fmt.Printf("  %s\n", line)
	}
	fmt.Println()
}

// thinkingSpinner displays an animated industry-standard "⠋ Thinking... (0.4s)" line
// until Stop() is called (e.g. when the first streamed delta or final response arrives).
type thinkingSpinner struct {
	theme   ansiTheme
	stopCh  chan struct{}
	doneCh  chan struct{}
	once    sync.Once
	started time.Time
}

func startThinking(t ansiTheme) *thinkingSpinner {
	s := &thinkingSpinner{
		theme:   t,
		stopCh:  make(chan struct{}),
		doneCh:  make(chan struct{}),
		started: time.Now(),
	}
	if !t.enabled {
		close(s.doneCh)
		return s
	}
	frames := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
	go func() {
		defer close(s.doneCh)
		ticker := time.NewTicker(80 * time.Millisecond)
		defer ticker.Stop()
		i := 0
		for {
			elapsed := time.Since(s.started).Seconds()
			fmt.Printf("\r  %s %s %s\x1b[K",
				t.violet(frames[i%len(frames)]),
				t.slate("Thinking…"),
				t.dim(fmt.Sprintf("(%.1fs)", elapsed)),
			)
			i++
			select {
			case <-s.stopCh:
				fmt.Print("\r\x1b[K")
				return
			case <-ticker.C:
			}
		}
	}()
	return s
}

func (s *thinkingSpinner) Stop() {
	s.once.Do(func() {
		close(s.stopCh)
	})
	<-s.doneCh
}

func promptComposer(t ansiTheme, scanner *bufio.Scanner) (string, bool, error) {
	bw := t.boxWidth()
	inner := bw - 2
	if t.enabled {
		fmt.Println(t.borderCol("╭" + strings.Repeat("─", inner) + "╮"))
		fmt.Printf("%s %s ", t.borderCol("│"), t.bold(t.violet("❯")))
		// Draw bottom hint below cursor and move cursor back up onto input line
		fmt.Printf("\n%s\n  %s\x1b[2A\x1b[5G",
			t.borderCol("╰"+strings.Repeat("─", inner)+"╯"),
			t.dim("Enter send · /new reset · /ingest <note> · /help · /exit"),
		)
	} else {
		fmt.Print("❯ ")
	}

	if !scanner.Scan() {
		if t.enabled {
			fmt.Print("\n\n")
		}
		return "", false, scanner.Err()
	}
	line := strings.TrimSpace(scanner.Text())
	if t.enabled {
		// Clear the 4-line composer box cleanly so conversation stays clean like a chat app
		fmt.Print("\x1b[1A\r\x1b[J")
	}
	return line, true, nil
}

func printSlashHelp(t ansiTheme) {
	fmt.Println("  " + t.bold("Commands"))
	cmds := [][2]string{
		{"/help", "Show available commands"},
		{"/new, /reset", "Start a new conversation"},
		{"/clear", "Clear the screen"},
		{"/ingest <text>", "Add a note or document to local memory"},
		{"/search <query>", "Search local memory"},
		{"/history", "Show conversation history"},
		{"/status", "Show connected model and daemon status"},
		{"/exit", "Quit GRAIN"},
	}
	for _, c := range cmds {
		fmt.Printf("  %-18s %s\n", t.cyan(c[0]), t.slate(c[1]))
	}
	fmt.Println()
}

func runChat(client *rpc.Client) error {
	t := detectTheme()
	modelLabel := "local core"
	if raw, err := client.CallRaw("grain.health", nil); err == nil {
		var h struct {
			Model *string `json:"model"`
		}
		if json.Unmarshal(raw, &h) == nil && h.Model != nil && *h.Model != "" {
			modelLabel = *h.Model
		}
	}

	renderHeader(t, modelLabel)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	docSeq := 0

	for {
		line, ok, err := promptComposer(t, scanner)
		if !ok {
			return err
		}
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
				fmt.Println("  " + t.slate("Goodbye."))
				return nil
			case "/help", "/?":
				printSlashHelp(t)
				continue
			case "/clear":
				renderHeader(t, modelLabel)
				continue
			case "/new", "/reset":
				if err := client.ChatReset(); err != nil {
					fmt.Fprintf(os.Stderr, "  %s %v\n\n", t.red("error:"), err)
					continue
				}
				renderHeader(t, modelLabel)
				fmt.Println("  " + t.green("✓") + " " + t.slate("Started a new conversation.") + "\n")
				continue
			case "/status":
				if raw, err := client.CallRaw("grain.health", nil); err == nil {
					fmt.Println("  " + t.bold("Status"))
					_ = printRawJSON(raw, true)
					fmt.Println()
				}
				continue
			case "/ingest":
				if arg == "" {
					fmt.Println("  " + t.yellow("usage: /ingest <text>") + "\n")
					continue
				}
				docSeq++
				if _, err := client.SearchIngest(fmt.Sprintf("note-%d", docSeq), arg); err != nil {
					fmt.Fprintf(os.Stderr, "  %s %v\n\n", t.red("error:"), err)
					continue
				}
				fmt.Printf("  %s %s\n\n", t.green("✓ Saved to memory:"), t.slate(arg))
				continue
			case "/search":
				if arg == "" {
					fmt.Println("  " + t.yellow("usage: /search <query>") + "\n")
					continue
				}
				raw, err := client.SearchQuery(arg)
				if err != nil {
					fmt.Fprintf(os.Stderr, "  %s %v\n\n", t.red("error:"), err)
					continue
				}
				_ = printRawJSON(raw, true)
				fmt.Println()
				continue
			case "/history":
				hist, err := client.ChatHistory()
				if err != nil {
					fmt.Fprintf(os.Stderr, "  %s %v\n\n", t.red("error:"), err)
					continue
				}
				if len(hist.Messages) == 0 {
					fmt.Println("  " + t.slate("No messages yet.") + "\n")
					continue
				}
				for _, m := range hist.Messages {
					if m.Role == "user" {
						renderUserMessage(t, m.Content)
					} else {
						renderAssistantHeader(t)
						renderAssistantBody(t, m.Content)
					}
				}
				continue
			default:
				fmt.Printf("  %s unknown command %q (type /help)\n\n", t.yellow("!"), cmd)
				continue
			}
		}

		// Render user bubble + assistant header + animated Thinking spinner
		renderUserMessage(t, line)
		renderAssistantHeader(t)
		spinner := startThinking(t)

		streamedAny := false
		var streamedBuf strings.Builder
		res, err := client.ChatStream(line, func(delta string) {
			if !streamedAny {
				spinner.Stop()
				streamedAny = true
				fmt.Print("  ")
			}
			formatted := strings.ReplaceAll(delta, "\n", "\n  ")
			fmt.Print(formatted)
			streamedBuf.WriteString(delta)
		})
		spinner.Stop()

		if err != nil {
			fmt.Fprintf(os.Stderr, "  %s %v\n\n", t.red("error:"), err)
			continue
		}

		if streamedAny {
			fmt.Print("\n\n")
		} else {
			renderAssistantBody(t, res.Reply.Content)
		}
	}
}
