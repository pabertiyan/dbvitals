![DBVitals — database health diagnostics](assets/dbvitals-banner.svg)

# DBVitals

Read-only PostgreSQL diagnostics for developers and DBAs. DBVitals turns database state into clear findings, supporting evidence, and safe next steps.

> PostgreSQL is the currently supported engine. MySQL and SQL Server support are not implemented yet.

## What it checks

- Database size and client connection usage.
- Visible session states, wait events, and connection age.
- Current lock blockers and wait duration.
- Tables without primary keys and foreign keys without a supporting index.
- Exact duplicate index candidates, large indexes with no recorded scans, and large tables with repeated sequential scans.
- Top 20 aggregated statements by cumulative execution time when `pg_stat_statements` is available.

Index findings include evidence and a safe review step. DBVitals never creates, changes, or drops database objects. Missing primary keys and usage-statistic signals are informational; only foreign keys without a supporting index and exact duplicate candidates raise a warning.

## Quick start

Requires Go 1.25 or newer. PostgreSQL version compatibility has not yet been validated across a broad version range.

```sh
cp .env.example .env
# Edit .env with your PostgreSQL connection settings.
make build
./dbvitals check
```

## Reports

JSON is the default. HTML is a standalone report suitable for a browser or sharing.

```sh
./dbvitals check --format json --output report.json
./dbvitals check --format html --output report.html
```

Reports include the database-level statistics reset time. Table-level counters can be reset separately, so treat unused-index and sequential-scan findings as review signals. Confirm statistics history and inspect representative query plans before making schema changes. The report lists up to 500 review candidates.

## Configuration

DBVitals loads `.env`; process environment variables take precedence.

| Variable | Required | Default | Description |
| --- | --- | --- | --- |
| `DATABASE_HOST` | Yes | — | PostgreSQL host or IP address |
| `DATABASE_PORT` | Yes | — | PostgreSQL TCP port |
| `DATABASE_USERNAME` | Yes | — | Database account |
| `DATABASE_PASSWORD` | No | Empty | Database password |
| `DATABASE_NAME` | Yes | — | Database to inspect |
| `DATABASE_SSLMODE` | No | `verify-full` | TLS mode; use `disable` for local development without TLS |
| `DATABASE_CONNECT_TIMEOUT` | No | `5s` | Connection and diagnostic query timeout |

For remote databases, use `verify-full` and make the server CA available to Go's system certificate pool. Keep `.env` local and untracked. Do not paste credentials into command arguments or commit them.

## Query workload statistics

Query statistics are optional. A DBA must add `pg_stat_statements` to `shared_preload_libraries`, restart PostgreSQL, and install the extension in the target database. DBVitals does not enable extensions or change server configuration. Statistics are scoped to the current database and configured account; query text and parameter values are not collected.

## Safety and limitations

DBVitals sets `default_transaction_read_only=on`, uses one database connection, and runs read-only catalog and statistics queries. It does not collect SQL query text, change database objects or configuration, or terminate sessions. A database account with read-only permissions is recommended.

PostgreSQL may hide session or lock details belonging to other accounts. Full visibility may require `pg_read_all_stats`; lock mapping also requires permission to execute `pg_blocking_pids`. Database size is allocated database storage, not free filesystem space. Connection usage includes DBVitals itself, and reserved PostgreSQL slots can reduce the usable limit. A clean report is a point-in-time snapshot, not proof that the database has no issues.

## Build and release

Build or install the current platform binary:

```sh
make build
make install
```

Build release binaries for Linux amd64/arm64, macOS amd64/arm64, and Windows amd64:

```sh
VERSION=0.1.0 make release
```

Versioned binaries are written to `dist/`. Upload the appropriate assets to a GitHub Release. Release builds disable CGO and trim local paths.

```sh
make clean
```
