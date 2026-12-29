package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/imjunseong958-droid/grain-cli/internal/rpc"
)

func printUsage() {
	fmt.Fprintf(os.Stderr, `grain (%s · %s) — Go CLI for GRAIN-AI (%s, 0 SGD, 0 KV-Cache)

Global transport flags (before subcommand):
  --graind <path>   Explicit path to graind binary (default: auto-discover & spawn stdio)
  --socket <path>   Connect to a running graind Unix domain socket (default: $GRAIND_SOCKET or /tmp/graind.sock)
  --tcp <host:port> Connect to a running graind TCP listener
  --pretty          Pretty-print JSON output (default true)

Commands:
  grain                                          Interactive Research Agent Chat (default when no args)
  grain chat [--root <dir>]                      Interactive Research Agent Chat (/research, /papers, /gh)
  grain research <plan|run|patch> --goal "..."   Goal-driven RSI loop & 0020 git worktree auto-patch/PR
  grain papers <search|fetch> --query "..."      Free open literature (arXiv, OpenAlex, Europe PMC, S2)
  grain gh <status|issues|prs|search-repos|search-code|issue-create>
                                                 Allowlisted GitHub CLI integration
  grain version [--local] | ping | health | verify
  grain daemon <start|stop|status>
  grain repl                                     Persistent-session interactive Zero-KV REPL
  grain agent step --goal "..." [--root .]       End-to-end zero-SGD/zero-KV cognitive step
  grain multimodal step [--text "..."] [--freq]  Unified Audio+Vision+Lang+TAP-LLB+Sheaf fusion
  grain rsi <certify|self-rewrite>               Zero-SGD/Zero-KV proof-carrying RSI
  grain core <retrieve-specialize|multimodal-specialize|rsi-self-rewrite|rsi-discover|artin-sos|retrieve-dir>
  grain arxiv <fetch|verify> --query "..."       Zero-dep Go arXiv .tex fetcher -> graind Path-A verifier
  grain cluster <consensus|sheaf-merge>          8-node GF(257) RS(8,4) Byzantine consensus & Sheaf-Merge
  grain router solve --kind sequence --seq ...   Categorical Meta-Router + Tropical self-repair
  grain grounding exec --utterance "..."         Bilingual CYK Pregroup grounding + String Diagram
  grain memory sleep --masks 7,24 --query 3      FCA Galois lattice sleep consolidation
  grain causal plan                              Interventional causal orientation + CTL safe-goal planner
  grain percept bench                            Multi-scale PPM/WAV Copula-Tropical benchmark vs SGD
  grain compiler optimize-swap                   Proof-Carrying E-Graph -> Horner/Shift PCWC hot-swap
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
	global.Usage = printUsage
	graindBin := global.String("graind", "", "path to graind binary")
	socketPath := global.String("socket", "", "graind Unix socket path")
	tcpAddr := global.String("tcp", "", "graind TCP address")
	pretty := global.Bool("pretty", true, "pretty-print JSON output")

	if err := global.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	rest := global.Args()
	if len(rest) > 0 && (rest[0] == "help" || rest[0] == "--help" || rest[0] == "-h") {
		printUsage()
		return nil
	}

	useSocket := *socketPath != ""
	sock := *socketPath
	if sock == "" {
		sock = defaultSocket()
	}

	if len(rest) == 0 {
		client, err := connect(sock, *tcpAddr, *graindBin, useSocket)
		if err != nil {
			return err
		}
		defer client.Close()
		return handleChat(client, "", *pretty)
	}

	cmd := rest[0]
	subArgs := rest[1:]

	if cmd == "daemon" {
		return handleDaemon(subArgs, *graindBin, sock)
	}
	if cmd == "arxiv" {
		return handleArxiv(subArgs, sock, *tcpAddr, *graindBin, useSocket, *pretty)
	}
	if cmd == "papers" {
		return handlePapers(subArgs, *pretty)
	}
	if cmd == "gh" {
		return handleGh(subArgs, *pretty)
	}
	if cmd == "research" {
		return handleResearch(subArgs, sock, *tcpAddr, *graindBin, useSocket, *pretty)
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

	if cmd != "core" && !rpc.IsValidCommandGroup(cmd) {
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
	case "chat":
		fs := flag.NewFlagSet("chat", flag.ContinueOnError)
		root := fs.String("root", "", "initial target workspace repository")
		if err := fs.Parse(subArgs); err != nil {
			return err
		}
		return handleChat(client, *root, *pretty)
	case "repl":
		return handleRepl(client, *pretty)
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
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain rsi <certify|self-rewrite>")
		}
		switch subArgs[0] {
		case "certify":
			fs := flag.NewFlagSet("rsi certify", flag.ContinueOnError)
			prev := fs.Int("prev-passed", 36, "previous generation verified engine count")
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
		case "self-rewrite":
			fs := flag.NewFlagSet("rsi self-rewrite", flag.ContinueOnError)
			root := fs.String("root", "", "optional workspace root")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "core.rsi_self_rewrite"
			if *root != "" {
				params = map[string]any{"root": *root}
			}
		default:
			return fmt.Errorf("unknown rsi subcommand %q (want certify|self-rewrite)", subArgs[0])
		}
	case "core":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain core <retrieve-specialize|multimodal-specialize|rsi-self-rewrite|rsi-discover|artin-sos|retrieve-dir>")
		}
		switch subArgs[0] {
		case "retrieve-specialize":
			method = "core.retrieve_specialize"
		case "multimodal-specialize":
			method = "core.multimodal_specialize"
		case "rsi-self-rewrite":
			fs := flag.NewFlagSet("core rsi-self-rewrite", flag.ContinueOnError)
			root := fs.String("root", "", "optional workspace root")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "core.rsi_self_rewrite"
			if *root != "" {
				params = map[string]any{"root": *root}
			}
		case "rsi-discover":
			fs := flag.NewFlagSet("core rsi-discover", flag.ContinueOnError)
			root := fs.String("root", "", "optional workspace root")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "core.rsi_discover_and_apply"
			if *root != "" {
				params = map[string]any{"root": *root}
			}
		case "artin-sos":
			fs := flag.NewFlagSet("core artin-sos", flag.ContinueOnError)
			root := fs.String("root", "", "optional workspace root")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "core.rsi_artin_sos"
			if *root != "" {
				params = map[string]any{"root": *root}
			}
		case "retrieve-dir":
			fs := flag.NewFlagSet("core retrieve-dir", flag.ContinueOnError)
			dir := fs.String("dir", ".", "external corpus directory")
			target := fs.String("target", "", "target equation variable")
			topicsStr := fs.String("topics", "", "comma-separated topic terms")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			var topics []string
			for _, t := range strings.Split(*topicsStr, ",") {
				if trimmed := strings.TrimSpace(t); trimmed != "" {
					topics = append(topics, trimmed)
				}
			}
			method = "core.retrieve_from_dir"
			params = map[string]any{"dir": *dir, "target_var": *target, "topics": topics}
		default:
			return fmt.Errorf("unknown core subcommand %q", subArgs[0])
		}
	case "cluster":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain cluster <consensus|sheaf-merge>")
		}
		switch subArgs[0] {
		case "consensus":
			fs := flag.NewFlagSet("cluster consensus", flag.ContinueOnError)
			msgStr := fs.String("msg", "17,42,108,255", "4 integers in [0..256]")
			corruptStr := fs.String("corrupt", "1,6", "comma-separated faulty replica indices [0..7]")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			msg, err := parseIntSlice(*msgStr)
			if err != nil {
				return err
			}
			var corrupt []int64
			if strings.TrimSpace(*corruptStr) != "" {
				corrupt, err = parseIntSlice(*corruptStr)
				if err != nil {
					return err
				}
			}
			method = "cluster.consensus"
			params = map[string]any{"msg": msg, "corrupt_indices": corrupt}
		case "sheaf-merge":
			fs := flag.NewFlagSet("cluster sheaf-merge", flag.ContinueOnError)
			byzStr := fs.String("byzantine", "2,6", "comma-separated Byzantine peer indices [0..7]")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			byz, err := parseIntSlice(*byzStr)
			if err != nil {
				return err
			}
			method = "cluster.sheaf_merge"
			params = map[string]any{"byzantine_nodes": byz}
		default:
			return fmt.Errorf("unknown cluster subcommand %q", subArgs[0])
		}
	case "router":
		if len(subArgs) == 0 || subArgs[0] != "solve" {
			return fmt.Errorf("usage: grain router solve --kind sequence --seq 1,1,2,3,5,8")
		}
		fs := flag.NewFlagSet("router solve", flag.ContinueOnError)
		kind := fs.String("kind", "sequence", "problem kind (sequence|graph)")
		seqStr := fs.String("seq", "1,1,2,3,5,8", "comma-separated sequence values")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		seq, err := parseFloatSlice(*seqStr)
		if err != nil {
			return err
		}
		method = "router.solve"
		params = map[string]any{"kind": *kind, "sequence": seq}
	case "grounding":
		if len(subArgs) == 0 || subArgs[0] != "exec" {
			return fmt.Errorf("usage: grain grounding exec --utterance '<text>' [--audio-hz 880]")
		}
		fs := flag.NewFlagSet("grounding exec", flag.ContinueOnError)
		utt := fs.String("utterance", "로봇이 신호와 그래프를 검증한다", "EN/KO utterance")
		hz := fs.Float64("audio-hz", 880.0, "optional probe audio Hz")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		method = "grounding.execute"
		params = map[string]any{"utterance": *utt, "audio_hz": *hz}
	case "memory":
		if len(subArgs) == 0 || subArgs[0] != "sleep" {
			return fmt.Errorf("usage: grain memory sleep --masks 7,24 --attrs 5 --query 3")
		}
		fs := flag.NewFlagSet("memory sleep", flag.ContinueOnError)
		masksStr := fs.String("masks", "7,24", "comma-separated episode bitmasks")
		attrs := fs.Int("attrs", 5, "number of FCA attributes")
		query := fs.Uint64("query", 3, "zero-shot query bitmask")
		if err := fs.Parse(subArgs[1:]); err != nil {
			return err
		}
		masks, err := parseIntSlice(*masksStr)
		if err != nil {
			return err
		}
		method = "memory.sleep_consolidate"
		params = map[string]any{"episode_masks": masks, "num_attrs": *attrs, "query_mask": *query}
	case "causal":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain causal <plan|pomdp|zonotope-cyclic|taylor-zonotope|nonlinear-taylor-jet|cbf-4d-taylor-jet|cbf-clf-6d-taylor-jet|obstacle-active-set-cbf>")
		}
		switch subArgs[0] {
		case "plan":
			method = "causal.world_plan"
		case "pomdp":
			method = "causal.pomdp_plan"
		case "zonotope-cyclic":
			method = "causal.zonotope_cyclic_bench"
		case "taylor-zonotope":
			method = "causal.taylor_zonotope_bench"
		case "nonlinear-taylor-jet":
			method = "causal.nonlinear_taylor_jet_bench"
		case "cbf-4d-taylor-jet":
			method = "causal.cbf_4d_taylor_jet_bench"
		case "cbf-clf-6d-taylor-jet":
			method = "causal.cbf_clf_6d_taylor_jet_bench"
		case "obstacle-active-set-cbf":
			method = "causal.obstacle_active_set_multi_cbf_bench"
		default:
			return fmt.Errorf("unknown causal subcommand %q", subArgs[0])
		}
	case "percept":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain percept <bench|scattering|se2-discocat|3d-ph-discocat|multiobj-3d-quantifier|three-obj-occluded-ltl|four-obj-occluded-mtl|four-frame-3d-stl>")
		}
		switch subArgs[0] {
		case "bench":
			method = "percept.benchmark"
		case "scattering":
			method = "percept.scattering_bench"
		case "se2-discocat":
			method = "percept.se2_discocat_bench"
		case "3d-ph-discocat":
			method = "percept.3d_ph_discocat_bench"
		case "multiobj-3d-quantifier":
			method = "percept.multiobj_3d_quantifier_bench"
		case "three-obj-occluded-ltl":
			method = "percept.three_obj_occluded_ltl_bench"
		case "four-obj-occluded-mtl":
			method = "percept.four_obj_occluded_mtl_bench"
		case "four-frame-3d-stl":
			method = "percept.four_frame_3d_tracking_stl_bench"
		default:
			return fmt.Errorf("unknown percept subcommand %q", subArgs[0])
		}
	case "compiler":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain compiler <optimize-swap|simd-hotswap|tropical-scattering|2d-lifting-ntt|multiscale-rns|3layer-rns-ntt|4layer-2d-rns-ntt|winograd-batch-2d-ntt>")
		}
		switch subArgs[0] {
		case "optimize-swap":
			method = "compiler.optimize_swap"
		case "simd-hotswap":
			fs := flag.NewFlagSet("compiler simd-hotswap", flag.ContinueOnError)
			elems := fs.Int("elements", 65536, "vector batch size")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "compiler.simd_hotswap"
			params = map[string]any{"elements": *elems}
		case "tropical-scattering":
			fs := flag.NewFlagSet("compiler tropical-scattering", flag.ContinueOnError)
			protos := fs.Int("protos", 256, "tropical prototype count")
			dim := fs.Int("dim", 64, "feature dimension")
			queries := fs.Int("queries", 512, "query batch size")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "simd.tropical_scattering_bench"
			params = map[string]any{"num_protos": *protos, "dim": *dim, "queries": *queries}
		case "2d-lifting-ntt":
			fs := flag.NewFlagSet("compiler 2d-lifting-ntt", flag.ContinueOnError)
			batch := fs.Int("batch", 256, "2D image batch size")
			dim := fs.Int("dim", 64, "2D image width/height")
			nttLen := fs.Int("ntt-len", 4096, "NTT polynomial length")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "simd.2d_lifting_ntt_bench"
			params = map[string]any{"batch_images": *batch, "image_dim": *dim, "ntt_len": *nttLen}
		case "multiscale-rns":
			fs := flag.NewFlagSet("compiler multiscale-rns", flag.ContinueOnError)
			batch := fs.Int("batch", 256, "2D image batch size")
			dim := fs.Int("dim", 64, "2D image width/height")
			matDim := fs.Int("mat-dim", 64, "RNS matrix dimension")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "simd.multiscale_rns_bench"
			params = map[string]any{"batch_images": *batch, "image_dim": *dim, "mat_dim": *matDim}
		case "3layer-rns-ntt":
			fs := flag.NewFlagSet("compiler 3layer-rns-ntt", flag.ContinueOnError)
			batch := fs.Int("batch", 256, "2D image batch size")
			dim := fs.Int("dim", 64, "2D image width/height")
			nttLen := fs.Int("ntt-len", 2048, "5-prime RNSxNTT polynomial length")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "simd.3layer_rns_ntt_bench"
			params = map[string]any{"batch_images": *batch, "image_dim": *dim, "ntt_len": *nttLen}
		case "4layer-2d-rns-ntt":
			fs := flag.NewFlagSet("compiler 4layer-2d-rns-ntt", flag.ContinueOnError)
			batch := fs.Int("batch", 256, "2D image batch size")
			dim := fs.Int("dim", 64, "2D image width/height")
			convDim := fs.Int("conv-dim", 64, "5-prime RNSx2D-NTT convolution dimension")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "simd.4layer_2d_rns_ntt_bench"
			params = map[string]any{"batch_images": *batch, "image_dim": *dim, "conv_ntt_dim": *convDim}
		case "winograd-batch-2d-ntt":
			fs := flag.NewFlagSet("compiler winograd-batch-2d-ntt", flag.ContinueOnError)
			wBatch := fs.Int("winograd-batch", 256, "Winograd F(2x2,3x3) image batch size")
			wDim := fs.Int("winograd-dim", 64, "Winograd output width/height")
			nBatch := fs.Int("ntt-batch", 8, "Batch 2D-NTT image count")
			nDim := fs.Int("ntt-dim", 64, "Batch 2D-NTT convolution dimension")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "simd.winograd_batch_2d_ntt_bench"
			params = map[string]any{"winograd_batch": *wBatch, "winograd_dim": *wDim, "ntt_batch": *nBatch, "ntt_dim": *nDim}
		default:
			return fmt.Errorf("unknown compiler subcommand %q", subArgs[0])
		}
	case "swarm":
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain swarm <status|schnorr-wan|musig2-checkpoint|epoch-musig2-checkpoint>")
		}
		switch subArgs[0] {
		case "status":
			fs := flag.NewFlagSet("swarm status", flag.ContinueOnError)
			quorum := fs.Int("quorum", 6, "Byzantine Sheaf H^0 quorum")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "swarm.status"
			params = map[string]any{"quorum": *quorum}
		case "schnorr-wan":
			method = "swarm.schnorr_wan_bench"
		case "musig2-checkpoint":
			method = "swarm.musig2_checkpoint"
		case "epoch-musig2-checkpoint":
			method = "swarm.epoch_musig2_checkpoint"
		default:
			return fmt.Errorf("unknown swarm subcommand %q", subArgs[0])
		}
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
			return fmt.Errorf("usage: grain swe <localize|patch|loop>")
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
		if len(subArgs) == 0 {
			return fmt.Errorf("usage: grain prover <verify|egraph-lean|poly-reflection|int-poly-cofactor|groebner-sos|ldl-putinar|gram-schmudgen>")
		}
		switch subArgs[0] {
		case "egraph-lean":
			method = "prover.egraph_lean_bench"
		case "poly-reflection":
			method = "symbolic.poly_reflection_prover"
		case "int-poly-cofactor":
			method = "symbolic.int_poly_cofactor_prover"
		case "groebner-sos":
			method = "symbolic.groebner_sos_prover"
		case "ldl-putinar":
			method = "symbolic.ldl_putinar_prover"
		case "gram-schmudgen":
			method = "symbolic.gram_param_schmudgen_prover"
		case "verify":
			fs := flag.NewFlagSet("prover verify", flag.ContinueOnError)
			code := fs.String("code", "theorem grain_ok : 2 + 2 = 4 := rfl", "Lean 4 snippet to verify")
			if err := fs.Parse(subArgs[1:]); err != nil {
				return err
			}
			method = "prover.verify_lean"
			params = map[string]any{"code": *code}
		default:
			return fmt.Errorf("unknown prover subcommand %q", subArgs[0])
		}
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
