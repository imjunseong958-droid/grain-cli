package main

import (
	"bytes"
	"encoding/json"
	"flag"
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
		"../grain-ai/target/release/graind",
		"../grain-ai/target/debug/graind",
		"./graind",
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(dir, "graind"),
			filepath.Join(dir, "..", "..", "grain-ai", "target", "release", "graind"),
			filepath.Join(dir, "..", "..", "grain-ai", "target", "debug", "graind"),
		)
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("graind binary not found (pass --graind PATH, set GRAIND_BIN, or build ../grain-ai)")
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

func parseIntSlice(s string) ([]int64, error) {
	parts := strings.Split(s, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		v, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid int %q: %w", t, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected comma-separated integers, got %q", s)
	}
	return out, nil
}

func parseFloatSlice(s string) ([]float64, error) {
	parts := strings.Split(s, ",")
	out := make([]float64, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		v, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float %q: %w", t, err)
		}
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected comma-separated floats, got %q", s)
	}
	return out, nil
}

func parseIntMatrix(s string) ([][]int64, error) {
	rows := strings.Split(s, ";")
	out := make([][]int64, 0, len(rows))
	for _, r := range rows {
		t := strings.TrimSpace(r)
		if t == "" {
			continue
		}
		vals, err := parseIntSlice(t)
		if err != nil {
			return nil, err
		}
		out = append(out, vals)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("expected semicolon-separated integer rows, got %q", s)
	}
	return out, nil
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

func printUsage() {
	fmt.Fprintf(os.Stderr, `grain (%s · %s) — Go CLI for GRAIN-AI (%s, 0 SGD, 0 KV-Cache)

Global transport flags (before subcommand):
  --graind <path>   Explicit path to graind binary (default: auto-discover & spawn stdio)
  --socket <path>   Connect to a running graind Unix domain socket (default: $GRAIND_SOCKET or /tmp/graind.sock)
  --tcp <host:port> Connect to a running graind TCP listener
  --pretty          Pretty-print JSON output (default true)

Commands:
  grain version [--local] | ping | health | verify
  grain daemon <start|stop|status>
  grain agent step --goal "..." [--root .]       End-to-end zero-SGD/zero-KV cognitive step
  grain multimodal step [--text "..."] [--freq]  Unified Audio+Vision+Lang+TAP-LLB+Sheaf fusion
  grain rsi certify [--prev-passed 32]           Monotone Zero-SGD/Zero-KV RSI generation certifier
  grain verifier run --kind <kind> [--cwd .]     Allowlisted compiler/test/Lean verifier
  grain kernel <simd-bench|tap-bench>            ARM64 NEON INT4xINT8 & L1-resident TAP-LLB
  grain swe <localize|patch|loop>                Zero-KV SWE localizer, patcher & atomic rollback loop
  grain pcwc compile --op <op>                   Proof-Carrying Weight/Operator Compiler (0 SGD)
  grain fock <write|query|stats|reset|save|load> Zero-KV Byzantine-verified Fock-Dirac memory
  grain site <scan|query>                        Grothendieck Site workspace code oracle
  grain port <stats|reset>                       Boundary port budget & KV=0B audit
  grain audio <push|query|reset|esprit>          Zero-KV AudioRingBuffer & Prony super-resolution
  grain physics <llb|lqr|symplectic>             Zero-sqrt Spinor/LLG, DARE LQR & Symplectic Verlet
  grain vision <gauss-bonnet>                    Discrete Gauss-Bonnet curvature
  grain lang <pregroup|recurrence>               Lambek Pregroup (EN/KO) & Blind Hankel Recurrence
  grain sym <sturm|risch|egraph|qp>              Sturm roots, Risch integral, E-Graph & KKT QP
  grain prover verify --code '<lean4>'           Live Lean 4 kernel verification (0 sorryAx)
  grain geo <poincare|so3|chebyshev>             Hyperbolic, SO(3) Karcher & Chebyshev spectral
  grain alg <ntt|fwht|rns|lll|farkas>            NTT GF(998244353), FWHT, RNS/CRT, LLL & Farkas LRA
  grain logic <burnside|chernoff>                Burnside symmetry & Cramer-Chernoff bounds
  grain mem <bwt|byzantine>                      Reversible BWT/FM-Index & 25%% Byzantine GF(257) RS
  grain rpc <method> ['<json-params>']           Raw JSON-RPC 2.0 escape hatch
`, rpc.CLIVersionSerial, rpc.ProtocolVersion, rpc.EngineTarget)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "grain error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	global := flag.NewFlagSet("grain", flag.ContinueOnError)
	global.SetOutput(os.Stderr)
	graindBin := global.String("graind", "", "path to graind binary")
	socketPath := global.String("socket", "", "graind Unix socket path")
	tcpAddr := global.String("tcp", "", "graind TCP address")
	pretty := global.Bool("pretty", true, "pretty-print JSON output")

	if err := global.Parse(args); err != nil {
		return err
	}
	rest := global.Args()
	if len(rest) == 0 || rest[0] == "help" || rest[0] == "--help" || rest[0] == "-h" {
		printUsage()
		return nil
	}

	cmd := rest[0]
	subArgs := rest[1:]
	useSocket := *socketPath != ""
	sock := *socketPath
	if sock == "" {
		sock = defaultSocket()
	}

	if cmd == "daemon" {
		return handleDaemon(subArgs, *graindBin, sock)
	}

	if cmd == "version" {
		fs := flag.NewFlagSet("version", flag.ContinueOnError)
		localOnly := fs.Bool("local", false, "print CLI version without starting graind")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		if *localOnly {
			fmt.Printf("%s · target %s (%s)\n", rpc.CLIVersionSerial, rpc.EngineTarget, rpc.ProtocolVersion)
			return nil
		}
		c, err := connect(sock, *tcpAddr, *graindBin, useSocket)
		if err != nil {
			fmt.Printf("%s · target %s (%s) [daemon offline]\n", rpc.CLIVersionSerial, rpc.EngineTarget, rpc.ProtocolVersion)
			return nil
		}
		defer c.Close()
		raw, err := c.CallRaw("grain.version", nil)
		if err != nil {
			return err
		}
		return printRawJSON(raw, *pretty)
	}

	if !rpc.IsValidCommandGroup(cmd) {
		printUsage()
		return fmt.Errorf("unknown command %q", cmd)
	}

	client, err := connect(sock, *tcpAddr, *graindBin, useSocket)
	if err != nil {
		return err
	}
	defer client.Close()

	var method string
	var params any

	switch cmd {
	case "ping", "health":
		method = "grain.health"
	case "verify":
		method = "grain.verify_all"
	case "agent":
		if len(subArgs) == 0 || subArgs[0] != "step" {
			return fmt.Errorf("usage: grain agent step --goal '<goal>' [--root <dir>]")
		}
		fs := flag.NewFlagSet("agent step", flag.ContinueOnError)
		goal := fs.String("goal", "", "cognitive goal")
		root := fs.String("root", "", "optional workspace root")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		p := map[string]any{"goal": *goal}
		if *root != "" {
			p["root"] = *root
		}
		method = "agent.step"
		params = p
	case "multimodal":
		if len(subArgs) == 0 || subArgs[0] != "step" {
			return fmt.Errorf("usage: grain multimodal step [--text '<text>'] [--freq 137.4285]")
		}
		fs := flag.NewFlagSet("multimodal step", flag.ContinueOnError)
		text := fs.String("text", "zero-kv multimodal fusion", "multimodal text prompt")
		freq := fs.Float64("freq", 137.4285, "probe audio frequency (Hz)")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		method = "multimodal.step"
		params = map[string]any{"text": *text, "audio_freq_hz": *freq}
	case "rsi":
		if len(subArgs) == 0 || subArgs[0] != "certify" {
			return fmt.Errorf("usage: grain rsi certify [--prev-passed 32] [--lean-code '<lean4>']")
		}
		fs := flag.NewFlagSet("rsi certify", flag.ContinueOnError)
		prev := fs.Int("prev-passed", 32, "previous generation verified engine count")
		leanCode := fs.String("lean-code", "", "optional Lean 4 proof snippet to check")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		p := map[string]any{"prev_passed": *prev}
		if *leanCode != "" {
			p["lean_code"] = *leanCode
		}
		method = "rsi.certify"
		params = p
	case "verifier":
		if len(subArgs) == 0 || subArgs[0] != "run" {
			return fmt.Errorf("usage: grain verifier run --kind cargo_test|cargo_clippy|go_test|go_vet|lean_build [--cwd .]")
		}
		fs := flag.NewFlagSet("verifier run", flag.ContinueOnError)
		kind := fs.String("kind", "go_vet", "allowlisted verifier kind")
		cwd := fs.String("cwd", ".", "working directory")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		if !rpc.IsAllowedVerifierKind(*kind) {
			return fmt.Errorf("disallowed verifier kind %q", *kind)
		}
		method = "verifier.run"
		params = map[string]any{"kind": *kind, "cwd": *cwd}
	case "kernel":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain kernel <simd-bench|tap-bench>")
		}
		switch subArgs[0] {
		case "simd-bench":
			fs := flag.NewFlagSet("kernel simd-bench", flag.ContinueOnError)
			dim := fs.Int("dim", 256, "dot product dimension")
			iters := fs.Int("iters", 200, "benchmark iterations")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "kernel.simd_bench"
			params = map[string]any{"dim": *dim, "iters": *iters}
		case "tap-bench":
			fs := flag.NewFlagSet("kernel tap-bench", flag.ContinueOnError)
			channels := fs.Int("channels", 64, "TAP-LLB spinor channels [8..2048]")
			steps := fs.Int("steps", 32, "persistent loop steps [1..128]")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "kernel.tap_bench"
			params = map[string]any{
				"channels": rpc.ClampTapChannels(*channels),
				"steps":    rpc.ClampTapSteps(*steps),
			}
		default:
			return fmt.Errorf("unknown kernel subcommand %q", subArgs[0])
		}
	case "swe":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain swe <localize|patch>")
		}
		switch subArgs[0] {
		case "localize":
			fs := flag.NewFlagSet("swe localize", flag.ContinueOnError)
			root := fs.String("root", ".", "workspace directory")
			q := fs.String("q", "", "bug/symbol localization query")
			rounds := fs.Int("rounds", 3, "bounded rounds [1..5]")
			topK := fs.Int("top", 5, "top-k locations")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "swe.localize"
			params = map[string]any{
				"root":       *root,
				"query":      *q,
				"max_rounds": rpc.ClampSweRounds(*rounds),
				"top_k":      *topK,
			}
		case "patch":
			fs := flag.NewFlagSet("swe patch", flag.ContinueOnError)
			root := fs.String("root", ".", "workspace directory")
			relPath := fs.String("path", "", "safe relative file path")
			target := fs.String("target", "", "unique target substring")
			repl := fs.String("replacement", "", "replacement text")
			dryRun := fs.Bool("dry-run", true, "preview without writing")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "swe.apply_patch"
			params = map[string]any{
				"root":        *root,
				"rel_path":    *relPath,
				"target":      *target,
				"replacement": *repl,
				"dry_run":     *dryRun,
			}
		case "loop":
			fs := flag.NewFlagSet("swe loop", flag.ContinueOnError)
			root := fs.String("root", ".", "workspace directory")
			relPath := fs.String("path", "", "safe relative file path")
			target := fs.String("target", "", "unique target substring")
			repl := fs.String("replacement", "", "replacement text")
			verifier := fs.String("verifier", "cargo_test", "allowlisted verifier kind")
			dryRun := fs.Bool("dry-run", true, "preview without writing")
			maxSteps := fs.Int("max-steps", 1, "max loop steps [1..8]")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			if !rpc.IsAllowedVerifierKind(*verifier) {
				return fmt.Errorf("disallowed verifier kind %q", *verifier)
			}
			method = "swe.loop"
			params = map[string]any{
				"root":        *root,
				"rel_path":    *relPath,
				"target":      *target,
				"replacement": *repl,
				"verifier":    *verifier,
				"dry_run":     *dryRun,
				"max_steps":   rpc.ClampLoopSteps(*maxSteps),
			}
		default:
			return fmt.Errorf("unknown swe subcommand %q (want localize|patch|loop)", subArgs[0])
		}
	case "pcwc":
		if len(subArgs) == 0 || subArgs[0] != "compile" {
			return fmt.Errorf("usage: grain pcwc compile --op chebyshev_t4|cayley_norm|feistel_round|ntt_mod")
		}
		fs := flag.NewFlagSet("pcwc compile", flag.ContinueOnError)
		op := fs.String("op", "chebyshev_t4", "operator name")
		x := fs.Float64("x", 0.37, "sample test input")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		method = "pcwc.compile"
		params = map[string]any{"op": *op, "x": *x}
	case "port":
		if len(subArgs) == 0 || subArgs[0] == "stats" {
			method = "port.stats"
		} else if subArgs[0] == "reset" {
			method = "port.reset"
		} else {
			return fmt.Errorf("unknown port subcommand %q", subArgs[0])
		}
	case "fock":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain fock <write|query|stats|reset>")
		}
		switch subArgs[0] {
		case "write":
			fs := flag.NewFlagSet("fock write", flag.ContinueOnError)
			key := fs.String("key", "", "memory key")
			val := fs.String("value", "", "memory value")
			tagsStr := fs.String("tags", "", "comma-separated tags")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			var tags []string
			for _, t := range strings.Split(*tagsStr, ",") {
				if trimmed := strings.TrimSpace(t); trimmed != "" {
					tags = append(tags, trimmed)
				}
			}
			method = "fock.write"
			params = map[string]any{"key": *key, "value": *val, "tags": tags}
		case "query":
			fs := flag.NewFlagSet("fock query", flag.ContinueOnError)
			q := fs.String("q", "", "query text")
			topK := fs.Int("top", 5, "top-k results")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "fock.query"
			params = map[string]any{"query": *q, "top_k": *topK}
		case "stats":
			method = "fock.stats"
		case "reset":
			method = "fock.reset"
		case "save":
			fs := flag.NewFlagSet("fock save", flag.ContinueOnError)
			root := fs.String("root", ".", "workspace directory")
			relPath := fs.String("path", "fock_snapshot.json", "safe relative snapshot path")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "fock.save"
			params = map[string]any{"root": *root, "rel_path": *relPath}
		case "load":
			fs := flag.NewFlagSet("fock load", flag.ContinueOnError)
			root := fs.String("root", ".", "workspace directory")
			relPath := fs.String("path", "fock_snapshot.json", "safe relative snapshot path")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "fock.load"
			params = map[string]any{"root": *root, "rel_path": *relPath}
		default:
			return fmt.Errorf("unknown fock subcommand %q (want write|query|stats|reset|save|load)", subArgs[0])
		}
	case "site":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain site <scan|query>")
		}
		switch subArgs[0] {
		case "scan":
			fs := flag.NewFlagSet("site scan", flag.ContinueOnError)
			root := fs.String("root", ".", "workspace directory to scan")
			maxFiles := fs.Int("max-files", 500, "maximum files to index")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "site.scan"
			params = map[string]any{"root": *root, "max_files": *maxFiles}
		case "query":
			fs := flag.NewFlagSet("site query", flag.ContinueOnError)
			q := fs.String("q", "", "symbol/code query")
			topK := fs.Int("top", 8, "top-k hits")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "site.query"
			params = map[string]any{"query": *q, "top_k": *topK}
		default:
			return fmt.Errorf("unknown site subcommand %q", subArgs[0])
		}
	case "audio":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain audio <push|query|reset|esprit>")
		}
		switch subArgs[0] {
		case "push":
			fs := flag.NewFlagSet("audio push", flag.ContinueOnError)
			sStr := fs.String("samples", "0,0.5,1,0.5,0,-0.5,-1,-0.5", "comma-separated samples")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			samples, err := parseFloatSlice(*sStr)
			if err != nil {
				return err
			}
			method = "audio.push"
			params = map[string]any{"samples": samples}
		case "query":
			fs := flag.NewFlagSet("audio query", flag.ContinueOnError)
			fsHz := fs.Float64("fs", 1000.0, "sample rate Hz")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "audio.query"
			params = map[string]any{"sample_rate": *fsHz}
		case "reset":
			method = "audio.reset"
		case "esprit":
			fs := flag.NewFlagSet("audio esprit", flag.ContinueOnError)
			sStr := fs.String("samples", "1,0.5,-0.5,-1,-0.5,0.5,1", "comma-separated samples")
			fsHz := fs.Float64("fs", 1000.0, "sample rate Hz")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			samples, err := parseFloatSlice(*sStr)
			if err != nil {
				return err
			}
			method = "audio.esprit"
			params = map[string]any{"samples": samples, "sample_rate": *fsHz}
		default:
			return fmt.Errorf("unknown audio subcommand %q", subArgs[0])
		}
	case "physics":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain physics <llb|lqr|symplectic>")
		}
		switch subArgs[0] {
		case "llb":
			fs := flag.NewFlagSet("physics llb", flag.ContinueOnError)
			steps := fs.Int("steps", 50, "Strang LLB integration steps")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "physics.strang_llb"
			params = map[string]any{"steps": *steps}
		case "lqr":
			fs := flag.NewFlagSet("physics lqr", flag.ContinueOnError)
			a := fs.Float64("a", 1.05, "state matrix A")
			b := fs.Float64("b", 0.2, "control matrix B")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "physics.lqr"
			params = map[string]any{"a": *a, "b": *b}
		case "symplectic":
			fs := flag.NewFlagSet("physics symplectic", flag.ContinueOnError)
			steps := fs.Int("steps", 1000, "Verlet steps")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "physics.symplectic"
			params = map[string]any{"steps": *steps}
		default:
			return fmt.Errorf("unknown physics subcommand %q", subArgs[0])
		}
	case "vision":
		if len(subArgs) == 0 || subArgs[0] == "gauss-bonnet" {
			method = "vision.gauss_bonnet"
		} else {
			return fmt.Errorf("unknown vision subcommand %q", subArgs[0])
		}
	case "lang":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain lang <pregroup|recurrence>")
		}
		switch subArgs[0] {
		case "pregroup":
			method = "lang.pregroup"
		case "recurrence":
			fs := flag.NewFlagSet("lang recurrence", flag.ContinueOnError)
			pStr := fs.String("prefix", "0,1,1,3,5,11", "integer prefix")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			prefix, err := parseIntSlice(*pStr)
			if err != nil {
				return err
			}
			method = "lang.recurrence"
			params = map[string]any{"prefix": prefix}
		default:
			return fmt.Errorf("unknown lang subcommand %q", subArgs[0])
		}
	case "sym":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain sym <sturm|risch>")
		}
		switch subArgs[0] {
		case "sturm":
			fs := flag.NewFlagSet("sym sturm", flag.ContinueOnError)
			pStr := fs.String("poly", "-6,11,-6,1", "polynomial coefficients (lowest degree first)")
			a := fs.Float64("a", 0.0, "left endpoint")
			b := fs.Float64("b", 4.0, "right endpoint")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			poly, err := parseFloatSlice(*pStr)
			if err != nil {
				return err
			}
			method = "sym.sturm"
			params = map[string]any{"poly": poly, "a": *a, "b": *b}
		case "risch":
			fs := flag.NewFlagSet("sym risch", flag.ContinueOnError)
			pStr := fs.String("poly", "0,0,1", "polynomial P(x) coefficients")
			a := fs.Int64("a", 1, "exponential rate a in P(x)e^(ax)")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			poly, err := parseIntSlice(*pStr)
			if err != nil {
				return err
			}
			method = "sym.risch"
			params = map[string]any{"poly": poly, "a": *a}
		case "egraph":
			fs := flag.NewFlagSet("sym egraph", flag.ContinueOnError)
			expr := fs.String("expr", "((x * 1) + 0)", "algebraic expression")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "sym.egraph"
			params = map[string]any{"expr": *expr}
		case "qp":
			method = "sym.qp"
		default:
			return fmt.Errorf("unknown sym subcommand %q", subArgs[0])
		}
	case "prover":
		if len(subArgs) == 0 || subArgs[0] != "verify" {
			return fmt.Errorf("usage: grain prover verify --code '<lean4>'")
		}
		fs := flag.NewFlagSet("prover verify", flag.ContinueOnError)
		code := fs.String("code", "theorem grain_ok : 2 + 2 = 4 := rfl", "Lean 4 snippet to verify")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		method = "prover.verify_lean"
		params = map[string]any{"code": *code}
	case "geo":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain geo <poincare|so3|chebyshev>")
		}
		switch subArgs[0] {
		case "poincare":
			fs := flag.NewFlagSet("geo poincare", flag.ContinueOnError)
			depth := fs.Int("depth", 5, "binary tree depth [1..10]")
			tau := fs.Float64("tau", 2.2, "hyperbolic step length")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "geo.poincare_tree"
			params = map[string]any{"depth": rpc.ClampTreeDepth(*depth), "tau": *tau}
		case "so3":
			fs := flag.NewFlagSet("geo so3", flag.ContinueOnError)
			spread := fs.Float64("spread", 0.25, "angular spread in radians")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "geo.so3_karcher"
			params = map[string]any{"spread": *spread}
		case "chebyshev":
			fs := flag.NewFlagSet("geo chebyshev", flag.ContinueOnError)
			degree := fs.Int("degree", 160, "Chebyshev spectral degree [4..256]")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "geo.chebyshev_runge"
			params = map[string]any{"degree": rpc.ClampChebDegree(*degree)}
		default:
			return fmt.Errorf("unknown geo subcommand %q", subArgs[0])
		}
	case "alg":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain alg <ntt|fwht|rns|lll|farkas>")
		}
		switch subArgs[0] {
		case "ntt":
			fs := flag.NewFlagSet("alg ntt", flag.ContinueOnError)
			pStr := fs.String("p", "5,12,3,8", "first polynomial coefficients")
			qStr := fs.String("q", "7,1,9,4", "second polynomial coefficients")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			p, err := parseIntSlice(*pStr)
			if err != nil {
				return err
			}
			q, err := parseIntSlice(*qStr)
			if err != nil {
				return err
			}
			method = "alg.ntt_mul"
			params = map[string]any{"p": p, "q": q}
		case "fwht":
			fs := flag.NewFlagSet("alg fwht", flag.ContinueOnError)
			vStr := fs.String("values", "1,1,1,-1,1,-1,-1,-1", "power-of-two truth table values")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			vals, err := parseFloatSlice(*vStr)
			if err != nil {
				return err
			}
			method = "alg.fwht_parseval"
			params = map[string]any{"values": vals}
		case "rns":
			fs := flag.NewFlagSet("alg rns", flag.ContinueOnError)
			a := fs.Int64("a", 31415926, "first integer")
			b := fs.Int64("b", 27182818, "second integer")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "alg.rns_mul"
			params = map[string]any{"a": *a, "b": *b}
		case "lll":
			fs := flag.NewFlagSet("alg lll", flag.ContinueOnError)
			alpha := fs.Float64("alpha", 3.1462643699419726, "algebraic constant (default sqrt(2)+sqrt(3))")
			deg := fs.Int("degree", 4, "candidate degree [1..6]")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "alg.lll_relation"
			params = map[string]any{"alpha": *alpha, "degree": *deg}
		case "farkas":
			fs := flag.NewFlagSet("alg farkas", flag.ContinueOnError)
			aStr := fs.String("a", "1,1;-1,0;0,-1", "matrix A rows separated by ';'")
			bStr := fs.String("b", "1,-2,0", "vector b entries separated by ','")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			aMat, err := parseIntMatrix(*aStr)
			if err != nil {
				return err
			}
			bVec, err := parseIntSlice(*bStr)
			if err != nil {
				return err
			}
			method = "alg.farkas_lra"
			params = map[string]any{"a": aMat, "b": bVec}
		default:
			return fmt.Errorf("unknown alg subcommand %q", subArgs[0])
		}
	case "logic":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain logic <burnside|chernoff>")
		}
		switch subArgs[0] {
		case "burnside":
			fs := flag.NewFlagSet("logic burnside", flag.ContinueOnError)
			kind := fs.String("kind", "cube", "symmetry target: necklace|cube|graph")
			n := fs.Int("n", 5, "size parameter n")
			k := fs.Int("k", 4, "color count k")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			if !rpc.IsValidBurnsideKind(*kind) {
				return fmt.Errorf("invalid burnside kind %q (want necklace|cube|graph)", *kind)
			}
			method = "logic.burnside_orbits"
			params = map[string]any{"kind": *kind, "n": *n, "k": *k}
		case "chernoff":
			fs := flag.NewFlagSet("logic chernoff", flag.ContinueOnError)
			n := fs.Int("n", 200, "number of trials")
			p := fs.Float64("p", 0.5, "Bernoulli probability")
			eps := fs.Float64("eps", 0.20, "tail deviation")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "logic.chernoff_bound"
			params = map[string]any{"n": *n, "p": *p, "eps": *eps}
		default:
			return fmt.Errorf("unknown logic subcommand %q", subArgs[0])
		}
	case "mem":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain mem <bwt|byzantine>")
		}
		switch subArgs[0] {
		case "bwt":
			fs := flag.NewFlagSet("mem bwt", flag.ContinueOnError)
			text := fs.String("text", "BANANA_GRAIN_BANANA", "input ASCII text")
			pat := fs.String("pattern", "ANA", "FM-Index backward-search pattern")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "mem.bwt_fm"
			params = map[string]any{"text": *text, "pattern": *pat}
		case "byzantine":
			fs := flag.NewFlagSet("mem byzantine", flag.ContinueOnError)
			msgStr := fs.String("msg", "42,137,255,7", "4 GF(257) symbols in [0..256]")
			corruptStr := fs.String("corrupt", "1,6", "up to 2 shard indices in [0..7] to corrupt")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			msg, err := parseIntSlice(*msgStr)
			if err != nil {
				return err
			}
			corrupt, err := parseIntSlice(*corruptStr)
			if err != nil {
				return err
			}
			method = "mem.byzantine_rs"
			params = map[string]any{"msg": msg, "corrupt_indices": corrupt}
		default:
			return fmt.Errorf("unknown mem subcommand %q", subArgs[0])
		}
	case "rpc":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain rpc <method> ['<json-params>']")
		}
		method = subArgs[0]
		if len(subArgs) >= 2 {
			var decoded any
			if err := json.Unmarshal([]byte(subArgs[1]), &decoded); err != nil {
				return fmt.Errorf("invalid JSON params: %w", err)
			}
			params = decoded
		}
	}

	raw, err := client.CallRaw(method, params)
	if err != nil {
		return err
	}
	return printRawJSON(raw, *pretty)
}
