# TASK.md — Current Task and Roadmap

> WHAT to do now. Detailed history lives in `git log`. User requests during conversation
> take precedence — report discrepancies before acting.

---

## Active Task

### [02.2] Continuous Daemon & Export

Implement `dnsbench run`, `dnsbench export` (CSV/JSON), and optional `dnsbench serve` local web dashboard.

- [ ] Implement `dnsbench run` continuous probe daemon with staggered cycles, GeoDNS probing, and retention pruning.
- [ ] Implement `dnsbench export` supporting CSV and JSON output formats with time/resolver/protocol filters.
- [ ] Implement optional `dnsbench serve` local HTTP dashboard/API and add unit/integration tests (`go test ./...` passes).

---

## Completed Tasks Log

| Task | Title | Commit(s) | Date |
|---|---|---|---|
| [00.0] | Initial scaffolding (ADD greenfield) | `initial` | 2026-11-28 |
| [00.1] | Project Bootstrap & Stack Setup | `0279acc` | 2026-11-28 |
| [01.1] | Core Probe Engine & SQLite Store | `8399b73` | 2026-11-28 |
| [01.2] | Statistical Aggregator & CLI Report | `21f9abf` | 2026-11-28 |
| [02.1] | GeoDNS / CDN Route Quality Probe | `27ff8f4` | 2026-11-28 |

---

## Backlog (Upcoming, in priority order)

*(No remaining backlog items in current milestone.)*

---

## Release / Cycle Wrap-up (Not the next task)

Release/tag only with explicit human request. When triggered, the ID is `[99.1]`. Do not number feature, hygiene, or CI tasks as `99.x`. Do not calculate next task ID from this section.

---

## Future Backlog / Ideas (Unprioritized)

- Systemd user unit / Windows service installation helper.
- Automatic local ISP DNS discovery from `/etc/resolv.conf` or network interface state.
