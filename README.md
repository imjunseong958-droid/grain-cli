# grain-cli (`grain-cli-0000`)

**`grain-cli`** is the standalone zero-dependency Go CLI for [`grain-ai`](https://github.com/imjunseong958-droid/grain-ai) (`grain-0000`), communicating with the `graind` Rust runtime daemon over the NDJSON JSON-RPC 2.0 wire protocol (`grain-rpc/0000`) via stdio, Unix domain sockets, or TCP.

## Why It Lives in Its Own Go Repo

- **Zero External Dependencies:** Pure Go standard library (`go 1.24`), fast single-binary builds, clean separation from the Rust cognitive kernel and Lean 4 proofs.
- **Lean-Verified Wire Parity:** `lean/GrainCliProofs.lean` proves CLI clamp bounds, command allowlists, and transport guards with zero external Lean packages and `axioms=[]`, exporting `lean/golden_witnesses.json` checked bit-for-bit by `go test -race ./...` and CI.

## Build, Run & Verify

```bash
# Build & test grain-cli
go vet ./...
go test -v -race ./...
go build -o ./bin/grain ./cmd/grain

# Auto-spawns sibling ../grain-ai/target/release/graind over stdio (or set GRAIND_BIN / --graind)
./bin/grain version
./bin/grain verify
./bin/grain geo poincare --depth 5 --tau 2.2
./bin/grain alg ntt --p 5,12,3,8 --q 7,1,9,4
./bin/grain alg farkas --a "1,1;-1,0;0,-1" --b "1,-2,0"
./bin/grain logic burnside --kind graph --n 5
./bin/grain mem byzantine --msg 42,137,255,7 --corrupt 1,6

# Or talk to a running graind daemon over Unix socket or TCP
./bin/grain --socket /tmp/graind.sock ping
./bin/grain --tcp 127.0.0.1:7440 verify

# Verify pure zero-axiom Lean 4 protocol proofs & golden witnesses
(cd lean && lake build GrainCliProofs && lake env lean --run ExportWitnesses.lean | diff -u golden_witnesses.json -)
```

## Versioning

CLI releases and wire protocols use 4-digit zero-padded serials starting at `0000` (`grain-cli-0000`, `grain-rpc/0000`), matching `grain-ai`.
