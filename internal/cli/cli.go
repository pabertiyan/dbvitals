package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"strings"

	"github.com/pabertiyan/dbvitals/internal/config"
	"github.com/pabertiyan/dbvitals/internal/postgres"
	"github.com/pabertiyan/dbvitals/internal/report"
)

func Run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		printUsage(stdout)
		return 0
	}
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintln(stdout, report.ToolVersion)
		return 0
	}
	if args[0] != "check" {
		fmt.Fprintln(stderr, "dbvitals: unknown command; use `dbvitals help`")
		return 2
	}

	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	flags.SetOutput(stderr)
	format := flags.String("format", "json", "Report format: json or html")
	output := flags.String("output", "", "Write report to a file instead of stdout")
	if err := flags.Parse(args[1:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 {
		fmt.Fprintln(stderr, "dbvitals: check does not accept positional arguments")
		return 2
	}
	if *format != "json" && *format != "html" {
		fmt.Fprintln(stderr, "dbvitals: --format must be json or html")
		return 2
	}

	result := report.New()
	settings, err := config.Load()
	if err != nil {
		result.AddCheck(report.Check{ID: "postgres.config", Name: "Configuration", Status: "ERROR", Summary: "Database configuration is invalid or incomplete.", Detail: err.Error()})
		return writeResult(stdout, stderr, *output, *format, result, 1)
	}

	snapshot, err := postgres.Inspect(context.Background(), settings)
	result.Target.Database = snapshot.Identity.Database
	result.Target.ServerVersion = snapshot.Identity.ServerVersion
	result.Target.ServerVersionNo = snapshot.Identity.ServerVersionNo
	if err != nil {
		detail := "Could not connect. Check host, port, network reachability, credentials, and SSL mode."
		if strings.HasPrefix(err.Error(), "identify PostgreSQL server:") {
			detail = "Connected, but could not read server identity. Check database permissions and server compatibility."
		} else if strings.HasPrefix(err.Error(), "read PostgreSQL") {
			result.AddCheck(report.Check{ID: "postgres.connection", Name: "PostgreSQL connection", Status: "OK", Summary: "Connected and identified the server using a read-only connection."})
			result.AddCheck(report.Check{ID: "postgres.diagnostics", Name: "PostgreSQL diagnostics", Status: "ERROR", Summary: "Could not read one or more capacity or activity metrics.", Detail: "Check permission to read database size and pg_stat_activity, and confirm the PostgreSQL version exposes backend_type and wait-event columns."})
			return writeResult(stdout, stderr, *output, *format, result, 1)
		}
		result.AddCheck(report.Check{ID: "postgres.connection", Name: "PostgreSQL connection", Status: "ERROR", Summary: "Could not connect or identify the PostgreSQL server.", Detail: detail})
		return writeResult(stdout, stderr, *output, *format, result, 1)
	}
	result.AddCheck(report.Check{ID: "postgres.connection", Name: "PostgreSQL connection", Status: "OK", Summary: "Connected and identified the server using a read-only connection."})
	connectionPercent := float64(snapshot.ClientConnections) / float64(snapshot.MaxConnections) * 100
	connectionStatus := "OK"
	connectionSummary := "Client connections compared with the configured max_connections limit. Includes the DBVitals connection; reserved PostgreSQL slots can reduce the usable limit."
	if connectionPercent >= 80 {
		connectionStatus = "WARN"
		connectionSummary = "Connection usage is at least 80% of max_connections. This is a heuristic warning; includes the DBVitals connection and reserved slots can reduce the usable limit."
	}
	result.AddMetric(report.Metric{
		ID: "postgres.database_size", Name: "Current database size", Value: snapshot.DatabaseSize, Unit: "bytes",
		Display: formatBytes(snapshot.DatabaseSize), Status: "INFO",
		Summary: "Allocated size of this database only; it does not show free space on the database server's filesystem.",
	})
	result.AddMetric(report.Metric{
		ID: "postgres.connection_usage", Name: "Client connections", Value: snapshot.ClientConnections, Unit: "connections",
		Display: fmt.Sprintf("%d / %d (%.1f%%)", snapshot.ClientConnections, snapshot.MaxConnections, connectionPercent),
		Status:  connectionStatus, Percent: math.Round(connectionPercent*10) / 10, Limit: snapshot.MaxConnections, Summary: connectionSummary,
	})
	result.AddMetric(report.Metric{
		ID: "postgres.oldest_visible_connection", Name: "Oldest visible connection", Value: snapshot.OldestConnection.Int64, Unit: "seconds",
		Display: formatAge(snapshot.OldestConnection.Int64, snapshot.OldestConnection.Valid), Status: "INFO",
		Summary: "Age since backend_start for the oldest visible client connection, excluding DBVitals itself. Full visibility may require pg_read_all_stats.",
	})
	result.Breakdowns = append(result.Breakdowns,
		report.Breakdown{
			ID: "postgres.connection_states", Name: "Connections by state",
			Note:  "Other client connections only; DBVitals itself is excluded. Restricted session details appear as unavailable.",
			Items: reportCounts(snapshot.ConnectionStates),
		},
		report.Breakdown{
			ID: "postgres.wait_events", Name: "Current wait events",
			Note:  "Top 10 non-null wait events from other client connections. Restricted stats can hide events; this is a point-in-time view.",
			Items: reportCounts(snapshot.WaitEvents),
		},
	)
	result.IndexSummary = report.IndexSummary{
		Indexes: snapshot.IndexSummary.Indexes, Tables: snapshot.IndexSummary.Tables,
		TablesWithoutPK: snapshot.IndexSummary.TablesWithoutPK, UnusedIndexes: snapshot.IndexSummary.UnusedIndexes,
		DuplicateIndexes: snapshot.IndexSummary.DuplicateIndexes, ForeignKeysNoIndex: snapshot.IndexSummary.ForeignKeysNoIndex,
		SeqScanReviewTables: snapshot.IndexSummary.SeqScanReviewTables,
	}
	if snapshot.IndexSummary.StatisticsResetAt.Valid {
		resetAt := snapshot.IndexSummary.StatisticsResetAt.Time
		result.IndexSummary.StatisticsResetAt = &resetAt
	}
	for _, finding := range snapshot.IndexFindings {
		result.IndexFindings = append(result.IndexFindings, report.IndexFinding{
			Kind: finding.Kind, Schema: finding.Schema, Table: finding.Table, Object: finding.Object,
			Detail: finding.Detail, Impact: finding.Impact, NextStep: indexNextStep(finding.Kind),
		})
	}
	indexCheck := report.Check{ID: "postgres.index_review", Name: "Index and key review", Status: "OK", Summary: "No index or key review candidates were found."}
	switch {
	case snapshot.IndexNote != "":
		indexCheck.Status = "INFO"
		indexCheck.Summary = "Index and key review is incomplete."
		indexCheck.Detail = snapshot.IndexNote
	case snapshot.IndexSummary.ForeignKeysNoIndex > 0 || snapshot.IndexSummary.DuplicateIndexes > 0:
		indexCheck.Status = "WARN"
		indexCheck.Summary = fmt.Sprintf("Found %d foreign key(s) without a supporting index and %d structurally duplicate index candidate(s). Review the details before making schema changes.", snapshot.IndexSummary.ForeignKeysNoIndex, snapshot.IndexSummary.DuplicateIndexes)
		indexCheck.Detail = "These are performance review signals, not instructions to add or drop an index."
	case len(snapshot.IndexFindings) > 0:
		indexCheck.Status = "INFO"
		indexCheck.Summary = fmt.Sprintf("Found %d review candidate(s); these do not by themselves indicate a schema defect.", len(snapshot.IndexFindings))
		indexCheck.Detail = "Unused-index and sequential-scan signals depend on statistics history; tables without primary keys may be intentional."
	}
	result.AddCheck(indexCheck)
	for _, wait := range snapshot.LockWaits {
		item := report.LockWait{
			BlockedPID: wait.BlockedPID, BlockerPID: wait.BlockerPID, BlockerType: wait.BlockerType,
			LockType: wait.LockType, LockMode: wait.LockMode,
			WaitDisplay: formatAge(wait.WaitSeconds.Int64, wait.WaitSeconds.Valid),
		}
		if wait.WaitSeconds.Valid {
			seconds := wait.WaitSeconds.Int64
			item.WaitSeconds = &seconds
		} else {
			item.WaitDisplay = "Just started / unavailable"
		}
		result.LockWaits = append(result.LockWaits, item)
	}
	lockCheck := report.Check{ID: "postgres.lock_waits", Name: "Lock waits", Status: "OK", Summary: "No visible client sessions were blocked on locks at snapshot time."}
	switch {
	case snapshot.LockNote != "":
		lockCheck.Status = "INFO"
		lockCheck.Summary = "Lock-wait mapping is unavailable for this connection."
		lockCheck.Detail = snapshot.LockNote
	case len(snapshot.LockWaits) > 0:
		lockCheck.Status = "WARN"
		lockCheck.Summary = fmt.Sprintf("Found %d visible lock-wait relationship(s) at snapshot time; see the report for blockers and wait duration.", len(snapshot.LockWaits))
		lockCheck.Detail = "Lock waits can clear immediately after this point-in-time scan."
	}
	result.AddCheck(lockCheck)
	queryCheck := report.Check{ID: "postgres.query_stats", Name: "Query workload", Status: "OK"}
	switch {
	case snapshot.QueryStatsNote != "":
		queryCheck.Status = "INFO"
		queryCheck.Summary = "Cumulative query statistics are unavailable."
		queryCheck.Detail = snapshot.QueryStatsNote
	case len(snapshot.QueryStats) == 0:
		queryCheck.Summary = "No tracked statements were found for this database and DBVitals database account."
	default:
		queryCheck.Summary = fmt.Sprintf("Showing %d tracked statements ranked by cumulative execution time for this database and DBVitals database account.", len(snapshot.QueryStats))
	}
	result.AddCheck(queryCheck)
	for _, stat := range snapshot.QueryStats {
		result.QueryStats = append(result.QueryStats, report.QueryStat{
			Fingerprint: stat.Fingerprint, Calls: stat.Calls, TotalExecTimeMS: stat.TotalTimeMS,
			MeanExecTimeMS: stat.MeanTimeMS, MaxExecTimeMS: stat.MaxTimeMS, Rows: stat.Rows,
			SharedBlocksHit: stat.SharedHits, SharedBlocksRead: stat.SharedReads,
			TempBlocksRead: stat.TempReads, TempBlocksWritten: stat.TempWrites,
		})
	}
	return writeResult(stdout, stderr, *output, *format, result, 0)
}

func reportCounts(counts []postgres.Count) []report.BreakdownItem {
	items := make([]report.BreakdownItem, 0, len(counts))
	var total int64
	for _, count := range counts {
		total += count.Count
	}
	for _, count := range counts {
		item := report.BreakdownItem{Name: count.Name, Count: count.Count}
		if total > 0 {
			item.Percent = math.Round(float64(count.Count)/float64(total)*1000) / 10
		}
		items = append(items, item)
	}
	return items
}

func indexNextStep(kind string) string {
	switch kind {
	case "TABLE_WITHOUT_PRIMARY_KEY":
		return "Confirm whether the table needs stable row identity for updates, replication, or application workflows. Check for an existing unique key; some tables intentionally have no primary key."
	case "FOREIGN_KEY_WITHOUT_INDEX":
		return "Review the FK column order, child-table size, and parent delete/update workload. Inspect representative query plans before considering an index."
	case "UNUSED_INDEX":
		return "Check the reset time and recent table-counter resets, then observe a representative workload. Review constraints and query plans before deciding whether the index is needed."
	case "DUPLICATE_INDEX":
		return "Compare both definitions, constraints, and read/write usage. Validate any proposed schema change in a migration and test it against representative queries first."
	case "HIGH_SEQ_SCAN_REVIEW":
		return "Inspect the queries and filters contributing to scans. Review EXPLAIN plans first; run EXPLAIN ANALYZE only with representative data in a safe environment."
	default:
		return "Inspect the object and representative workload before making schema changes."
	}
}

func formatBytes(value int64) string {
	if value < 1024 {
		return fmt.Sprintf("%d B", value)
	}
	units := []string{"KiB", "MiB", "GiB", "TiB"}
	size := float64(value)
	for _, unit := range units {
		size /= 1024
		if size < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.1f %s", size, unit)
		}
	}
	return fmt.Sprintf("%d B", value)
}

func formatAge(seconds int64, valid bool) string {
	if !valid {
		return "None visible"
	}
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%dh %dm", hours, minutes%60)
	}
	days := hours / 24
	return fmt.Sprintf("%dd %dh", days, hours%24)
}

func writeResult(stdout, stderr io.Writer, output, format string, result report.Report, exitCode int) int {
	writer := stdout
	if output != "" {
		file, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
		if err != nil {
			fmt.Fprintf(stderr, "dbvitals: create report: %v\n", err)
			return 2
		}
		if err := file.Chmod(0o600); err != nil {
			file.Close()
			fmt.Fprintf(stderr, "dbvitals: secure report file: %v\n", err)
			return 2
		}
		writer = file
		defer file.Close()
	}
	if err := report.Write(writer, format, result); err != nil {
		fmt.Fprintf(stderr, "dbvitals: write report: %v\n", err)
		return 2
	}
	if exitCode != 0 {
		fmt.Fprintln(stderr, "dbvitals: check failed; see report for details")
	}
	return exitCode
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "DBVitals — PostgreSQL diagnostics")
	fmt.Fprintln(w, "\nUsage:")
	fmt.Fprintln(w, "  dbvitals check [--format json|html] [--output report-file]")
	fmt.Fprintln(w, "  dbvitals version")
	fmt.Fprintln(w, "\nConfiguration is loaded from .env; existing environment variables take precedence.")
}
