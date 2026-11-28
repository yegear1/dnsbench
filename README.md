# dnsbench

Long-running DNS benchmark and telemetry CLI in Go for measuring resolver latency, stability, and GeoDNS routing over hours or days.

**[English](README.md)** | **[Português (Brasil)](README.pt-br.md)**

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8.svg)](https://go.dev/)
[![Storage](https://img.shields.io/badge/Storage-SQLite%20WAL-003B57.svg)](https://www.sqlite.org/wal.html)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

---

## Overview

`dnsbench` runs continuous, low-overhead DNS probes directly against resolver IPs (bypassing OS and router caches) and persists time-series samples in SQLite (`WAL` mode) so you can compare resolvers across peak hours and off-peak windows.

- **Target footprint:** `< 35 MB` RSS RAM and `< 0.5%` CPU during 24/7 collection.
- **Direct wire probes:** UDP/53, TCP/53, DoT (TLS/853), and DoH (HTTPS/443), separating cold TLS handshakes from warm connections.
- **Bias mitigation:** Randomized resolver order per cycle with staggered dispatch (`~200 ms` spacing) to avoid local NAT burst congestion.
- **Actionable metrics:** `p50`, `p95`, `p99`, jitter, error rates (`TIMEOUT`, `SERVFAIL`, `REFUSED`), cached vs. uncached queries, and GeoDNS RTT to returned CDN IPs.

## Architecture

```mermaid
flowchart LR
    Config["Config (.env / YAML)"] -->|"Schedule"| Probe["Probe Engine (UDP / DoT / DoH)"]
    Probe -->|"Direct Query"| Resolvers["DNS Resolvers"]
    Probe -->|"Batch Write"| Store["SQLite (WAL Mode)"]
    Store -->|"Concurrent Read"| Report["CLI Report & Export"]
```

## Quickstart

Prerequisites: Go `1.27+`.

```bash
git clone https://github.com/ye-sandbox/dnsbench.git
cd dnsbench
cp .env.example .env
go test ./...
go build -o bin/dnsbench ./cmd/dnsbench
./bin/dnsbench --version
```

## Configuration

| Variable | Description | Default | Required |
| :--- | :--- | :--- | :--- |
| `DNSBENCH_DB_PATH` | Path to the SQLite database file (`WAL` mode) | `./data/dnsbench.db` | No |
| `DNSBENCH_INTERVAL` | Interval between probe cycles (Go duration) | `2m` | No |
| `DNSBENCH_TIMEOUT` | Per-query timeout (Go duration) | `2s` | No |
| `DNSBENCH_RETENTION_DAYS` | Days to retain raw probe samples in SQLite | `14` | No |
| `DNSBENCH_HTTP_ADDR` | Local HTTP bind address for `dnsbench serve` | `127.0.0.1:8080` | No |
| `DNSBENCH_ISP_RESOLVER` | Custom ISP resolver IP or `host:port` (overrides auto-discovery) | *(auto-discovered)* | No |
| `DNSBENCH_RESOLVERS` | Comma-separated custom resolvers (`[name=]ip[:port]` or `[name=]https://...`) | — | No |
| `DNSBENCH_RESOLVERS_FILE` | Path to a JSON file defining custom resolvers (replaces defaults) | — | No |

## Usage

```bash
# Show version and CLI usage
./bin/dnsbench --version

# Run continuous DNS & GeoDNS probe daemon (or --once for a single cycle)
./bin/dnsbench run --db ./data/dnsbench.db --interval 2m
./bin/dnsbench run --db ./data/dnsbench.db --once --isp-resolver 192.168.1.1
./bin/dnsbench run --db ./data/dnsbench.db --once --resolver corp=10.0.0.53 --resolver mydoh=https://dns.example.com/dns-query
./bin/dnsbench run --db ./data/dnsbench.db --once --resolvers-file ./resolvers.json

# Aggregate probe samples from SQLite (table or json)
./bin/dnsbench report --db ./data/dnsbench.db --since 24h --format table
./bin/dnsbench report --db ./data/dnsbench.db --resolver cloudflare --format json

# Export raw probe or GeoDNS samples (csv or json)
./bin/dnsbench export --db ./data/dnsbench.db --format csv --since 24h --out samples.csv
./bin/dnsbench export --db ./data/dnsbench.db --kind geodns --format json --since 24h

# Start local HTTP dashboard and JSON API
./bin/dnsbench serve --db ./data/dnsbench.db --addr 127.0.0.1:8080
```

## Development

```text
├── cmd/dnsbench/    # CLI entrypoint and smoke tests
├── docs/adr/        # Architectural Decision Records (decisions.md)
├── .agent/          # Task roadmap (TASK.md) and active contracts (NOTES.md)
├── .env.example     # Environment variable template
└── AGENTS.md        # Engineering rules and validation contracts
```

Validation commands:

```bash
go mod download
go test ./...
go vet ./... && test -z "$(gofmt -l .)"
go build -o bin/dnsbench ./cmd/dnsbench
```

## License

Released under the [MIT License](LICENSE).
