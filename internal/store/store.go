package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/config"
	"github.com/ye-sandbox/dnsbench/internal/probe"
	_ "modernc.org/sqlite"
)

// Store persists ProbeSample records in SQLite using WAL mode.
type Store struct {
	db *sql.DB
}

// SampleFilter filters queried probe samples.
type SampleFilter struct {
	Resolver      string
	Protocol      config.Protocol
	DomainProfile config.DomainProfile
	Since         time.Time
	Until         time.Time
	Limit         int
}

// GeoDNSFilter filters queried GeoDNS/CDN route quality samples.
type GeoDNSFilter struct {
	Resolver string
	Protocol config.Protocol
	Domain   string
	Since    time.Time
	Until    time.Time
	Limit    int
}

// HTTPFilter filters queried end-to-end HTTP probe samples.
type HTTPFilter struct {
	Resolver string
	Domain   string
	Since    time.Time
	Until    time.Time
	Limit    int
}

const schemaSQL = `
CREATE TABLE IF NOT EXISTS probe_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp INTEGER NOT NULL,
	resolver TEXT NOT NULL,
	protocol TEXT NOT NULL,
	domain_profile TEXT NOT NULL,
	domain TEXT NOT NULL,
	rtt_ms REAL NOT NULL,
	rcode TEXT NOT NULL,
	cold_tls INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_probe_samples_ts ON probe_samples(timestamp);
CREATE INDEX IF NOT EXISTS idx_probe_samples_res_proto_ts ON probe_samples(resolver, protocol, timestamp);

CREATE TABLE IF NOT EXISTS geodns_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp INTEGER NOT NULL,
	resolver TEXT NOT NULL,
	protocol TEXT NOT NULL,
	domain TEXT NOT NULL,
	resolved_ip TEXT NOT NULL,
	ip_family TEXT NOT NULL,
	port INTEGER NOT NULL,
	tcp_rtt_ms REAL NOT NULL,
	tls_rtt_ms REAL NOT NULL,
	total_rtt_ms REAL NOT NULL,
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_geodns_samples_ts ON geodns_samples(timestamp);
CREATE INDEX IF NOT EXISTS idx_geodns_samples_res_domain_ts ON geodns_samples(resolver, domain, timestamp);

CREATE TABLE IF NOT EXISTS http_samples (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	timestamp INTEGER NOT NULL,
	resolver TEXT NOT NULL,
	protocol TEXT NOT NULL,
	url TEXT NOT NULL,
	domain TEXT NOT NULL,
	resolved_ip TEXT NOT NULL,
	status_code INTEGER NOT NULL,
	dns_ms REAL NOT NULL,
	tcp_ms REAL NOT NULL,
	tls_ms REAL NOT NULL,
	ttfb_ms REAL NOT NULL,
	total_ms REAL NOT NULL,
	error TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_http_samples_ts ON http_samples(timestamp);
CREATE INDEX IF NOT EXISTS idx_http_samples_res_domain_ts ON http_samples(resolver, domain, timestamp);
`

// Open initializes a SQLite store at dbPath, enables WAL mode, and applies the schema.
func Open(dbPath string) (*Store, error) {
	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if !isMemory {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create db directory: %w", err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// INVARIANT: In-memory SQLite databases are per-connection; keep a single connection for :memory:.
	if isMemory {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(4)
	}

	// INVARIANT: auto_vacuum=INCREMENTAL must be set before schema creation on new databases so
	// subsequent PRAGMA incremental_vacuum calls can reclaim freed pages to the filesystem.
	pragmas := []string{
		"PRAGMA auto_vacuum=INCREMENTAL;",
		"PRAGMA journal_mode=WAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := db.Exec(p); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}

	if _, err := db.Exec(schemaSQL); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}

	return &Store{db: db}, nil
}

// Close closes the underlying SQLite database connection.
func (s *Store) Close() error {
	if s.db == nil {
		return nil
	}
	return s.db.Close()
}

// JournalMode returns the active SQLite journal_mode pragma value.
func (s *Store) JournalMode(ctx context.Context) (string, error) {
	var mode string
	if err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode;").Scan(&mode); err != nil {
		return "", fmt.Errorf("query journal_mode: %w", err)
	}
	return mode, nil
}

// AutoVacuumMode returns the active SQLite auto_vacuum pragma value (2 = INCREMENTAL).
func (s *Store) AutoVacuumMode(ctx context.Context) (int, error) {
	var mode int
	if err := s.db.QueryRowContext(ctx, "PRAGMA auto_vacuum;").Scan(&mode); err != nil {
		return 0, fmt.Errorf("query auto_vacuum: %w", err)
	}
	return mode, nil
}

// InsertBatch writes a slice of ProbeSample records in a single SQLite transaction.
func (s *Store) InsertBatch(ctx context.Context, samples []probe.ProbeSample) error {
	if len(samples) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO probe_samples (
			timestamp, resolver, protocol, domain_profile, domain, rtt_ms, rcode, cold_tls, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare insert: %w", err)
	}
	defer stmt.Close()

	for _, sample := range samples {
		cold := 0
		if sample.ColdTLS {
			cold = 1
		}
		if _, err := stmt.ExecContext(
			ctx,
			sample.Timestamp.UTC().UnixNano(),
			sample.Resolver,
			string(sample.Protocol),
			string(sample.DomainProfile),
			sample.Domain,
			sample.RTTMs,
			sample.RCode,
			cold,
			sample.Error,
		); err != nil {
			return fmt.Errorf("insert sample: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	tx = nil
	return nil
}

// PruneOlderThan removes probe, GeoDNS, and HTTP samples with timestamps strictly older than cutoff.
func (s *Store) PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin prune tx: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	cutoffNano := cutoff.UTC().UnixNano()
	var totalAffected int64
	for _, table := range []string{"probe_samples", "geodns_samples", "http_samples"} {
		res, err := tx.ExecContext(
			ctx,
			fmt.Sprintf("DELETE FROM %s WHERE timestamp < ?", table),
			cutoffNano,
		)
		if err != nil {
			return 0, fmt.Errorf("prune %s: %w", table, err)
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return 0, fmt.Errorf("rows affected (%s): %w", table, err)
		}
		totalAffected += affected
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit prune tx: %w", err)
	}
	tx = nil
	if totalAffected > 0 {
		if _, err := s.db.ExecContext(ctx, "PRAGMA incremental_vacuum;"); err != nil {
			return totalAffected, fmt.Errorf("incremental vacuum: %w", err)
		}
	}
	return totalAffected, nil
}

// QuerySamples retrieves probe samples matching the provided filter ordered by timestamp ascending.
func (s *Store) QuerySamples(ctx context.Context, filter SampleFilter) ([]probe.ProbeSample, error) {
	var clauses []string
	var args []any

	if filter.Resolver != "" {
		clauses = append(clauses, "resolver = ?")
		args = append(args, filter.Resolver)
	}
	if filter.Protocol != "" {
		clauses = append(clauses, "protocol = ?")
		args = append(args, string(filter.Protocol))
	}
	if filter.DomainProfile != "" {
		clauses = append(clauses, "domain_profile = ?")
		args = append(args, string(filter.DomainProfile))
	}
	if !filter.Since.IsZero() {
		clauses = append(clauses, "timestamp >= ?")
		args = append(args, filter.Since.UTC().UnixNano())
	}
	if !filter.Until.IsZero() {
		clauses = append(clauses, "timestamp <= ?")
		args = append(args, filter.Until.UTC().UnixNano())
	}

	query := "SELECT timestamp, resolver, protocol, domain_profile, domain, rtt_ms, rcode, cold_tls, error FROM probe_samples"
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY timestamp ASC"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query samples: %w", err)
	}
	defer rows.Close()

	var out []probe.ProbeSample
	for rows.Next() {
		var tsNano int64
		var protoStr, profileStr string
		var coldInt int
		var sample probe.ProbeSample
		if err := rows.Scan(
			&tsNano,
			&sample.Resolver,
			&protoStr,
			&profileStr,
			&sample.Domain,
			&sample.RTTMs,
			&sample.RCode,
			&coldInt,
			&sample.Error,
		); err != nil {
			return nil, fmt.Errorf("scan sample: %w", err)
		}
		sample.Timestamp = time.Unix(0, tsNano).UTC()
		sample.Protocol = config.Protocol(protoStr)
		sample.DomainProfile = config.DomainProfile(profileStr)
		sample.ColdTLS = coldInt != 0
		out = append(out, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate samples: %w", err)
	}
	return out, nil
}

// InsertGeoDNSBatch writes a slice of GeoDNSSample records in a single SQLite transaction.
func (s *Store) InsertGeoDNSBatch(ctx context.Context, samples []probe.GeoDNSSample) error {
	if len(samples) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin geodns tx: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO geodns_samples (
			timestamp, resolver, protocol, domain, resolved_ip, ip_family, port,
			tcp_rtt_ms, tls_rtt_ms, total_rtt_ms, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare geodns insert: %w", err)
	}
	defer stmt.Close()

	for _, sample := range samples {
		if _, err := stmt.ExecContext(
			ctx,
			sample.Timestamp.UTC().UnixNano(),
			sample.Resolver,
			string(sample.Protocol),
			sample.Domain,
			sample.ResolvedIP,
			sample.IPFamily,
			sample.Port,
			sample.TCPRTTMs,
			sample.TLSRTTMs,
			sample.TotalRTTMs,
			sample.Error,
		); err != nil {
			return fmt.Errorf("insert geodns sample: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit geodns tx: %w", err)
	}
	tx = nil
	return nil
}

// QueryGeoDNSSamples retrieves GeoDNS samples matching the provided filter ordered by timestamp ascending.
func (s *Store) QueryGeoDNSSamples(ctx context.Context, filter GeoDNSFilter) ([]probe.GeoDNSSample, error) {
	var clauses []string
	var args []any

	if filter.Resolver != "" {
		clauses = append(clauses, "resolver = ?")
		args = append(args, filter.Resolver)
	}
	if filter.Protocol != "" {
		clauses = append(clauses, "protocol = ?")
		args = append(args, string(filter.Protocol))
	}
	if filter.Domain != "" {
		clauses = append(clauses, "domain = ?")
		args = append(args, filter.Domain)
	}
	if !filter.Since.IsZero() {
		clauses = append(clauses, "timestamp >= ?")
		args = append(args, filter.Since.UTC().UnixNano())
	}
	if !filter.Until.IsZero() {
		clauses = append(clauses, "timestamp <= ?")
		args = append(args, filter.Until.UTC().UnixNano())
	}

	query := "SELECT timestamp, resolver, protocol, domain, resolved_ip, ip_family, port, tcp_rtt_ms, tls_rtt_ms, total_rtt_ms, error FROM geodns_samples"
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY timestamp ASC"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query geodns samples: %w", err)
	}
	defer rows.Close()

	var out []probe.GeoDNSSample
	for rows.Next() {
		var tsNano int64
		var protoStr string
		var sample probe.GeoDNSSample
		if err := rows.Scan(
			&tsNano,
			&sample.Resolver,
			&protoStr,
			&sample.Domain,
			&sample.ResolvedIP,
			&sample.IPFamily,
			&sample.Port,
			&sample.TCPRTTMs,
			&sample.TLSRTTMs,
			&sample.TotalRTTMs,
			&sample.Error,
		); err != nil {
			return nil, fmt.Errorf("scan geodns sample: %w", err)
		}
		sample.Timestamp = time.Unix(0, tsNano).UTC()
		sample.Protocol = config.Protocol(protoStr)
		out = append(out, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate geodns samples: %w", err)
	}
	return out, nil
}

// InsertHTTPBatch writes a slice of HTTPSample records in a single SQLite transaction.
func (s *Store) InsertHTTPBatch(ctx context.Context, samples []probe.HTTPSample) error {
	if len(samples) == 0 {
		return nil
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin http tx: %w", err)
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO http_samples (
			timestamp, resolver, protocol, url, domain, resolved_ip, status_code,
			dns_ms, tcp_ms, tls_ms, ttfb_ms, total_ms, error
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return fmt.Errorf("prepare http insert: %w", err)
	}
	defer stmt.Close()

	for _, sample := range samples {
		if _, err := stmt.ExecContext(
			ctx,
			sample.Timestamp.UTC().UnixNano(),
			sample.Resolver,
			string(sample.Protocol),
			sample.URL,
			sample.Domain,
			sample.ResolvedIP,
			sample.StatusCode,
			sample.DNSMs,
			sample.TCPMs,
			sample.TLSMs,
			sample.TTFBMs,
			sample.TotalMs,
			sample.Error,
		); err != nil {
			return fmt.Errorf("insert http sample: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit http tx: %w", err)
	}
	tx = nil
	return nil
}

// QueryHTTPSamples retrieves HTTP probe samples matching the provided filter ordered by timestamp ascending.
func (s *Store) QueryHTTPSamples(ctx context.Context, filter HTTPFilter) ([]probe.HTTPSample, error) {
	var clauses []string
	var args []any

	if filter.Resolver != "" {
		clauses = append(clauses, "resolver = ?")
		args = append(args, filter.Resolver)
	}
	if filter.Domain != "" {
		clauses = append(clauses, "domain = ?")
		args = append(args, filter.Domain)
	}
	if !filter.Since.IsZero() {
		clauses = append(clauses, "timestamp >= ?")
		args = append(args, filter.Since.UTC().UnixNano())
	}
	if !filter.Until.IsZero() {
		clauses = append(clauses, "timestamp <= ?")
		args = append(args, filter.Until.UTC().UnixNano())
	}

	query := "SELECT timestamp, resolver, protocol, url, domain, resolved_ip, status_code, dns_ms, tcp_ms, tls_ms, ttfb_ms, total_ms, error FROM http_samples"
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY timestamp ASC"
	if filter.Limit > 0 {
		query += " LIMIT ?"
		args = append(args, filter.Limit)
	}

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query http samples: %w", err)
	}
	defer rows.Close()

	var out []probe.HTTPSample
	for rows.Next() {
		var tsNano int64
		var protoStr string
		var sample probe.HTTPSample
		if err := rows.Scan(
			&tsNano,
			&sample.Resolver,
			&protoStr,
			&sample.URL,
			&sample.Domain,
			&sample.ResolvedIP,
			&sample.StatusCode,
			&sample.DNSMs,
			&sample.TCPMs,
			&sample.TLSMs,
			&sample.TTFBMs,
			&sample.TotalMs,
			&sample.Error,
		); err != nil {
			return nil, fmt.Errorf("scan http sample: %w", err)
		}
		sample.Timestamp = time.Unix(0, tsNano).UTC()
		sample.Protocol = config.Protocol(protoStr)
		out = append(out, sample)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate http samples: %w", err)
	}
	return out, nil
}
