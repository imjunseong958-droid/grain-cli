# grain-cli (`grain-cli-0016`)

**`grain-cli`** is the standalone zero-dependency Go CLI & interactive research agent for [`grain-cog`](https://github.com/imjunseong958-droid/grain-cog) (`grain-cog-0016`), communicating with `graind` over NDJSON JSON-RPC 2.0 (`grain-rpc/0016`) via stdio, Unix domain sockets, or TCP.

## Build, Run & Verify

```bash
go vet ./...
go test -v -race ./...
go build -o ./bin/grain ./cmd/grain
ln -sf "$(pwd)/bin/grain" ~/.local/bin/grain

# Launch interactive Research Agent Chat (bare `grain`)
grain
./bin/grain papers search --query "wavelet scattering audio" --source all --max 2
./bin/grain gh status
./bin/grain research plan --goal "zero-sgd pdf layout parser" --root ../grain-cog

# Manage persistent background graind daemon
./bin/grain daemon start
./bin/grain daemon status
./bin/grain --socket /tmp/graind.sock fock write --key ntt --value "998244353 primitive root 3" --tags algebra
./bin/grain --socket /tmp/graind.sock fock query --q "998244353"
./bin/grain --socket /tmp/graind.sock site scan --root ../grain-cog
./bin/grain --socket /tmp/graind.sock site query --q "FockRetrievalStore"
./bin/grain daemon stop

# Or run stateless commands over auto-spawned stdio
./bin/grain verify
./bin/grain agent step --goal "localize FockRetrievalStore" --root ../grain-cog
./bin/grain multimodal step --text "zero-kv fusion" --freq 137.4285
./bin/grain rsi certify --prev-passed 34
./bin/grain cluster consensus --msg 17,42,108,255 --corrupt 1,6
./bin/grain repl
./bin/grain fock save --root /tmp --path fock_snap.json
./bin/grain verifier run --kind go_vet --cwd .
./bin/grain swe loop --root ../grain-cog/crates/grain-cog-memory --path src/patch.rs --target "pub fn is_safe_rel_path" --replacement "pub fn is_safe_rel_path" --verifier cargo_test --dry-run
./bin/grain kernel simd-bench --dim 256 --iters 200
./bin/grain kernel tap-bench --channels 64 --steps 32
./bin/grain swe localize --root ../grain-cog --q "FockRetrievalStore"
./bin/grain pcwc compile --op chebyshev_t4
./bin/grain sym qp
./bin/grain prover verify --code 'theorem grain_ok : 2 + 2 = 4 := rfl'

# Verify pure zero-axiom Lean 4 protocol proofs & golden witnesses
(cd lean && lake build GrainCliProofs && lake env lean --run ExportWitnesses.lean | diff -u golden_witnesses.json -)
```

Releases and wire protocols follow 4-digit zero-padded serials (`grain-cli-0016`, `grain-rpc/0016`), matching `grain-cog`.

## License

Non-commercial research & evaluation use only. Commercial use, hosted SaaS/API deployment, and paid redistribution are prohibited without prior written permission. See [`LICENSE`](./LICENSE).
