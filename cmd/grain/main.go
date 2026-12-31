package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func printUsage() {
	fmt.Println("Usage:")
	fmt.Println("  grain [--socket PATH | --tcp HOST:PORT | --graind PATH] [command]")
	fmt.Println("")
	fmt.Println("Commands:")
	fmt.Println("  (default)             Interactive chat session")
	fmt.Println("  chat <message>        Send a single message")
	fmt.Println("  metal [n_tokens]      Run live Apple Silicon Metal Q4 benchmark")
	fmt.Println("  1p [n_queries]        Run live 1.07P GPU atlas query benchmark")
	fmt.Println("  prove                 Run E-Graph algebraic proof synthesis")
	fmt.Println("  version               Print CLI version")
	fmt.Println("  health                Query graind health")
	fmt.Println("  daemon <start|stop|status>")
}

func main() {
	args := os.Args[1:]
	socketPath := defaultSocket()
	tcpAddr := ""
	graindBin := ""
	useSocket := false

	var rest []string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--socket":
			if i+1 < len(args) {
				socketPath = args[i+1]
				useSocket = true
				i++
			}
		case "--tcp":
			if i+1 < len(args) {
				tcpAddr = args[i+1]
				i++
			}
		case "--graind":
			if i+1 < len(args) {
				graindBin = args[i+1]
				i++
			}
		default:
			rest = append(rest, args[i])
		}
	}

	if len(rest) == 0 {
		client, err := connect(socketPath, tcpAddr, graindBin, useSocket)
		if err != nil {
			fmt.Fprintf(os.Stderr, "connect error: %v\n", err)
			os.Exit(1)
		}
		defer client.Close()
		if err := runChat(client); err != nil {
			fmt.Fprintf(os.Stderr, "chat error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	switch rest[0] {
	case "version", "--version", "-V":
		fmt.Printf("%s (%s)\n", rpc.VersionSerial, rpc.ProtocolVersion)
	case "help", "--help", "-h":
		printUsage()
	case "daemon":
		if err := handleDaemon(rest[1:], graindBin, socketPath); err != nil {
			fmt.Fprintf(os.Stderr, "daemon error: %v\n", err)
			os.Exit(1)
		}
	case "health":
		client, err := connect(socketPath, tcpAddr, graindBin, useSocket)
		if err != nil {
			fmt.Fprintf(os.Stderr, "connect error: %v\n", err)
			os.Exit(1)
		}
		defer client.Close()
		raw, err := client.CallRaw("grain.health", nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "health error: %v\n", err)
			os.Exit(1)
		}
		if err := printRawJSON(raw, true); err != nil {
			fmt.Fprintf(os.Stderr, "format error: %v\n", err)
			os.Exit(1)
		}
	case "metal":
		client, err := connect(socketPath, tcpAddr, graindBin, useSocket)
		if err != nil {
			fmt.Fprintf(os.Stderr, "connect error: %v\n", err)
			os.Exit(1)
		}
		defer client.Close()
		raw, err := client.MetalInferQ4(100)
		if err != nil {
			fmt.Fprintf(os.Stderr, "metal error: %v\n", err)
			os.Exit(1)
		}
		_ = printRawJSON(raw, true)
	case "1p":
		client, err := connect(socketPath, tcpAddr, graindBin, useSocket)
		if err != nil {
			fmt.Fprintf(os.Stderr, "connect error: %v\n", err)
			os.Exit(1)
		}
		defer client.Close()
		raw, err := client.MetalQuery1P(1000)
		if err != nil {
			fmt.Fprintf(os.Stderr, "1p error: %v\n", err)
			os.Exit(1)
		}
		_ = printRawJSON(raw, true)
	case "prove":
		client, err := connect(socketPath, tcpAddr, graindBin, useSocket)
		if err != nil {
			fmt.Fprintf(os.Stderr, "connect error: %v\n", err)
			os.Exit(1)
		}
		defer client.Close()
		raw, err := client.EgraphProve(2048)
		if err != nil {
			fmt.Fprintf(os.Stderr, "prove error: %v\n", err)
			os.Exit(1)
		}
		_ = printRawJSON(raw, true)
	case "chat":
		client, err := connect(socketPath, tcpAddr, graindBin, useSocket)
		if err != nil {
			fmt.Fprintf(os.Stderr, "connect error: %v\n", err)
			os.Exit(1)
		}
		defer client.Close()
		if len(rest) == 1 {
			if err := runChat(client); err != nil {
				fmt.Fprintf(os.Stderr, "chat error: %v\n", err)
				os.Exit(1)
			}
			return
		}
		res, err := client.ChatSend(strings.Join(rest[1:], " "))
		if err != nil {
			fmt.Fprintf(os.Stderr, "chat error: %v\n", err)
			os.Exit(1)
		}
		fmt.Println(res.Reply.Content)
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", rest[0])
		printUsage()
		os.Exit(2)
	}
}
