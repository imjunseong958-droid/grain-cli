# grain-cli (`grain-cli-0017`)

**`grain-cli`** is the standalone zero-dependency Go CLI for [`grain-cog`](https://github.com/imjunseong958-droid/grain-cog) (`grain-cog-0017`), communicating with `graind` over NDJSON JSON-RPC 2.0 (`grain-rpc/0017`) via stdio, Unix domain sockets, or TCP.

## Build, Run & Verify

```bash
go vet ./...
go test -v -race ./...
go build -o ./bin/grain ./cmd/grain

./bin/grain                  # Interactive chat session
./bin/grain chat "hello"     # Single-turn message
./bin/grain health           # Check graind health
./bin/grain daemon start
./bin/grain daemon status
./bin/grain daemon stop
```

## License

Non-commercial research & evaluation use only. Commercial use, hosted SaaS/API deployment, and paid redistribution are prohibited without prior written permission. See [`LICENSE`](./LICENSE).
