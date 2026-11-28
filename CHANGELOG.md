# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.1.3] - 2026-11-28

### Added

- **Daemon Progress & Duration Logging:** Added structured start/finish progress logs with sample counts and elapsed durations for each run, cycle, and probe phase (`dns`, `geodns`, `http`) in `internal/daemon`.

## [0.1.2] - 2026-11-28

### Added

- **End-to-End HTTP/HTTPS Latency Probe:** Measures DNS, TCP, TLS, TTFB, and total HTTP latency across target URLs and stores results in `http_samples`, exposed in `dnsbench report` and `dnsbench serve`.
- **Custom Resolver Configuration & Discovery:** Added `DNSBENCH_RESOLVERS`, `DNSBENCH_RESOLVERS_FILE`, and `--resolver` / `--resolvers-file` flags along with local resolver discovery support.

### Changed

- **SQLite Storage & Default Cadence:** Enabled incremental auto-vacuum for new SQLite databases to reclaim pruned pages, and updated defaults to a `2m` probe interval and `14`-day retention.

## [0.1.1] - 2026-11-28

### Added

- **MIT License:** Added `LICENSE` for open-source distribution.

### Changed

- **Repository Hygiene:** Scrubbed internal boilerplate from `.agent/NOTES.md`.

## [0.1.0] - 2026-11-28

### Added

- **Core DNS Probe Engine:** Direct wire probes for UDP/53, TCP/53, DoT (TLS/853), and DoH (HTTPS/443) with cold vs. warm TLS tracking, randomized resolver ordering, and staggered dispatch.
- **SQLite WAL Persistence:** Pure-Go SQLite (`modernc.org/sqlite`) storage in `WAL` mode for concurrent writes and reads with configurable retention cleanup.
- **Statistical Aggregator & Report CLI:** `dnsbench report` subcommand computing `p50`, `p95`, `p99`, jitter, and error-rate summaries in table or JSON format.
- **GeoDNS / CDN Route Quality Probe:** Measures TCP and TLS handshake RTT to CDN IPs returned by resolvers and persists results in `geodns_samples`.
- **Continuous Daemon, Export & Dashboard:** `dnsbench run` continuous probe scheduler, `dnsbench export` (CSV/JSON), and `dnsbench serve` local HTTP dashboard and JSON API.
- **CI/CD Pipelines:** GitHub Actions workflows for automated Go test/lint validation and cross-platform builds across Linux, macOS, and Windows (`amd64`/`arm64`).
