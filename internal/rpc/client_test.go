package rpc

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type goldenWitnesses struct {
	CLIVersionSerial string `json:"cli_version_serial"`
	ProtocolVersion  string `json:"protocol_version"`
	ClampTreeDepth   []struct {
		Input   int `json:"input"`
		Clamped int `json:"clamped"`
	} `json:"clamp_tree_depth"`
	ClampChebDegree []struct {
		Input   int `json:"input"`
		Clamped int `json:"clamped"`
	} `json:"clamp_cheb_degree"`
	BurnsideKinds []struct {
		Kind  string `json:"kind"`
		Valid bool   `json:"valid"`
	} `json:"burnside_kinds"`
	CommandGroups []struct {
		Cmd   string `json:"cmd"`
		Valid bool   `json:"valid"`
	} `json:"command_groups"`
	Transports []struct {
		Mode  string `json:"mode"`
		Valid bool   `json:"valid"`
	} `json:"transports"`
}

func TestGoMatchesLeanGoldenWitnessesBitForBit(t *testing.T) {
	path := filepath.Join("..", "..", "lean", "golden_witnesses.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var w goldenWitnesses
	if err := json.Unmarshal(raw, &w); err != nil {
		t.Fatalf("unmarshal golden_witnesses.json: %v", err)
	}
	if w.CLIVersionSerial != CLIVersionSerial {
		t.Fatalf("cli_version_serial mismatch: got %q want %q", CLIVersionSerial, w.CLIVersionSerial)
	}
	if w.ProtocolVersion != ProtocolVersion {
		t.Fatalf("protocol_version mismatch: got %q want %q", ProtocolVersion, w.ProtocolVersion)
	}
	for _, c := range w.ClampTreeDepth {
		if got := ClampTreeDepth(c.Input); got != c.Clamped {
			t.Fatalf("ClampTreeDepth(%d) = %d, want %d", c.Input, got, c.Clamped)
		}
	}
	for _, c := range w.ClampChebDegree {
		if got := ClampChebDegree(c.Input); got != c.Clamped {
			t.Fatalf("ClampChebDegree(%d) = %d, want %d", c.Input, got, c.Clamped)
		}
	}
	for _, c := range w.BurnsideKinds {
		if got := IsValidBurnsideKind(c.Kind); got != c.Valid {
			t.Fatalf("IsValidBurnsideKind(%q) = %v, want %v", c.Kind, got, c.Valid)
		}
	}
	for _, c := range w.CommandGroups {
		if got := IsValidCommandGroup(c.Cmd); got != c.Valid {
			t.Fatalf("IsValidCommandGroup(%q) = %v, want %v", c.Cmd, got, c.Valid)
		}
	}
	for _, c := range w.Transports {
		if got := IsValidTransport(c.Mode); got != c.Valid {
			t.Fatalf("IsValidTransport(%q) = %v, want %v", c.Mode, got, c.Valid)
		}
	}
}

func TestNDJSONClientRoundtripAndRaceSafety(t *testing.T) {
	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	go func() {
		defer s2cW.Close()
		scanner := bufio.NewScanner(c2sR)
		for scanner.Scan() {
			var req struct {
				ID     uint64 `json:"id"`
				Method string `json:"method"`
			}
			_ = json.Unmarshal(scanner.Bytes(), &req)
			var resp []byte
			if req.Method == "bad.method" {
				resp, _ = json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"error":   map[string]any{"code": -32601, "message": "not found"},
				})
			} else {
				resp, _ = json.Marshal(map[string]any{
					"jsonrpc": "2.0",
					"id":      req.ID,
					"result":  map[string]any{"echo": req.Method, "id": req.ID},
				})
			}
			_, _ = s2cW.Write(append(resp, '\n'))
		}
	}()

	client := NewClient(s2cR, c2sW, c2sW.Close, s2cR.Close)
	defer client.Close()

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res map[string]any
			if err := client.Call("grain.ping", map[string]any{}, &res); err != nil {
				t.Errorf("ping failed: %v", err)
			}
			if res["echo"] != "grain.ping" {
				t.Errorf("unexpected echo: %v", res)
			}
		}()
	}
	wg.Wait()

	if _, err := client.CallRaw("bad.method", nil); err == nil {
		t.Fatalf("expected RPC error for bad.method")
	}
}

func TestLiveIntegrationWithSiblingGraindIfPresent(t *testing.T) {
	candidates := []string{
		filepath.Join("..", "..", "..", "grain-cog", "target", "release", "graind"),
		filepath.Join("..", "..", "..", "grain-cog", "target", "debug", "graind"),
		filepath.Join("..", "..", "..", "grain-ai", "target", "release", "graind"),
		filepath.Join("..", "..", "..", "grain-ai", "target", "debug", "graind"),
	}
	var bin string
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			bin = c
			break
		}
	}
	if bin == "" {
		t.Skip("sibling graind binary not built; skipping live integration test")
	}

	client, err := SpawnStdio(bin)
	if err != nil {
		t.Fatalf("spawn graind: %v", err)
	}
	defer client.Close()

	var ver struct {
		VersionSerial string `json:"version_serial"`
		Protocol      string `json:"protocol"`
		SGDSteps      uint64 `json:"sgd_steps"`
		KVCacheBytes  uint64 `json:"kv_cache_bytes"`
	}
	if err := client.Call("grain.version", nil, &ver); err != nil {
		t.Fatalf("grain.version: %v", err)
	}
	if ver.VersionSerial != EngineTarget || ver.Protocol != ProtocolVersion || ver.SGDSteps != 0 || ver.KVCacheBytes != 0 {
		t.Fatalf("unexpected grain.version payload: %+v", ver)
	}

	var verify struct {
		OK     bool `json:"ok"`
		Passed int  `json:"passed"`
		Total  int  `json:"total"`
	}
	if err := client.Call("grain.verify_all", nil, &verify); err != nil {
		t.Fatalf("grain.verify_all: %v", err)
	}
	if !verify.OK || verify.Passed != 87 || verify.Total != 87 {
		t.Fatalf("grain.verify_all failed: %+v", verify)
	}

	// Distributed 8-Node Byzantine RS(8,4) Cluster Quorum Consensus live over stdio
	var clRes struct {
		Replicas       int    `json:"replicas"`
		QuorumSafe     bool   `json:"quorum_safe"`
		RecoveredExact bool   `json:"recovered_exact"`
		KVCacheBytes   uint64 `json:"kv_cache_bytes"`
	}
	if err := client.Call("cluster.consensus", map[string]any{
		"msg":             []int{17, 42, 108, 255},
		"corrupt_indices": []int{1, 6},
	}, &clRes); err != nil {
		t.Fatalf("cluster.consensus: %v", err)
	}
	if clRes.Replicas != 8 || !clRes.QuorumSafe || !clRes.RecoveredExact || clRes.KVCacheBytes != 0 {
		t.Fatalf("unexpected cluster.consensus result: %+v", clRes)
	}

	// Formal Monotone RSI Generation Certification live over stdio
	var rsiRes struct {
		Promoted     bool   `json:"promoted"`
		CurrPassed   int    `json:"curr_passed"`
		SGDSteps     uint64 `json:"sgd_steps"`
		KVCacheBytes uint64 `json:"kv_cache_bytes"`
		CertDigest   string `json:"certificate_digest"`
	}
	if err := client.Call("rsi.certify", map[string]any{"prev_passed": 32}, &rsiRes); err != nil {
		t.Fatalf("rsi.certify: %v", err)
	}
	if !rsiRes.Promoted || rsiRes.CurrPassed != 87 || rsiRes.SGDSteps != 0 || rsiRes.KVCacheBytes != 0 || rsiRes.CertDigest == "" {
		t.Fatalf("unexpected rsi.certify result: %+v", rsiRes)
	}

	// Core Path A retrieval-specializer & real self-modifying RSI E2E checks over stdio
	var coreRet struct {
		OK                     bool `json:"ok"`
		ExternalMemoryPromoted bool `json:"external_memory_promoted"`
		PathAFormalSolved      int  `json:"path_a_formal_solved"`
	}
	if err := client.Call("core.retrieve_specialize", nil, &coreRet); err != nil {
		t.Fatalf("core.retrieve_specialize: %v", err)
	}
	if !coreRet.OK || coreRet.ExternalMemoryPromoted || coreRet.PathAFormalSolved != 4 {
		t.Fatalf("unexpected core.retrieve_specialize: %+v", coreRet)
	}

	var pRes struct {
		OK          bool    `json:"ok"`
		GrainPPMAcc float64 `json:"grain_ppm_acc"`
	}
	if err := client.Call("percept.benchmark", nil, &pRes); err != nil {
		t.Fatalf("percept.benchmark: %v", err)
	}
	if !pRes.OK || pRes.GrainPPMAcc < 0.95 {
		t.Fatalf("unexpected percept.benchmark: %+v", pRes)
	}

	var coreMM struct {
		OK                   bool `json:"ok"`
		CrossModalConsistent bool `json:"cross_modal_consistent"`
	}
	if err := client.Call("core.multimodal_specialize", nil, &coreMM); err != nil {
		t.Fatalf("core.multimodal_specialize: %v", err)
	}
	if !coreMM.OK || !coreMM.CrossModalConsistent {
		t.Fatalf("unexpected core.multimodal_specialize: %+v", coreMM)
	}

	var cmpRes struct {
		OK               bool `json:"ok"`
		HotSwapped       bool `json:"hot_swapped"`
		BitExactVerified bool `json:"bit_exact_verified"`
	}
	if err := client.Call("compiler.optimize_swap", nil, &cmpRes); err != nil {
		t.Fatalf("compiler.optimize_swap: %v", err)
	}
	if !cmpRes.OK || !cmpRes.HotSwapped || !cmpRes.BitExactVerified {
		t.Fatalf("unexpected compiler.optimize_swap: %+v", cmpRes)
	}

	// Wave 5 live E2E checks over stdio: SIMD PCWC hot-swap, Scattering, FCI-POMDP, Autopoietic RSI
	var simdSwap struct {
		OK         bool `json:"ok"`
		BitExact   bool `json:"bit_exact"`
		HotSwapped bool `json:"hot_swapped"`
	}
	if err := client.Call("compiler.simd_hotswap", map[string]any{"elements": 8192}, &simdSwap); err != nil {
		t.Fatalf("compiler.simd_hotswap: %v", err)
	}
	if !simdSwap.OK || !simdSwap.BitExact || !simdSwap.HotSwapped {
		t.Fatalf("unexpected compiler.simd_hotswap: %+v", simdSwap)
	}

	var scatRes struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.scattering_bench", nil, &scatRes); err != nil {
		t.Fatalf("percept.scattering_bench: %v", err)
	}
	if !scatRes.OK {
		t.Fatalf("unexpected percept.scattering_bench: %+v", scatRes)
	}

	var pomdpRes struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.pomdp_plan", nil, &pomdpRes); err != nil {
		t.Fatalf("causal.pomdp_plan: %v", err)
	}
	if !pomdpRes.OK {
		t.Fatalf("unexpected causal.pomdp_plan: %+v", pomdpRes)
	}

	var realRsi struct {
		OK                       bool `json:"ok"`
		AdversarialPatchRejected bool `json:"adversarial_patch_rejected"`
		AdversarialRolledBack    bool `json:"adversarial_rolled_back"`
	}
	if err := client.Call("core.rsi_self_rewrite", nil, &realRsi); err != nil {
		t.Fatalf("core.rsi_self_rewrite: %v", err)
	}
	if !realRsi.OK || !realRsi.AdversarialPatchRejected || !realRsi.AdversarialRolledBack {
		t.Fatalf("unexpected core.rsi_self_rewrite: %+v", realRsi)
	}

	var multiRsi struct {
		OK                bool `json:"ok"`
		KernelsDiscovered int  `json:"kernels_discovered"`
		KernelsProved     int  `json:"kernels_proved"`
	}
	if err := client.Call("core.rsi_discover_and_apply", nil, &multiRsi); err != nil {
		t.Fatalf("core.rsi_discover_and_apply: %v", err)
	}
	if !multiRsi.OK || multiRsi.KernelsDiscovered < 3 || multiRsi.KernelsProved != multiRsi.KernelsDiscovered {
		t.Fatalf("unexpected core.rsi_discover_and_apply: %+v", multiRsi)
	}

	var artinRsi struct {
		OK                        bool `json:"ok"`
		MotzkinArtinSosExact      bool `json:"motzkin_artin_sos_exact"`
		AdversarialNonposRejected bool `json:"adversarial_nonpos_rejected"`
	}
	if err := client.Call("core.rsi_artin_sos", nil, &artinRsi); err != nil {
		t.Fatalf("core.rsi_artin_sos: %v", err)
	}
	if !artinRsi.OK || !artinRsi.MotzkinArtinSosExact || !artinRsi.AdversarialNonposRejected {
		t.Fatalf("unexpected core.rsi_artin_sos: %+v", artinRsi)
	}

	// Wave 6 live E2E checks over stdio: Tropical/Lifting SIMD, E-Graph->Lean Prover, Schnorr WAN, SE(2)+DisCoCat, Zonotope+Cyclic
	var w6Simd struct {
		OK               bool `json:"ok"`
		TropicalBitExact bool `json:"tropical_bit_exact"`
	}
	if err := client.Call("simd.tropical_scattering_bench", map[string]any{"num_protos": 64, "dim": 32, "queries": 64}, &w6Simd); err != nil {
		t.Fatalf("simd.tropical_scattering_bench: %v", err)
	}
	if !w6Simd.OK || !w6Simd.TropicalBitExact {
		t.Fatalf("unexpected simd.tropical_scattering_bench: %+v", w6Simd)
	}

	var w6Prover struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("prover.egraph_lean_bench", nil, &w6Prover); err != nil {
		t.Fatalf("prover.egraph_lean_bench: %v", err)
	}
	if !w6Prover.OK {
		t.Fatalf("unexpected prover.egraph_lean_bench: %+v", w6Prover)
	}

	var w6Wan struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("swarm.schnorr_wan_bench", nil, &w6Wan); err != nil {
		t.Fatalf("swarm.schnorr_wan_bench: %v", err)
	}
	if !w6Wan.OK {
		t.Fatalf("unexpected swarm.schnorr_wan_bench: %+v", w6Wan)
	}

	var w6Percept struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.se2_discocat_bench", nil, &w6Percept); err != nil {
		t.Fatalf("percept.se2_discocat_bench: %v", err)
	}
	if !w6Percept.OK {
		t.Fatalf("unexpected percept.se2_discocat_bench: %+v", w6Percept)
	}

	var w6Causal struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.zonotope_cyclic_bench", nil, &w6Causal); err != nil {
		t.Fatalf("causal.zonotope_cyclic_bench: %v", err)
	}
	if !w6Causal.OK {
		t.Fatalf("unexpected causal.zonotope_cyclic_bench: %+v", w6Causal)
	}

	// Wave 7 (0011) live E2E checks over stdio: 2D Lifting/NTT, 3D-PH/DisCoCat, Taylor-Zonotope
	var w7Simd struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("simd.2d_lifting_ntt_bench", map[string]any{"batch_images": 8, "image_dim": 32, "ntt_len": 256}, &w7Simd); err != nil {
		t.Fatalf("simd.2d_lifting_ntt_bench: %v", err)
	}
	if !w7Simd.OK {
		t.Fatalf("unexpected simd.2d_lifting_ntt_bench: %+v", w7Simd)
	}
	var w7Percept struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.3d_ph_discocat_bench", nil, &w7Percept); err != nil {
		t.Fatalf("percept.3d_ph_discocat_bench: %v", err)
	}
	if !w7Percept.OK {
		t.Fatalf("unexpected percept.3d_ph_discocat_bench: %+v", w7Percept)
	}
	var w7Causal struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.taylor_zonotope_bench", nil, &w7Causal); err != nil {
		t.Fatalf("causal.taylor_zonotope_bench: %v", err)
	}
	if !w7Causal.OK {
		t.Fatalf("unexpected causal.taylor_zonotope_bench: %+v", w7Causal)
	}

	// Wave 8 (0012) live E2E checks over stdio: Multiscale/RNS SIMD, MultiObj-3D/Quantifier, Nonlinear Taylor-Jet
	var w8Simd struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("simd.multiscale_rns_bench", map[string]any{"batch_images": 8, "image_dim": 32, "mat_dim": 16}, &w8Simd); err != nil {
		t.Fatalf("simd.multiscale_rns_bench: %v", err)
	}
	if !w8Simd.OK {
		t.Fatalf("unexpected simd.multiscale_rns_bench: %+v", w8Simd)
	}
	var w8Percept struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.multiobj_3d_quantifier_bench", nil, &w8Percept); err != nil {
		t.Fatalf("percept.multiobj_3d_quantifier_bench: %v", err)
	}
	if !w8Percept.OK {
		t.Fatalf("unexpected percept.multiobj_3d_quantifier_bench: %+v", w8Percept)
	}
	var w8Causal struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.nonlinear_taylor_jet_bench", nil, &w8Causal); err != nil {
		t.Fatalf("causal.nonlinear_taylor_jet_bench: %v", err)
	}
	if !w8Causal.OK {
		t.Fatalf("unexpected causal.nonlinear_taylor_jet_bench: %+v", w8Causal)
	}

	// Wave 9 (0013) live E2E checks over stdio: 3-Layer RNSxNTT SIMD, 3-Obj 3D+LTL, 4D CBF Taylor-Jet
	var w9Simd struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("simd.3layer_rns_ntt_bench", map[string]any{"batch_images": 8, "image_dim": 32, "ntt_len": 64}, &w9Simd); err != nil {
		t.Fatalf("simd.3layer_rns_ntt_bench: %v", err)
	}
	if !w9Simd.OK {
		t.Fatalf("unexpected simd.3layer_rns_ntt_bench: %+v", w9Simd)
	}
	var w9Percept struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.three_obj_occluded_ltl_bench", nil, &w9Percept); err != nil {
		t.Fatalf("percept.three_obj_occluded_ltl_bench: %v", err)
	}
	if !w9Percept.OK {
		t.Fatalf("unexpected percept.three_obj_occluded_ltl_bench: %+v", w9Percept)
	}
	var w9Causal struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.cbf_4d_taylor_jet_bench", nil, &w9Causal); err != nil {
		t.Fatalf("causal.cbf_4d_taylor_jet_bench: %v", err)
	}
	if !w9Causal.OK {
		t.Fatalf("unexpected causal.cbf_4d_taylor_jet_bench: %+v", w9Causal)
	}

	// Wave 10 (0014) live E2E checks over stdio: 4-Layer 2D RNSxNTT SIMD, 4-Obj 3D+MTL, 6D CBF-CLF Taylor-Jet
	var w10Simd struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("simd.4layer_2d_rns_ntt_bench", map[string]any{"batch_images": 8, "image_dim": 32, "conv_ntt_dim": 16}, &w10Simd); err != nil {
		t.Fatalf("simd.4layer_2d_rns_ntt_bench: %v", err)
	}
	if !w10Simd.OK {
		t.Fatalf("unexpected simd.4layer_2d_rns_ntt_bench: %+v", w10Simd)
	}
	var w10Percept struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.four_obj_occluded_mtl_bench", nil, &w10Percept); err != nil {
		t.Fatalf("percept.four_obj_occluded_mtl_bench: %v", err)
	}
	if !w10Percept.OK {
		t.Fatalf("unexpected percept.four_obj_occluded_mtl_bench: %+v", w10Percept)
	}
	var w10Causal struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.cbf_clf_6d_taylor_jet_bench", nil, &w10Causal); err != nil {
		t.Fatalf("causal.cbf_clf_6d_taylor_jet_bench: %v", err)
	}
	if !w10Causal.OK {
		t.Fatalf("unexpected causal.cbf_clf_6d_taylor_jet_bench: %+v", w10Causal)
	}

	// Wave 11 (0015) live E2E checks over stdio: Winograd+Batch 2D-NTT SIMD, 4-Frame 3D+STL, 6D Obstacle Active-Set Multi-CBF
	var w11Simd struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("simd.winograd_batch_2d_ntt_bench", map[string]any{"winograd_batch": 8, "winograd_dim": 32, "ntt_batch": 2, "ntt_dim": 16}, &w11Simd); err != nil {
		t.Fatalf("simd.winograd_batch_2d_ntt_bench: %v", err)
	}
	if !w11Simd.OK {
		t.Fatalf("unexpected simd.winograd_batch_2d_ntt_bench: %+v", w11Simd)
	}
	var w11Percept struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("percept.four_frame_3d_tracking_stl_bench", nil, &w11Percept); err != nil {
		t.Fatalf("percept.four_frame_3d_tracking_stl_bench: %v", err)
	}
	if !w11Percept.OK {
		t.Fatalf("unexpected percept.four_frame_3d_tracking_stl_bench: %+v", w11Percept)
	}
	var w11Causal struct {
		OK bool `json:"ok"`
	}
	if err := client.Call("causal.obstacle_active_set_multi_cbf_bench", nil, &w11Causal); err != nil {
		t.Fatalf("causal.obstacle_active_set_multi_cbf_bench: %v", err)
	}
	if !w11Causal.OK {
		t.Fatalf("unexpected causal.obstacle_active_set_multi_cbf_bench: %+v", w11Causal)
	}

	// Unified Zero-SGD/Zero-KV Multimodal Cognitive Fusion live over stdio
	var mmRes struct {
		OK            bool   `json:"ok"`
		SheafCoherent bool   `json:"sheaf_coherent"`
		SGDSteps      uint64 `json:"sgd_steps"`
		KVCacheBytes  uint64 `json:"kv_cache_bytes"`
	}
	if err := client.Call("multimodal.step", map[string]any{"text": "cli e2e fusion", "audio_freq_hz": 137.4285}, &mmRes); err != nil {
		t.Fatalf("multimodal.step: %v", err)
	}
	if !mmRes.OK || !mmRes.SheafCoherent || mmRes.SGDSteps != 0 || mmRes.KVCacheBytes != 0 {
		t.Fatalf("unexpected multimodal.step result: %+v", mmRes)
	}

	// End-to-End Zero-SGD Agent Step Orchestrator live over stdio
	var stepRes struct {
		OK           bool   `json:"ok"`
		SGDSteps     uint64 `json:"sgd_steps"`
		KVCacheBytes uint64 `json:"kv_cache_bytes"`
		CTLCertified bool   `json:"ctl_safe_goal_certified"`
	}
	if err := client.Call("agent.step", map[string]any{"goal": "verify zero kv cache orchestration"}, &stepRes); err != nil {
		t.Fatalf("agent.step: %v", err)
	}
	if !stepRes.OK || stepRes.SGDSteps != 0 || stepRes.KVCacheBytes != 0 || !stepRes.CTLCertified {
		t.Fatalf("unexpected agent.step result: %+v", stepRes)
	}

	// Hardware SIMD INT4xINT8 bit-exact check
	var simdRes struct {
		BitExact     bool   `json:"bit_exact"`
		KVCacheBytes uint64 `json:"kv_cache_bytes"`
	}
	if err := client.Call("kernel.simd_bench", map[string]any{"dim": 256, "iters": 20}, &simdRes); err != nil {
		t.Fatalf("kernel.simd_bench: %v", err)
	}
	if !simdRes.BitExact || simdRes.KVCacheBytes != 0 {
		t.Fatalf("unexpected kernel.simd_bench: %+v", simdRes)
	}
}
