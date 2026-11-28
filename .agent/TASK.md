# TASK.md — Current Task and Roadmap

> WHAT to do now. Detailed history lives in `git log`. User requests during conversation
> take precedence — report discrepancies before acting.

---

## Active Task

### [02.1] GeoDNS / CDN Route Quality Probe

Measure TCP/TLS RTT to resolved CDN IPs for gaming and patch endpoints.

- [ ] Implement GeoDNS / CDN endpoint probe logic in `internal/probe` (TCP/TLS connect RTT to resolved A/AAAA records).
- [ ] Persist GeoDNS RTT measurements in SQLite `WAL` store (`internal/store`).
- [ ] Add unit and integration tests for GeoDNS route quality probing (`go test ./...` passes).

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
| [00.0] | Initial scaffolding (ADD greenfield) | `initial` | 2026-11-28 |
| [00.1] | Project Bootstrap & Stack Setup | `0279acc` | 2026-11-28 |
| [01.1] | Core Probe Engine & SQLite Store | `8399b73` | 2026-11-28 |
| [01.2] | Statistical Aggregator & CLI Report | `21f9abf` | 2026-11-28 |

---

## Backlog (Upcoming, in priority order)

- [ ] **[02.2]** Continuous Daemon & Export (`dnsbench run`, `dnsbench export` CSV/JSON, optional `dnsbench serve` local web dashboard) — `[cli]`

---

## Release / Cycle Wrap-up (Not the next task)

Release/tag only with explicit human request. When triggered, the ID is `[99.1]`. Do not number feature, hygiene, or CI tasks as `99.x`. Do not calculate next task ID from this section.

---

## Future Backlog / Ideas (Unprioritized)

- Systemd user unit / Windows service installation helper.
- Automatic local ISP DNS discovery from `/etc/resolv.conf` or network interface state.
