package export

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/ye-sandbox/dnsbench/internal/probe"
)

// Format identifies a supported export serialization format.
type Format string

const (
	FormatCSV  Format = "csv"
	FormatJSON Format = "json"
)

// Kind identifies which sample table is exported.
type Kind string

const (
	KindSamples Kind = "samples"
	KindGeoDNS  Kind = "geodns"
)

// WriteSamples writes ProbeSample records in CSV or JSON format.
func WriteSamples(w io.Writer, format Format, samples []probe.ProbeSample) error {
	switch format {
	case FormatCSV:
		return writeSamplesCSV(w, samples)
	case FormatJSON:
		if samples == nil {
			samples = []probe.ProbeSample{}
		}
		return writeJSON(w, samples)
	default:
		return fmt.Errorf("unsupported export format %q", format)
	}
}

// WriteGeoDNS writes GeoDNSSample records in CSV or JSON format.
func WriteGeoDNS(w io.Writer, format Format, samples []probe.GeoDNSSample) error {
	switch format {
	case FormatCSV:
		return writeGeoDNSCSV(w, samples)
	case FormatJSON:
		if samples == nil {
			samples = []probe.GeoDNSSample{}
		}
		return writeJSON(w, samples)
	default:
		return fmt.Errorf("unsupported export format %q", format)
	}
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encode json: %w", err)
	}
	return nil
}

func writeSamplesCSV(w io.Writer, samples []probe.ProbeSample) error {
	cw := csv.NewWriter(w)
	header := []string{"timestamp", "resolver", "protocol", "domain_profile", "domain", "rtt_ms", "rcode", "cold_tls", "error"}
	if err := cw.Write(header); err != nil {
		return fmt.Errorf("write csv header: %w", err)
	}
	for _, s := range samples {
		row := []string{
			s.Timestamp.UTC().Format(time.RFC3339Nano),
			s.Resolver,
			string(s.Protocol),
			string(s.DomainProfile),
			s.Domain,
			strconv.FormatFloat(s.RTTMs, 'f', 3, 64),
			s.RCode,
			strconv.FormatBool(s.ColdTLS),
			s.Error,
		}
		if err := cw.Write(row); err != nil {
			return fmt.Errorf("write csv row: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flush csv: %w", err)
	}
	return nil
}

func writeGeoDNSCSV(w io.Writer, samples []probe.GeoDNSSample) error {
	cw := csv.NewWriter(w)
	header := []string{"timestamp", "resolver", "protocol", "domain", "resolved_ip", "ip_family", "port", "tcp_rtt_ms", "tls_rtt_ms", "total_rtt_ms", "error"}
	if err := cw.Write(header); err != nil {
		return fmt.Errorf("write geodns csv header: %w", err)
	}
	for _, s := range samples {
		row := []string{
			s.Timestamp.UTC().Format(time.RFC3339Nano),
			s.Resolver,
			string(s.Protocol),
			s.Domain,
			s.ResolvedIP,
			s.IPFamily,
			strconv.Itoa(s.Port),
			strconv.FormatFloat(s.TCPRTTMs, 'f', 3, 64),
			strconv.FormatFloat(s.TLSRTTMs, 'f', 3, 64),
			strconv.FormatFloat(s.TotalRTTMs, 'f', 3, 64),
			s.Error,
		}
		if err := cw.Write(row); err != nil {
			return fmt.Errorf("write geodns csv row: %w", err)
		}
	}
	cw.Flush()
	if err := cw.Error(); err != nil {
		return fmt.Errorf("flush geodns csv: %w", err)
	}
	return nil
}
