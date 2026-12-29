package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func runChat(client *rpc.Client) error {
	fmt.Printf("grain %s (%s)\n", rpc.VersionSerial, rpc.ProtocolVersion)
	fmt.Println("Type a message, /reset to clear history, or /exit to quit.")

	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\n> ")
		if !scanner.Scan() {
			return scanner.Err()
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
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
