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

	pragmas := []string{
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

// PruneOlderThan removes probe samples with timestamps strictly older than cutoff.
func (s *Store) PruneOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	res, err := s.db.ExecContext(
		ctx,
		"DELETE FROM probe_samples WHERE timestamp < ?",
		cutoff.UTC().UnixNano(),
	)
	if err != nil {
		return 0, fmt.Errorf("prune samples: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return affected, nil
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
