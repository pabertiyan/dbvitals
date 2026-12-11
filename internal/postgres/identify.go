package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/pabertiyan/dbvitals/internal/config"
)

type Identity struct {
	Database        string `json:"database"`
	ServerVersion   string `json:"server_version"`
	ServerVersionNo string `json:"server_version_num"`
}

type Snapshot struct {
	Identity          Identity
	DatabaseSize      int64
	ClientConnections int64
	MaxConnections    int64
	ConnectionStates  []Count
	WaitEvents        []Count
	OldestConnection  sql.NullInt64
	LockWaits         []LockWait
	LockNote          string
	QueryStats        []QueryStat
	QueryStatsNote    string
	IndexSummary      IndexSummary
	IndexFindings     []IndexFinding
	IndexNote         string
}

type IndexSummary struct {
	Indexes             int64
	Tables              int64
	TablesWithoutPK     int64
	UnusedIndexes       int64
	DuplicateIndexes    int64
	ForeignKeysNoIndex  int64
	SeqScanReviewTables int64
	StatisticsResetAt   sql.NullTime
}

type IndexFinding struct {
	Kind   string
	Schema string
	Table  string
	Object string
	Detail string
	Impact string
}

type Count struct {
	Name  string
	Count int64
}

type LockWait struct {
	BlockedPID  int64
	BlockerPID  int64
	BlockerType string
	LockType    string
	LockMode    string
	WaitSeconds sql.NullInt64
}

type QueryStat struct {
	Fingerprint string
	Calls       int64
	TotalTimeMS float64
	MeanTimeMS  float64
	MaxTimeMS   float64
	Rows        int64
	SharedHits  int64
	SharedReads int64
	TempReads   int64
	TempWrites  int64
}

func Inspect(ctx context.Context, cfg config.Config) (Snapshot, error) {
	db, err := sql.Open("pgx", connectionURL(cfg))
	if err != nil {
		return Snapshot{}, fmt.Errorf("configure PostgreSQL connection: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)

	ctx, cancel := context.WithTimeout(ctx, cfg.ConnectTimeout)
	defer cancel()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Snapshot{}, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer tx.Rollback()

	var snapshot Snapshot
	err = tx.QueryRowContext(ctx, `
		SELECT current_database(), current_setting('server_version'), current_setting('server_version_num')
	`).Scan(&snapshot.Identity.Database, &snapshot.Identity.ServerVersion, &snapshot.Identity.ServerVersionNo)
	if err != nil {
		return Snapshot{}, fmt.Errorf("identify PostgreSQL server: %w", err)
	}
	err = tx.QueryRowContext(ctx, `
		SELECT pg_database_size(current_database())::bigint,
		       current_setting('max_connections')::bigint,
		       (SELECT count(*) FROM pg_stat_activity WHERE backend_type = 'client backend')::bigint
	`).Scan(&snapshot.DatabaseSize, &snapshot.MaxConnections, &snapshot.ClientConnections)
	if err != nil {
		return snapshot, fmt.Errorf("read PostgreSQL capacity metrics: %w", err)
	}
	if snapshot.ConnectionStates, err = readCounts(ctx, tx, `
		SELECT COALESCE(state, 'restricted / unavailable'), count(*)
		FROM pg_stat_activity
		WHERE backend_type = 'client backend' AND pid <> pg_backend_pid()
		GROUP BY state ORDER BY count(*) DESC, state NULLS LAST
	`); err != nil {
		return snapshot, fmt.Errorf("read PostgreSQL connection states: %w", err)
	}
	if snapshot.WaitEvents, err = readCounts(ctx, tx, `
		SELECT COALESCE(wait_event_type, 'unknown') || ' / ' || wait_event, count(*)
		FROM pg_stat_activity
		WHERE backend_type = 'client backend' AND pid <> pg_backend_pid() AND wait_event IS NOT NULL
		GROUP BY wait_event_type, wait_event ORDER BY count(*) DESC, wait_event_type, wait_event LIMIT 10
	`); err != nil {
		return snapshot, fmt.Errorf("read PostgreSQL wait events: %w", err)
	}
	if err = tx.QueryRowContext(ctx, `
		SELECT EXTRACT(EPOCH FROM (clock_timestamp() - min(backend_start)))::bigint
		FROM pg_stat_activity
		WHERE backend_type = 'client backend' AND pid <> pg_backend_pid() AND backend_start IS NOT NULL
	`).Scan(&snapshot.OldestConnection); err != nil {
		return snapshot, fmt.Errorf("read oldest PostgreSQL connection: %w", err)
	}
	if err = savepoint(ctx, tx, "dblens_lock_diagnostics"); err != nil {
		return snapshot, fmt.Errorf("prepare lock diagnostics: %w", err)
	}
	snapshot.LockWaits, snapshot.LockNote = readLockWaits(ctx, tx)
	if err = recoverSavepoint(ctx, tx, "dblens_lock_diagnostics", snapshot.LockNote != ""); err != nil {
		return snapshot, fmt.Errorf("finish lock diagnostics: %w", err)
	}
	if err = savepoint(ctx, tx, "dblens_query_stats"); err != nil {
		return snapshot, fmt.Errorf("prepare query statistics: %w", err)
	}
	snapshot.QueryStats, snapshot.QueryStatsNote = readQueryStats(ctx, tx)
	if err = recoverSavepoint(ctx, tx, "dblens_query_stats", snapshot.QueryStatsNote != ""); err != nil {
		return snapshot, fmt.Errorf("finish query statistics: %w", err)
	}
	if err = savepoint(ctx, tx, "dblens_index_review"); err != nil {
		return snapshot, fmt.Errorf("prepare index review: %w", err)
	}
	snapshot.IndexSummary, snapshot.IndexFindings, snapshot.IndexNote = readIndexReview(ctx, tx)
	if err = recoverSavepoint(ctx, tx, "dblens_index_review", snapshot.IndexNote != ""); err != nil {
		return snapshot, fmt.Errorf("finish index review: %w", err)
	}
	return snapshot, nil
}

func readIndexReview(ctx context.Context, tx *sql.Tx) (IndexSummary, []IndexFinding, string) {
	var summary IndexSummary
	err := tx.QueryRowContext(ctx, `
		SELECT
		  (SELECT count(*) FROM pg_index i JOIN pg_class t ON t.oid=i.indrelid JOIN pg_namespace n ON n.oid=t.relnamespace
		  WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_%')::bigint,
		  (SELECT count(*) FROM pg_class t JOIN pg_namespace n ON n.oid=t.relnamespace
		   WHERE t.relkind IN ('r','p') AND n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_%')::bigint,
		  (SELECT stats_reset FROM pg_stat_database WHERE datname=current_database())
	`).Scan(&summary.Indexes, &summary.Tables, &summary.StatisticsResetAt)
	if err != nil {
		return summary, nil, "Index and constraint inventory could not be read from PostgreSQL catalogs."
	}

	rows, err := tx.QueryContext(ctx, `
		WITH user_tables AS (
		  SELECT c.oid, n.nspname, c.relname
		  FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
		  WHERE c.relkind IN ('r','p') AND n.nspname NOT IN ('pg_catalog','information_schema')
		  AND n.nspname NOT LIKE 'pg_%'
		), findings AS (
		  SELECT 'TABLE_WITHOUT_PRIMARY_KEY'::text AS kind, t.nspname AS schema_name, t.relname AS table_name,
		         ''::text AS object_name, 'No primary-key constraint is defined.'::text AS detail,
		         'Rows may be harder to identify reliably for updates, replication, and data-quality checks.'::text AS impact
		  FROM user_tables t
	  WHERE NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conrelid=t.oid AND c.contype='p')
		  UNION ALL
		  SELECT 'FOREIGN_KEY_WITHOUT_INDEX', n.nspname, t.relname, fk.conname,
		         'No valid index begins with the foreign-key columns.',
		         'Deletes or updates on the referenced table may scan this table; joins can also be slower.'
		  FROM pg_constraint fk JOIN pg_class t ON t.oid=fk.conrelid JOIN pg_namespace n ON n.oid=t.relnamespace
		  WHERE fk.contype='f' AND n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_%'
		    AND NOT EXISTS (
		      SELECT 1 FROM pg_index i
		      WHERE i.indrelid=fk.conrelid AND i.indisvalid AND i.indisready AND i.indpred IS NULL AND i.indexprs IS NULL
		        AND NOT EXISTS (
		          SELECT 1 FROM unnest(fk.conkey) WITH ORDINALITY fkcol(attnum, ord)
		          WHERE NOT EXISTS (
		            SELECT 1 FROM unnest(i.indkey) WITH ORDINALITY idxcol(attnum, ord)
		            WHERE idxcol.ord=fkcol.ord AND idxcol.attnum=fkcol.attnum
		          )
		        )
		    )
		  UNION ALL
		  SELECT 'UNUSED_INDEX', s.schemaname, s.relname, s.indexrelname,
		         format('No scans recorded; index size is %s.', pg_size_pretty(pg_relation_size(s.indexrelid))),
		         'Indexes consume storage and add write overhead. Confirm statistics have accumulated before considering removal.'
		  FROM pg_stat_user_indexes s JOIN pg_index i ON i.indexrelid=s.indexrelid
		  JOIN pg_stat_user_tables t ON t.relid=s.relid
		  WHERE s.idx_scan=0 AND NOT i.indisprimary AND pg_relation_size(s.indexrelid) >= 1048576 AND t.n_live_tup >= 1000
		    AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid=i.indexrelid)
		  UNION ALL
		  SELECT 'DUPLICATE_INDEX', n.nspname, t.relname, duplicate.relname,
		         format('Structurally identical to index %I.', original.relname),
		         'The duplicate may add storage and write cost. Review constraint dependencies and query plans before removal.'
		  FROM pg_index i JOIN pg_class t ON t.oid=i.indrelid JOIN pg_namespace n ON n.oid=t.relnamespace
		  JOIN pg_class duplicate ON duplicate.oid=i.indexrelid
		  JOIN pg_index j ON j.indrelid=i.indrelid AND j.indexrelid < i.indexrelid
		    AND j.indkey::text=i.indkey::text AND j.indclass::text=i.indclass::text
		    AND j.indcollation::text=i.indcollation::text AND j.indoption::text=i.indoption::text
		    AND j.indisunique=i.indisunique AND j.indnatts=i.indnatts AND j.indnkeyatts=i.indnkeyatts
		    AND j.indpred IS NULL AND i.indpred IS NULL AND j.indexprs IS NULL AND i.indexprs IS NULL
		  JOIN pg_class original ON original.oid=j.indexrelid
		  WHERE n.nspname NOT IN ('pg_catalog','information_schema') AND n.nspname NOT LIKE 'pg_%'
		    AND i.indisvalid AND i.indisready AND j.indisvalid AND j.indisready
		    AND duplicate.relam=original.relam
		    AND coalesce(to_jsonb(i)->>'indnullsnotdistinct','false')=coalesce(to_jsonb(j)->>'indnullsnotdistinct','false')
		    AND NOT EXISTS (SELECT 1 FROM pg_constraint c WHERE c.conindid IN (i.indexrelid,j.indexrelid))
		  UNION ALL
		  SELECT 'HIGH_SEQ_SCAN_REVIEW', s.schemaname, s.relname, '',
		         format('%s sequential scans vs %s index scans; estimated live rows: %s.', s.seq_scan, s.idx_scan, s.n_live_tup),
		         'Review query plans and filters before adding an index; sequential scans can be appropriate for many workloads.'
		  FROM pg_stat_user_tables s
		  WHERE s.seq_scan >= 100 AND s.n_live_tup >= 10000 AND s.seq_scan > greatest(coalesce(s.idx_scan,0)*2,100)
		)
		SELECT kind, schema_name, table_name, object_name, detail, impact
		FROM findings ORDER BY kind, schema_name, table_name, object_name LIMIT 500
	`)
	if err != nil {
		return summary, nil, "Index usage statistics could not be read. Check catalog and statistics visibility for this database account."
	}
	defer rows.Close()

	findings := []IndexFinding{}
	for rows.Next() {
		var item IndexFinding
		if err := rows.Scan(&item.Kind, &item.Schema, &item.Table, &item.Object, &item.Detail, &item.Impact); err != nil {
			return summary, nil, "Index review results could not be read completely."
		}
		switch item.Kind {
		case "TABLE_WITHOUT_PRIMARY_KEY":
			summary.TablesWithoutPK++
		case "UNUSED_INDEX":
			summary.UnusedIndexes++
		case "DUPLICATE_INDEX":
			summary.DuplicateIndexes++
		case "FOREIGN_KEY_WITHOUT_INDEX":
			summary.ForeignKeysNoIndex++
		case "HIGH_SEQ_SCAN_REVIEW":
			summary.SeqScanReviewTables++
		}
		findings = append(findings, item)
	}
	if err := rows.Err(); err != nil {
		return summary, nil, "Index review results could not be read completely."
	}
	return summary, findings, ""
}

func readQueryStats(ctx context.Context, tx *sql.Tx) ([]QueryStat, string) {
	var schema string
	err := tx.QueryRowContext(ctx, `
		SELECT n.nspname
		FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace
		WHERE e.extname = 'pg_stat_statements'
	`).Scan(&schema)
	if err == sql.ErrNoRows {
		return nil, "pg_stat_statements is not installed in this database. A DBA must load it through shared_preload_libraries, restart PostgreSQL, and install the extension here; DBVitals makes none of these changes."
	}
	if err != nil {
		return nil, "pg_stat_statements availability could not be checked for this database role."
	}

	view := quoteIdentifier(schema) + `."pg_stat_statements"`
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`
		SELECT COALESCE(queryid::text, 'unavailable'), calls, total_exec_time, mean_exec_time, max_exec_time, rows,
		       shared_blks_hit, shared_blks_read, temp_blks_read, temp_blks_written
		FROM %s
		WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
		  AND userid = (SELECT usesysid FROM pg_user WHERE usename = current_user)
		  AND calls > 0
		ORDER BY total_exec_time DESC
		LIMIT 20
	`, view))
	if err != nil {
		return nil, "pg_stat_statements is unavailable, not loaded, or not readable by this role."
	}
	defer rows.Close()

	stats := []QueryStat{}
	for rows.Next() {
		var item QueryStat
		if err := rows.Scan(&item.Fingerprint, &item.Calls, &item.TotalTimeMS, &item.MeanTimeMS, &item.MaxTimeMS, &item.Rows,
			&item.SharedHits, &item.SharedReads, &item.TempReads, &item.TempWrites); err != nil {
			return nil, "pg_stat_statements returned data that this DBVitals version cannot read."
		}
		stats = append(stats, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "pg_stat_statements could not be read completely by this database role."
	}
	return stats, ""
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func readLockWaits(ctx context.Context, tx *sql.Tx) ([]LockWait, string) {
	var canInspect bool
	if err := tx.QueryRowContext(ctx, `
		SELECT has_function_privilege('pg_catalog.pg_blocking_pids(integer)'::regprocedure, 'EXECUTE')
	`).Scan(&canInspect); err != nil {
		return nil, "Lock-wait details could not be checked with this PostgreSQL version or role."
	}
	if !canInspect {
		return nil, "Lock-wait details are unavailable: the database role cannot execute pg_blocking_pids."
	}

	rows, err := tx.QueryContext(ctx, `
		WITH blocked_sessions AS (
			SELECT pid FROM pg_stat_activity
			WHERE backend_type = 'client backend' AND pid <> pg_backend_pid() AND wait_event_type = 'Lock'
		)
		SELECT blocked.pid, blockers.blocker_pid,
		       CASE WHEN blockers.blocker_pid = 0 THEN 'prepared transaction'
		            ELSE COALESCE(blocker.backend_type, 'hidden or unavailable') END,
		       waiting.locktype, waiting.mode,
		       EXTRACT(EPOCH FROM (clock_timestamp() - min(waiting.waitstart)))::bigint
		FROM blocked_sessions blocked
		CROSS JOIN LATERAL unnest(pg_blocking_pids(blocked.pid)) AS blockers(blocker_pid)
		JOIN pg_locks waiting ON waiting.pid = blocked.pid AND NOT waiting.granted
	LEFT JOIN pg_stat_activity blocker ON blocker.pid = blockers.blocker_pid
		GROUP BY blocked.pid, blockers.blocker_pid, blocker.backend_type, waiting.locktype, waiting.mode
		ORDER BY min(waiting.waitstart) NULLS LAST
		LIMIT 50
	`)
	if err != nil {
		return nil, "Lock-wait details could not be read. Check pg_locks visibility and pg_blocking_pids permission."
	}
	defer rows.Close()

	waits := []LockWait{}
	for rows.Next() {
		var item LockWait
		if err := rows.Scan(&item.BlockedPID, &item.BlockerPID, &item.BlockerType, &item.LockType, &item.LockMode, &item.WaitSeconds); err != nil {
			return nil, "Lock-wait details could not be read. Check pg_locks visibility and pg_blocking_pids permission."
		}
		waits = append(waits, item)
	}
	if err := rows.Err(); err != nil {
		return nil, "Lock-wait details could not be read. Check pg_locks visibility and pg_blocking_pids permission."
	}
	return waits, ""
}

func savepoint(ctx context.Context, tx *sql.Tx, name string) error {
	_, err := tx.ExecContext(ctx, "SAVEPOINT "+name)
	return err
}

func recoverSavepoint(ctx context.Context, tx *sql.Tx, name string, failed bool) error {
	if failed {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT "+name); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, "RELEASE SAVEPOINT "+name)
	return err
}

func readCounts(ctx context.Context, tx *sql.Tx, query string) ([]Count, error) {
	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := []Count{}
	for rows.Next() {
		var item Count
		if err := rows.Scan(&item.Name, &item.Count); err != nil {
			return nil, err
		}
		counts = append(counts, item)
	}
	return counts, rows.Err()
}

func connectionURL(cfg config.Config) string {
	query := url.Values{}
	query.Set("sslmode", cfg.SSLMode)
	query.Set("application_name", "dbvitals")
	query.Set("default_transaction_read_only", "on")
	connection := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(cfg.Username, cfg.Password),
		Host:     net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)),
		Path:     "/" + cfg.Database,
		RawQuery: query.Encode(),
	}
	return connection.String()
}
