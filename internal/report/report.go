package report

import (
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"time"
)

const SchemaVersion = "1"

var ToolVersion = "0.1.0"

type Report struct {
	SchemaVersion string         `json:"schema_version"`
	Tool          string         `json:"tool"`
	ToolVersion   string         `json:"tool_version"`
	GeneratedAt   time.Time      `json:"generated_at"`
	Status        string         `json:"status"`
	Target        Target         `json:"target"`
	Checks        []Check        `json:"checks"`
	Metrics       []Metric       `json:"metrics"`
	Breakdowns    []Breakdown    `json:"breakdowns"`
	IndexSummary  IndexSummary   `json:"index_summary"`
	IndexFindings []IndexFinding `json:"index_findings"`
	IndexNote     string         `json:"index_note,omitempty"`
	LockWaits     []LockWait     `json:"lock_waits"`
	QueryStats    []QueryStat    `json:"query_stats"`
}

type Target struct {
	Engine          string `json:"engine"`
	Database        string `json:"database,omitempty"`
	ServerVersion   string `json:"server_version,omitempty"`
	ServerVersionNo string `json:"server_version_num,omitempty"`
}

type Check struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
	Detail  string `json:"detail,omitempty"`
}

type Metric struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Value   int64   `json:"value"`
	Unit    string  `json:"unit"`
	Display string  `json:"display"`
	Status  string  `json:"status"`
	Percent float64 `json:"percent,omitempty"`
	Limit   int64   `json:"limit,omitempty"`
	Summary string  `json:"summary"`
}

type Breakdown struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Note  string          `json:"note"`
	Items []BreakdownItem `json:"items"`
}

type BreakdownItem struct {
	Name    string  `json:"name"`
	Count   int64   `json:"count"`
	Percent float64 `json:"-"`
}

type IndexSummary struct {
	Indexes             int64      `json:"indexes"`
	Tables              int64      `json:"tables"`
	TablesWithoutPK     int64      `json:"tables_without_primary_key"`
	UnusedIndexes       int64      `json:"unused_indexes"`
	DuplicateIndexes    int64      `json:"duplicate_indexes"`
	ForeignKeysNoIndex  int64      `json:"foreign_keys_without_index"`
	SeqScanReviewTables int64      `json:"high_sequential_scan_tables"`
	StatisticsResetAt   *time.Time `json:"statistics_reset_at,omitempty"`
}

type IndexFinding struct {
	Kind     string `json:"kind"`
	Schema   string `json:"schema"`
	Table    string `json:"table"`
	Object   string `json:"object,omitempty"`
	Detail   string `json:"detail"`
	Impact   string `json:"impact"`
	NextStep string `json:"next_step"`
}

type LockWait struct {
	BlockedPID  int64  `json:"blocked_pid"`
	BlockerPID  int64  `json:"blocker_pid"`
	BlockerType string `json:"blocker_type"`
	LockType    string `json:"lock_type"`
	LockMode    string `json:"lock_mode"`
	WaitSeconds *int64 `json:"wait_seconds,omitempty"`
	WaitDisplay string `json:"wait_display"`
}

type QueryStat struct {
	Fingerprint       string  `json:"fingerprint"`
	Calls             int64   `json:"calls"`
	TotalExecTimeMS   float64 `json:"total_exec_time_ms"`
	MeanExecTimeMS    float64 `json:"mean_exec_time_ms"`
	MaxExecTimeMS     float64 `json:"max_exec_time_ms"`
	Rows              int64   `json:"rows"`
	SharedBlocksHit   int64   `json:"shared_blocks_hit"`
	SharedBlocksRead  int64   `json:"shared_blocks_read"`
	TempBlocksRead    int64   `json:"temp_blocks_read"`
	TempBlocksWritten int64   `json:"temp_blocks_written"`
}

func New() Report {
	return Report{
		SchemaVersion: SchemaVersion,
		Tool:          "DBVitals",
		ToolVersion:   ToolVersion,
		GeneratedAt:   time.Now().UTC(),
		Status:        "ERROR",
		Target:        Target{Engine: "PostgreSQL"},
		Checks:        []Check{},
		Metrics:       []Metric{},
		Breakdowns:    []Breakdown{},
		IndexFindings: []IndexFinding{},
		LockWaits:     []LockWait{},
		QueryStats:    []QueryStat{},
	}
}

func (r *Report) AddCheck(check Check) {
	r.Checks = append(r.Checks, check)
	if check.Status == "ERROR" {
		r.Status = "ERROR"
		return
	}
	if check.Status == "WARN" && r.Status != "ERROR" {
		r.Status = "WARN"
		return
	}
	if r.Status == "ERROR" && len(r.Checks) == 1 {
		r.Status = "OK"
	}
}

func (r *Report) AddMetric(metric Metric) {
	r.Metrics = append(r.Metrics, metric)
	if metric.Status == "ERROR" {
		r.Status = "ERROR"
	} else if metric.Status == "WARN" && r.Status != "ERROR" {
		r.Status = "WARN"
	}
}

func Write(w io.Writer, format string, value Report) error {
	switch format {
	case "json":
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(value)
	case "html":
		return htmlReport.Execute(w, value)
	default:
		return fmt.Errorf("unsupported report format %q", format)
	}
}

var htmlReport = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>DBVitals · PostgreSQL diagnostics</title>
  <style>
    :root { color-scheme:light; --ink:#172238; --muted:#68758b; --line:#e3e9f2; --blue:#315be8; --blue-soft:#edf2ff; --green:#117a55; --green-soft:#e9f7ef; --red:#b42318; --red-soft:#fff0ee; --amber:#9b6000; --amber-soft:#fff5df; --surface:#fff; --canvas:#f3f6fb; --shadow:0 12px 34px #1722380b }
    * { box-sizing:border-box }
    html { scroll-behavior:smooth; scroll-padding-top:82px }
    body { margin:0; color:var(--ink); background:var(--canvas); font:14px/1.55 Inter,ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif }
    main { width:min(100% - 36px,1080px); margin:34px auto 52px }
    .hero { padding:30px 34px; color:#fff; border-radius:22px; background:radial-gradient(circle at 87% 10%,#516eef 0,transparent 30%),linear-gradient(125deg,#14254a,#213a78); box-shadow:0 18px 44px #20397426 }
    .hero-top,.hero-bottom,.section-heading,.metric-top,.bar-label { display:flex; align-items:center; justify-content:space-between; gap:16px }
    .brand { display:flex; align-items:center; gap:10px; color:#dce5ff; font-size:11px; font-weight:800; letter-spacing:.13em; text-transform:uppercase }
    .brand-mark { display:grid; width:30px; height:30px; place-items:center; border:1px solid #ffffff38; border-radius:9px; color:#fff; font-size:12px; letter-spacing:-.04em }
    h1 { margin:28px 0 4px; font-size:clamp(28px,4vw,40px); line-height:1.08; letter-spacing:-.045em }
    .hero-copy { margin:0; color:#cbd7f1; font-size:14px }
    .hero-meta { display:flex; flex-wrap:wrap; gap:9px; margin-top:22px }
    .meta-chip { padding:6px 10px; border:1px solid #ffffff27; border-radius:999px; color:#e4ebfb; background:#ffffff0c; font-size:11px }
    .meta-chip strong { color:#fff; font-weight:700 }
    .status { display:inline-flex; align-items:center; gap:7px; padding:6px 10px; border-radius:999px; background:#ffffff16; color:#fff; font-size:10px; font-weight:850; letter-spacing:.1em }
    .status::before { width:7px; height:7px; border-radius:50%; background:currentColor; content:"" }
    .status-ok { color:#a9f0ca; background:#ffffff12 }
    .status-warn { color:#ffda8b; background:#ffffff12 }
    .status-error { color:#ffaaa6; background:#ffffff12 }
    .section-nav { position:sticky; z-index:5; top:10px; display:flex; gap:5px; overflow-x:auto; margin:14px 0 4px; padding:7px; border:1px solid #e4eaf3; border-radius:14px; background:#ffffffed; box-shadow:0 7px 22px #1828470b; backdrop-filter:blur(12px) }
    .section-nav a { flex:none; padding:7px 11px; border-radius:9px; color:#59677d; font-size:11px; font-weight:700; text-decoration:none }
    .section-nav a:hover,.section-nav a:focus-visible { color:var(--blue); background:var(--blue-soft); outline:none }
    .section { margin-top:26px }
    .section-heading { margin-bottom:12px; align-items:flex-end }
    .eyebrow { color:var(--blue); font-size:10px; font-weight:850; letter-spacing:.13em; text-transform:uppercase }
    h2 { margin:3px 0 0; font-size:21px; line-height:1.2; letter-spacing:-.035em }
    .section-caption { margin:0; color:var(--muted); font-size:12px }
    .metrics { display:grid; grid-template-columns:repeat(auto-fit,minmax(210px,1fr)); gap:12px }
    .metric,.panel,.breakdown,.notice { min-width:0; border:1px solid var(--line); border-radius:16px; background:var(--surface); box-shadow:var(--shadow) }
    .metric { padding:17px 18px 16px; border-top:3px solid #dce5ff }
    .metric:has(.metric-status-warn) { border-top-color:#f1bf5b }
    .metric-name { color:#68758b; font-size:11px; font-weight:750; letter-spacing:.035em }
    .metric-status,.check-status { flex:none; padding:4px 7px; border-radius:999px; color:var(--blue); background:var(--blue-soft); font-size:9px; font-weight:850; letter-spacing:.06em }
    .metric-status-ok,.check-status-ok { color:var(--green); background:var(--green-soft) }
    .metric-status-warn,.check-status-warn { color:var(--amber); background:var(--amber-soft) }
    .metric-status-error,.check-status-error { color:var(--red); background:var(--red-soft) }
    .metric-value { margin-top:11px; overflow-wrap:anywhere; font-size:clamp(24px,3vw,31px); font-weight:820; line-height:1.1; letter-spacing:-.045em; font-variant-numeric:tabular-nums }
    .metric-summary { min-height:36px; margin:9px 0 0; color:var(--muted); font-size:11px }
    .breakdowns { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:12px }
    .breakdown { padding:18px 19px }
    .breakdown h3 { margin:0; font-size:14px; letter-spacing:-.02em }
    .breakdown-note { margin:5px 0 15px; color:var(--muted); font-size:11px }
    .bar-item + .bar-item { margin-top:12px }
    .bar-label { margin-bottom:5px; color:#35435b; font-size:11px }
    .bar-label strong { color:#53627a; font-variant-numeric:tabular-nums }
    progress { display:block; width:100%; height:7px; overflow:hidden; border:0; border-radius:99px; appearance:none; background:#edf1f7 }
    progress::-webkit-progress-bar { border-radius:99px; background:#edf1f7 }
    progress::-webkit-progress-value { border-radius:99px; background:linear-gradient(90deg,#7995ff,#315be8) }
    progress::-moz-progress-bar { border-radius:99px; background:linear-gradient(90deg,#7995ff,#315be8) }
    .breakdown-waits progress::-webkit-progress-value { background:linear-gradient(90deg,#ffd77b,#df970d) }
    .breakdown-waits progress::-moz-progress-bar { background:linear-gradient(90deg,#ffd77b,#df970d) }
    .empty-state { padding:24px 18px; border:1px dashed #d5deeb; border-radius:12px; color:var(--muted); background:#f9fbfe; text-align:center; font-size:12px }
    .panel { padding:20px 22px }
    .panel-head { display:flex; align-items:flex-start; justify-content:space-between; gap:16px; margin-bottom:14px }
    .panel-head h2 { margin:0 }
    .panel-note { margin:5px 0 0; color:var(--muted); font-size:11px }
    .table-wrap { overflow:auto; border:1px solid var(--line); border-radius:11px }
    table { width:100%; border-collapse:collapse; font-variant-numeric:tabular-nums }
    th { position:sticky; top:0; z-index:1; padding:10px 11px; color:#66748b; background:#f7f9fc; font-size:9px; font-weight:800; letter-spacing:.07em; text-align:right; text-transform:uppercase; white-space:nowrap }
    td { padding:10px 11px; border-top:1px solid #edf0f5; color:#344158; font-size:11px; text-align:right; white-space:nowrap }
    tbody tr:nth-child(even) { background:#fafbfd }
    tbody tr:hover { background:#f1f5ff }
    th:first-child,td:first-child { text-align:left }
    .query-table { min-width:940px }
    .lock-table { min-width:660px }
    .fingerprint { color:#3151b9; font-family:ui-monospace,SFMono-Regular,Menlo,monospace; font-size:10px; font-weight:700 }
    .finding-controls { display:grid; grid-template-columns:minmax(220px,1fr) minmax(190px,260px) auto; align-items:end; gap:10px; margin:0 0 12px }
    .finding-field { display:grid; gap:5px; color:#58677f; font-size:10px; font-weight:750 }
    .finding-field input,.finding-field select { width:100%; min-height:40px; padding:8px 11px; border:1px solid #dce3ee; border-radius:10px; color:var(--ink); background:#fff; font:inherit; font-size:12px }
    .finding-field input:focus,.finding-field select:focus { border-color:#7190ff; outline:3px solid #315be822 }
    .finding-count { margin:0 0 9px; color:var(--muted); font-size:11px }
    .stats-context { margin:10px 2px 0; color:var(--muted); font-size:11px }
    .index-table { min-width:1120px }
    .notice-list { display:grid; gap:9px; margin:16px 0 0 }
    .notice { display:grid; grid-template-columns:34px minmax(0,1fr); gap:12px; padding:14px 16px; border-color:#d9e3ff; background:linear-gradient(110deg,#f8faff,#fff) }
    .notice-mark { display:grid; width:32px; height:32px; place-items:center; border-radius:10px; color:var(--blue); background:var(--blue-soft); font-weight:850 }
    .notice h3 { margin:0; font-size:12px }
    .notice p { margin:3px 0 0; color:#5b6980; font-size:11px; overflow-wrap:anywhere }
    .checks { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:9px }
    .check { display:grid; grid-template-columns:minmax(0,1fr) auto; gap:4px 12px; padding:13px 14px; border:1px solid var(--line); border-radius:12px; background:#fff }
    .check-name { font-size:11px; font-weight:800 }
    .check-summary,.check-detail { grid-column:1/-1; margin:0; color:#66748b; font-size:11px }
    .check-detail { color:var(--red) }
    .footer { display:flex; justify-content:space-between; gap:16px; padding:20px 3px 0; color:#78859a; font-size:10px }
    @media(max-width:680px) { main { width:min(100% - 22px,1080px); margin:14px auto 34px } .hero { padding:23px 21px; border-radius:18px } .breakdowns,.checks { grid-template-columns:1fr } .section { margin-top:22px } .panel { padding:16px } .panel-head { display:block } .panel-note { margin-top:7px } .finding-controls { grid-template-columns:1fr } .footer { display:block } }
    @media print { :root { --canvas:#fff } body { background:#fff } main { width:100%; margin:0 } .hero { color:#111; border:1px solid #cbd3df; background:#fff; box-shadow:none } .brand,.hero-copy,.meta-chip,.meta-chip strong { color:#39465a } .meta-chip { border-color:#dce2eb; background:#fff } .section-nav { display:none } .metric,.panel,.breakdown,.notice { box-shadow:none; break-inside:avoid } .table-wrap { overflow:visible } .query-table,.lock-table { min-width:0; font-size:8px } th,td { padding:5px 6px } }
  </style>
</head>
<body><main>
  <header class="hero">
    <div class="hero-top"><div class="brand"><span class="brand-mark">DB</span>{{.Tool}} <span>· {{.ToolVersion}}</span></div>
      <span class="status{{if eq .Status "WARN"}} status-warn{{else if eq .Status "ERROR"}} status-error{{else}} status-ok{{end}}">{{.Status}}</span>
    </div>
    <h1>PostgreSQL diagnostic report</h1>
    <p class="hero-copy">Read-only snapshot of database capacity, connection activity, locks, and query workload.</p>
    <div class="hero-meta">
      <span class="meta-chip">Database <strong>{{if .Target.Database}}{{.Target.Database}}{{else}}Unavailable{{end}}</strong></span>
      <span class="meta-chip">Server <strong>{{if .Target.ServerVersion}}{{.Target.ServerVersion}}{{else}}Unavailable{{end}}</strong></span>
      <span class="meta-chip">Generated <strong>{{.GeneratedAt.Format "02 Jan 2006 · 15:04 UTC"}}</strong></span>
    </div>
  </header>
  <nav class="section-nav" aria-label="Report sections">
    <a href="#capacity">Capacity</a><a href="#activity">Activity</a><a href="#indexes">Indexes & keys</a><a href="#locks">Lock waits</a><a href="#query-workload">Query workload</a><a href="#checks">Checks</a>
  </nav>
  {{range .Checks}}{{if eq .Status "INFO"}}<aside class="notice-list"><div class="notice" role="status"><div class="notice-mark">i</div><div><h3>{{.Name}} · informational</h3><p>{{.Summary}}</p>{{if .Detail}}<p>{{.Detail}}</p>{{end}}</div></div></aside>{{end}}{{end}}
  <section class="section" id="capacity">
    <div class="section-heading"><div><span class="eyebrow">01 / Snapshot</span><h2>Capacity at a glance</h2></div><p class="section-caption">Current values · captured once</p></div>
    {{if .Metrics}}<div class="metrics" aria-label="Database capacity metrics">
      {{range .Metrics}}<article class="metric"><div class="metric-top"><span class="metric-name">{{.Name}}</span><span class="metric-status{{if eq .Status "WARN"}} metric-status-warn{{else if eq .Status "ERROR"}} metric-status-error{{else if eq .Status "OK"}} metric-status-ok{{end}}">{{.Status}}</span></div><div class="metric-value">{{.Display}}</div><p class="metric-summary">{{.Summary}}</p></article>{{end}}
    </div>{{else}}<div class="empty-state">Capacity metrics are unavailable for this report.</div>{{end}}
  </section>
  <section class="section" id="activity">
    <div class="section-heading"><div><span class="eyebrow">02 / Connections</span><h2>Activity breakdown</h2></div><p class="section-caption">Visible client sessions only</p></div>
    {{if .Breakdowns}}<div class="breakdowns" aria-label="Connection activity breakdowns">
      {{range .Breakdowns}}<article class="breakdown{{if eq .ID "postgres.wait_events"}} breakdown-waits{{end}}"><h3>{{.Name}}</h3><p class="breakdown-note">{{.Note}}</p>{{range .Items}}<div class="bar-item"><div class="bar-label"><span>{{.Name}}</span><strong>{{.Count}} · {{printf "%.1f" .Percent}}%</strong></div><progress max="100" value="{{printf "%.1f" .Percent}}" aria-label="{{.Name}} {{printf "%.1f" .Percent}} percent"></progress></div>{{else}}<div class="empty-state">None observed</div>{{end}}</article>{{end}}
    </div>{{else}}<div class="empty-state">No connection breakdowns are available.</div>{{end}}
  </section>
  <section class="section" id="indexes">
    <div class="section-heading"><div><span class="eyebrow">03 / Schema health</span><h2>Indexes and keys</h2></div><p class="section-caption">Catalog checks and workload-statistic signals</p></div>
    <div class="metrics" aria-label="Index and key summary">
      <article class="metric"><span class="metric-name">User tables</span><div class="metric-value">{{.IndexSummary.Tables}}</div><p class="metric-summary">Ordinary and partitioned tables across non-system schemas.</p></article>
      <article class="metric"><span class="metric-name">Indexes</span><div class="metric-value">{{.IndexSummary.Indexes}}</div><p class="metric-summary">Indexes attached to tables in non-system schemas.</p></article>
      <article class="metric"><span class="metric-name">Tables without primary key</span><div class="metric-value">{{.IndexSummary.TablesWithoutPK}}</div><p class="metric-summary">Review whether each table needs a stable row identifier.</p></article>
      <article class="metric"><span class="metric-name">Foreign keys without index</span><div class="metric-value">{{.IndexSummary.ForeignKeysNoIndex}}</div><p class="metric-summary">No valid index found with the FK columns as its leading keys.</p></article>
      <article class="metric"><span class="metric-name">Unused index candidates</span><div class="metric-value">{{.IndexSummary.UnusedIndexes}}</div><p class="metric-summary">At least 1 MiB and zero recorded scans; verify stats history.</p></article>
      <article class="metric"><span class="metric-name">Duplicate index candidates</span><div class="metric-value">{{.IndexSummary.DuplicateIndexes}}</div><p class="metric-summary">Structurally matching simple indexes; review dependencies first.</p></article>
      <article class="metric"><span class="metric-name">High sequential scan candidates</span><div class="metric-value">{{.IndexSummary.SeqScanReviewTables}}</div><p class="metric-summary">Large tables with repeated sequential scans; inspect query plans.</p></article>
    </div>
    <p class="stats-context">Database statistics reset: {{if .IndexSummary.StatisticsResetAt}}{{.IndexSummary.StatisticsResetAt.Format "2006-01-02 15:04:05 MST"}}{{else}}time unavailable{{end}}. Individual table counters may have been reset separately.</p>
    {{if .IndexNote}}<div class="empty-state" role="status">{{.IndexNote}}</div>{{else if .IndexFindings}}
      <article class="panel" style="margin-top:12px"><div class="panel-head"><div><h2>Review candidates</h2><p class="panel-note">Showing up to 500 candidates. The reset time is context only because table counters can be reset independently. Verify with representative query plans before changing schema.</p></div></div>
        <div class="finding-controls" aria-label="Filter index review candidates">
          <label class="finding-field" for="finding-search">Search schema or table<input id="finding-search" type="search" placeholder="e.g. public or charging_sessions" autocomplete="off"></label>
          <label class="finding-field" for="finding-category">Category<select id="finding-category"><option value="">All categories</option><option value="TABLE_WITHOUT_PRIMARY_KEY">No primary key</option><option value="FOREIGN_KEY_WITHOUT_INDEX">Foreign key index</option><option value="UNUSED_INDEX">Unused index</option><option value="DUPLICATE_INDEX">Duplicate index</option><option value="HIGH_SEQ_SCAN_REVIEW">Sequential scans</option></select></label>
          <p class="finding-count" id="finding-count" role="status" aria-live="polite"></p>
        </div>
        <div class="table-wrap"><table class="index-table"><thead><tr><th>Check</th><th>Object</th><th>Evidence</th><th>Why review it</th><th>Safe next step</th></tr></thead><tbody id="finding-rows">{{range .IndexFindings}}<tr data-kind="{{.Kind}}" data-location="{{.Schema}} {{.Table}} {{.Object}}"><td>{{if eq .Kind "TABLE_WITHOUT_PRIMARY_KEY"}}No primary key{{else if eq .Kind "FOREIGN_KEY_WITHOUT_INDEX"}}Foreign key index{{else if eq .Kind "UNUSED_INDEX"}}Unused index{{else if eq .Kind "DUPLICATE_INDEX"}}Duplicate index{{else if eq .Kind "HIGH_SEQ_SCAN_REVIEW"}}Sequential scans{{else}}{{.Kind}}{{end}}</td><td><span class="fingerprint">{{.Schema}}.{{.Table}}{{if .Object}} · {{.Object}}{{end}}</span></td><td>{{.Detail}}</td><td>{{.Impact}}</td><td>{{.NextStep}}</td></tr>{{end}}</tbody></table></div>
        <div class="empty-state" id="finding-empty" hidden>No candidates match these filters.</div>
      </article>
    {{else}}<div class="empty-state">No index or key review candidates were found for this snapshot.</div>{{end}}
  </section>
  <section class="section" id="locks">
    <div class="section-heading"><div><span class="eyebrow">04 / Contention</span><h2>Lock waits</h2></div><p class="section-caption">Point-in-time blocker relationships</p></div>
    <article class="panel"><div class="panel-head"><div><h2>Blocked sessions and blockers</h2><p class="panel-note">SQL text and account names are omitted; PIDs identify server processes.</p></div></div>
      {{if .LockWaits}}<div class="table-wrap"><table class="lock-table"><thead><tr><th>Blocked PID</th><th>Blocker PID</th><th>Blocker type</th><th>Lock</th><th>Mode</th><th>Wait</th></tr></thead><tbody>{{range .LockWaits}}<tr><td>{{.BlockedPID}}</td><td>{{.BlockerPID}}</td><td>{{.BlockerType}}</td><td>{{.LockType}}</td><td>{{.LockMode}}</td><td>{{.WaitDisplay}}</td></tr>{{end}}</tbody></table></div>{{else}}<div class="empty-state">No visible lock waits at this snapshot, or lock mapping is unavailable. See Checks below.</div>{{end}}
    </article>
  </section>
  <section class="section" id="query-workload">
    <div class="section-heading"><div><span class="eyebrow">05 / Workload</span><h2>Query workload</h2></div><p class="section-caption">Top statements by cumulative execution time</p></div>
    <article class="panel"><div class="panel-head"><div><h2>Aggregated statement statistics</h2><p class="panel-note">Current database and DBVitals database account. Statistics are cumulative since the last reset; query text and parameter values are not collected. Fingerprints may change across PostgreSQL major versions.</p></div></div>
      {{if .QueryStats}}<div class="table-wrap"><table class="query-table"><thead><tr><th>Fingerprint</th><th>Calls</th><th>Total ms</th><th>Mean ms</th><th>Max ms</th><th>Rows</th><th>Shared hits</th><th>Shared reads</th><th>Temp reads</th><th>Temp writes</th></tr></thead><tbody>{{range .QueryStats}}<tr><td class="fingerprint">{{.Fingerprint}}</td><td>{{.Calls}}</td><td>{{printf "%.2f" .TotalExecTimeMS}}</td><td>{{printf "%.2f" .MeanExecTimeMS}}</td><td>{{printf "%.2f" .MaxExecTimeMS}}</td><td>{{.Rows}}</td><td>{{.SharedBlocksHit}}</td><td>{{.SharedBlocksRead}}</td><td>{{.TempBlocksRead}}</td><td>{{.TempBlocksWritten}}</td></tr>{{end}}</tbody></table></div>{{else}}<div class="empty-state">No query workload rows are available in this snapshot. Check the informational note above.</div>{{end}}
    </article>
  </section>
  <section class="section" id="checks">
    <div class="section-heading"><div><span class="eyebrow">06 / Results</span><h2>Diagnostic checks</h2></div></div>
    <div class="checks">{{range .Checks}}{{if ne .Status "INFO"}}<article class="check"><div class="check-name">{{.Name}}</div><span class="check-status{{if eq .Status "ERROR"}} check-status-error{{else if eq .Status "WARN"}} check-status-warn{{else if eq .Status "OK"}} check-status-ok{{end}}">{{.Status}}</span><p class="check-summary">{{.Summary}}</p>{{if .Detail}}<p class="check-detail">{{.Detail}}</p>{{end}}</article>{{end}}{{end}}</div>
  </section>
  <footer class="footer"><span>DBVitals · Read-only PostgreSQL diagnostics</span><span>Database size is allocated database storage, not free filesystem space.</span></footer>
</main>
<script>
(() => {
  const search = document.getElementById("finding-search");
  const category = document.getElementById("finding-category");
  const count = document.getElementById("finding-count");
  const empty = document.getElementById("finding-empty");
  const rows = Array.from(document.querySelectorAll("#finding-rows tr"));
  if (!search || !category || !count || !empty || rows.length === 0) return;
  const update = () => {
    const query = search.value.trim().toLocaleLowerCase();
    const kind = category.value;
    let visible = 0;
    for (const row of rows) {
      const matches = (!kind || row.dataset.kind === kind) && (!query || row.dataset.location.toLocaleLowerCase().includes(query));
      row.hidden = !matches;
      if (matches) visible++;
    }
    count.textContent = "Showing " + visible + " of " + rows.length + " candidates";
    empty.hidden = visible !== 0;
  };
  search.addEventListener("input", update);
  category.addEventListener("change", update);
  update();
})();
</script>
</body></html>`))
