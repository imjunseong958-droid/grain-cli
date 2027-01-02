package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func defaultSocket() string {
	if s := os.Getenv("GRAIND_SOCKET"); s != "" {
		return s
	}
	return "/tmp/graind.sock"
}

func defaultPidFile() string {
	if s := os.Getenv("GRAIND_PID"); s != "" {
		return s
	}
	return "/tmp/graind.pid"
}

func findGraindBinary(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if env := os.Getenv("GRAIND_BIN"); env != "" {
		return env, nil
	}
	if p, err := exec.LookPath("graind"); err == nil {
		return p, nil
	}
	candidates := []string{
		"./target/release/graind",
		"./target/debug/graind",
		"../grain-engine/target/release/graind",
		"../grain-engine/target/debug/graind",
		"../grain-cog/target/release/graind",
		"../grain-cog/target/debug/graind",
		"../grain-ai/target/release/graind",
		"../grain-ai/target/debug/graind",
		"./graind",
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates,
			filepath.Join(home, "grain-engine", "target", "release", "graind"),
			filepath.Join(home, "grain-engine", "target", "debug", "graind"),
			filepath.Join(home, "grain-cog", "target", "release", "graind"),
			filepath.Join(home, "grain-cog", "target", "debug", "graind"),
			filepath.Join(home, ".local", "bin", "graind"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "graind"),
			filepath.Join(dir, "..", "..", "grain-engine", "target", "release", "graind"),
			filepath.Join(dir, "..", "..", "grain-engine", "target", "debug", "graind"),
			filepath.Join(dir, "..", "..", "grain-cog", "target", "release", "graind"),
			filepath.Join(dir, "..", "..", "grain-cog", "target", "debug", "graind"),
			filepath.Join(dir, "..", "..", "grain-ai", "target", "release", "graind"),
			filepath.Join(dir, "..", "..", "grain-ai", "target", "debug", "graind"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("graind binary not found (pass --graind PATH, set GRAIND_BIN, or build ../grain-engine)")
}

func connect(socketPath, tcpAddr, graindBin string, useSocket bool) (*rpc.Client, error) {
	if tcpAddr != "" {
		return rpc.DialTCP(tcpAddr)
	}
	if useSocket {
		return rpc.DialUnix(socketPath)
	}
	bin, err := findGraindBinary(graindBin)
	if err != nil {
		return nil, err
	}
	return rpc.SpawnStdio(bin)
}

func printRawJSON(raw json.RawMessage, pretty bool) error {
	if !pretty {
		fmt.Println(string(raw))
		return nil
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, raw, "", "  "); err != nil {
		return err
	}
	fmt.Println(buf.String())
	return nil
}

func handleDaemon(subArgs []string, graindBin, socketPath string) error {
	if len(subArgs) == 0 {
		return fmt.Errorf("usage: grain daemon <start|stop|status>")
	}
	pidFile := defaultPidFile()
	switch subArgs[0] {
	case "start":
		bin, err := findGraindBinary(graindBin)
		if err != nil {
			return err
		}
		cmd := exec.Command(bin, "serve", "--socket", socketPath)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("start graind daemon: %w", err)
		}
		_ = os.WriteFile(pidFile, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600)
		// Wait briefly for socket readiness
		for i := 0; i < 20; i++ {
			if c, err := rpc.DialUnix(socketPath); err == nil {
				_ = c.Close()
				fmt.Printf("graind started (pid=%d, socket=%s)\n", cmd.Process.Pid, socketPath)
				return nil
			}
			time.Sleep(25 * time.Millisecond)
		}
		fmt.Printf("graind started (pid=%d, socket=%s)\n", cmd.Process.Pid, socketPath)
		return nil
	case "stop":
		raw, err := os.ReadFile(pidFile)
		if err != nil {
			return fmt.Errorf("no graind pidfile at %s: %w", pidFile, err)
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		if err != nil {
			return fmt.Errorf("invalid pid in %s: %w", pidFile, err)
		}
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Signal(syscall.SIGTERM)
		}
		_ = os.Remove(pidFile)
		_ = os.Remove(socketPath)
		fmt.Printf("graind stopped (pid=%d)\n", pid)
		return nil
	case "status":
		if c, err := rpc.DialUnix(socketPath); err == nil {
			defer c.Close()
			raw, err := c.CallRaw("grain.health", nil)
			if err != nil {
				return err
			}
			return printRawJSON(raw, true)
		}
		fmt.Printf("graind stopped (socket=%s not reachable)\n", socketPath)
		return nil
	default:
		return fmt.Errorf("unknown daemon subcommand %q (want start|stop|status)", subArgs[0])
	}
}
