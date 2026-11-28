---
author_type: human
author: Architecture Team
reviewed_by: Human Lead
date: 2026-10-05
status: accepted
type: architectural-decision-log
---

# Architectural Decisions Log

> 🏛️ **Progressive Disclosure:** Historical and cumulative decisions live here so AI agents do not load them into working context on every interaction.
> Active runtime contracts stay in [`.agent/NOTES.md`](../../.agent/NOTES.md).

---

## How to Record Architectural Decisions

1. When a substantive design decision or trade-off is approved, append it here chronologically.
2. Maintain decisions compact and falsifiable using the canonical schema below.
3. If an extraordinary architectural decision requires a massive specification or complex C4 diagrams, create an attachment at `docs/adr/ADR-XXX-<name>.md` and link it directly from the entry here.
4. In `.agent/NOTES.md`, maintain only **Active Contracts** and link to this file for background rationale.

---

## Cumulative Decisions

### [2026-11-28] Go + SQLite (WAL) + miekg/dns Stack Selection

- **Context:** `dnsbench` must run continuously in the background for hours or days, measuring DNS resolution RTT across UDP/53, TCP/53, DoT, and DoH with millisecond-level accuracy, low memory footprint (< 40 MB RSS), single-binary deployment, and concurrent read access while collecting samples.
- **Decision:** Adopt Go 1.27 as the runtime with a modular monolith layout (`cmd/dnsbench` + `internal/*`), SQLite in `WAL` mode (`modernc.org/sqlite` without CGO) for time-series persistence, `github.com/miekg/dns` for direct UDP/TCP/DoT wire queries, and Go's standard `net/http` client for DoH.
- **Alternatives Considered:**
  - *Python (`dnspython` + `asyncio` + `sqlite3`):* Faster initial prototyping, but higher memory footprint (~45–150 MB), runtime environment management (`venv`/`uv`), and potential event-loop/GIL jitter on millisecond RTT measurements.
  - *Rust (`tokio` + `hickory-dns` + `rusqlite`):* Minimal memory (~5–15 MB) and zero GC pauses, but significantly higher implementation complexity and slower iteration for an I/O-bound network probe.
- **Consequences:** Single static binary distribution with ~15–35 MB RSS and < 0.5% CPU; concurrent CLI/UI reads via SQLite `WAL`; requires explicit staggered scheduling (~200 ms spacing and randomized provider order per cycle) to avoid local router NAT burst bias and separating TLS cold-handshake vs. warm-connection samples in DoH/DoT.
