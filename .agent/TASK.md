# TASK.md — Current Task and Roadmap

> WHAT to do now. Detailed history lives in `git log`. User requests during conversation
> take precedence — report discrepancies before acting.

---

## Active Task

### [01.1] Core Probe Engine & SQLite Store

Implement direct DNS probing (UDP/53, TCP/53, DoT/853, DoH/443) bypassing OS cache, staggered randomized scheduling, and SQLite (`WAL`) persistence.

- [ ] Add approved dependencies (`github.com/miekg/dns`, `modernc.org/sqlite`) to `go.mod`.
- [ ] Implement `internal/config` with default resolvers (Cloudflare, Google, Quad9, NextDNS, AdGuard, ISP/custom) and domain profiles (cached, uncached, gaming/CDN).
- [ ] Implement `internal/probe` with staggered execution (~200 ms spacing), randomized cycle order, and cold vs. warm TLS tracking for DoT/DoH.
- [ ] Implement `internal/store` with SQLite `WAL` schema, batch writes, and retention pruning.
- [ ] Add unit and local mock-DNS integration tests (`go test ./...` passes).

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
| [00.0] | Initial scaffolding (ADD greenfield) | `initial` | 2026-11-28 |
| [00.1] | Project Bootstrap & Stack Setup | `pending` | 2026-11-28 |

---

## Backlog (Upcoming, in priority order)

- [ ] **[01.2]** Statistical Aggregator & CLI Report (`p50`, `p95`, `p99`, jitter, error rate, peak vs. off-peak breakdown, composite score) — `[core]`
- [ ] **[02.1]** GeoDNS / CDN Route Quality Probe (measure TCP/TLS RTT to resolved CDN IPs for gaming & patch endpoints) — `[probe]`
- [ ] **[02.2]** Continuous Daemon & Export (`dnsbench run`, `dnsbench export` CSV/JSON, optional `dnsbench serve` local web dashboard) — `[cli]`

---

## Release / Cycle Wrap-up (Not the next task)

Release/tag only with explicit human request. When triggered, the ID is `[99.1]`. Do not number feature, hygiene, or CI tasks as `99.x`. Do not calculate next task ID from this section.

---

## Future Backlog / Ideas (Unprioritized)

- Systemd user unit / Windows service installation helper.
- Automatic local ISP DNS discovery from `/etc/resolv.conf` or network interface state.
