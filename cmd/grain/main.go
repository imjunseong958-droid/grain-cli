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

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func defaultSocket() string {
	if s := os.Getenv("GRAIND_SOCKET"); s != "" {
		return s
	}
	return "/tmp/graind.sock"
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

func printUsage() {
	fmt.Fprintf(os.Stderr, `grain (%s · %s) — Go CLI for GRAIN-AI (%s)

Global transport flags (before subcommand):
  --graind <path>   Explicit path to graind binary (default: auto-discover & spawn stdio)
  --socket <path>   Connect to a running graind Unix domain socket (default: $GRAIND_SOCKET or /tmp/graind.sock)
  --tcp <host:port> Connect to a running graind TCP listener
  --pretty          Pretty-print JSON output

Commands:
  grain version [--local]
  grain ping | health
  grain verify
  grain geo poincare [--depth 5] [--tau 2.2]
  grain geo so3 [--spread 0.25]
  grain geo chebyshev [--degree 160]
  grain alg ntt --p 5,12,3,8 --q 7,1,9,4
  grain alg fwht --values 1,1,1,-1,1,-1,-1,-1
  grain alg rns --a 31415926 --b 27182818
  grain alg lll --alpha 3.1462643699419726 --degree 4
  grain alg farkas --a "1,1;-1,0;0,-1" --b "1,-2,0"
  grain logic burnside --kind cube|graph|necklace [--n 5] [--k 4]
  grain logic chernoff --n 200 --p 0.5 --eps 0.20
  grain mem bwt --text BANANA_GRAIN --pattern ANA
  grain mem byzantine --msg 42,137,255,7 [--corrupt 1,6]
  grain rpc <method> ['<json-params>']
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
