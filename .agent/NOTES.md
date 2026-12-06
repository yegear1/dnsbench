# NOTES.md — Active Contracts and Runtime Memory

> Stores the active runtime contracts (WHAT interacts with WHAT), live communication topology, and critical gotchas.
> Historical architectural decisions live in [`docs/adr/decisions.md`](../docs/adr/decisions.md).

---

## How to Use this File

1. **Read before planning.** Active contracts and gotchas here take precedence over unstated defaults.
2. **Keep this file lean:** Only store ACTIVE contracts, live topology, open technical debt, and critical gotchas.
3. **Architectural decisions:** Record in [`docs/adr/decisions.md`](../docs/adr/decisions.md). Do NOT accumulate historical decisions here to prevent context bloat.
4. **CRITICAL INVARIANT:** NEVER create task-specific headings (e.g., `## [Task XX.Y] Description` or `### [Task XX.Y]`) in `NOTES.md`. Task completion details live in `git log` and `.agent/ARCHIVE.md`. Architectural decisions live in `docs/adr/decisions.md`. In `NOTES.md`, maintain and update ONLY the live tables/lists of active contracts, interfaces, and topology.

---

## Active Contracts

### 1. Runtime Data & Payload Contracts

Full schemas live in code (`[src/models/]` or `[core/schemas/]`). This table maps high-level contracts:

| Channel / Route / Queue | Producer | Consumer | Payload Schema / Protocol | Notes |
|---|---|---|---|---|
| `probe -> store` | `internal/probe` | `internal/store` | `ProbeSample` (timestamp, resolver, protocol, domain_profile, rtt_ms, rcode, cold_tls, error) | Written in batch per cycle to SQLite (`WAL` mode) |
| `probe -> store (geodns)` | `internal/probe` | `internal/store` | `GeoDNSSample` (timestamp, resolver, protocol, domain, resolved_ip, ip_family, port, tcp_rtt_ms, tls_rtt_ms, total_rtt_ms, error) | Written in batch per GeoDNS cycle to `geodns_samples` (`WAL` mode) |
| `probe -> store (http)` | `internal/probe` | `internal/store` | `HTTPSample` (timestamp, resolver, protocol, url, domain, resolved_ip, status_code, dns_ms, tcp_ms, tls_ms, ttfb_ms, total_ms, error) | Written in batch per HTTP cycle to `http_samples` (`WAL` mode) |
| `store -> stats/cli` | `internal/store` | `internal/stats` / `cmd/dnsbench` | Aggregated percentiles (`p50`, `p95`, `p99`), jitter, error rate, GeoDNS RTT, HTTP `p50` breakdown | Read-only queries concurrent with collector |

Contract changes require updating schemas on both sides within the same task.
