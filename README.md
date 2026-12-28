# grain-cli (`grain-cli-0003`)

**`grain-cli`** is the standalone zero-dependency Go CLI for [`grain-ai`](https://github.com/imjunseong958-droid/grain-ai) (`grain-0003`), communicating with `graind` over NDJSON JSON-RPC 2.0 (`grain-rpc/0003`) via stdio, Unix domain sockets, or TCP.

## Build, Run & Verify

```bash
go vet ./...
go test -v -race ./...
go build -o ./bin/grain ./cmd/grain

# Manage persistent background graind daemon
./bin/grain daemon start
./bin/grain daemon status
./bin/grain --socket /tmp/graind.sock fock write --key ntt --value "998244353 primitive root 3" --tags algebra
./bin/grain --socket /tmp/graind.sock fock query --q "998244353"
./bin/grain --socket /tmp/graind.sock site scan --root ../grain-ai
./bin/grain --socket /tmp/graind.sock site query --q "FockRetrievalStore"
./bin/grain daemon stop

# Or run stateless commands over auto-spawned stdio
./bin/grain verify
./bin/grain agent step --goal "localize FockRetrievalStore" --root ../grain-ai
./bin/grain verifier run --kind go_vet --cwd .
./bin/grain kernel simd-bench --dim 256 --iters 200
./bin/grain kernel tap-bench --channels 64 --steps 32
./bin/grain swe localize --root ../grain-ai --q "FockRetrievalStore"
./bin/grain pcwc compile --op chebyshev_t4
./bin/grain sym qp
./bin/grain prover verify --code 'theorem grain_ok : 2 + 2 = 4 := rfl'

# Verify pure zero-axiom Lean 4 protocol proofs & golden witnesses
(cd lean && lake build GrainCliProofs && lake env lean --run ExportWitnesses.lean | diff -u golden_witnesses.json -)
```

Releases and wire protocols follow 4-digit zero-padded serials (`grain-cli-0003`, `grain-rpc/0003`), matching `grain-ai`.
