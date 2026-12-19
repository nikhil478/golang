package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type API struct {
	db              *pgxpool.Pool
	requests        *prometheus.CounterVec
	duration        *prometheus.HistogramVec
	dbQueryDuration *prometheus.HistogramVec
	dbQueries       *prometheus.CounterVec
	logger          *slog.Logger
}
type Task struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Status      string    `json:"status"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
type taskInput struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Status      string `json:"status"`
}
type incidentEvent struct {
	ID          int64     `json:"id"`
	ServiceName string    `json:"service_name"`
	Severity    string    `json:"severity"`
	Message     string    `json:"message"`
	OccurredAt  time.Time `json:"occurred_at"`
}
type indexLabEvent struct {
	ID        int64     `json:"id"`
	TenantID  int       `json:"tenant_id"`
	Status    string    `json:"status"`
	Details   string    `json:"details"`
	CreatedAt time.Time `json:"created_at"`
}
type nPlusOneAuthor struct {
	ID    int64          `json:"id"`
	Name  string         `json:"name"`
	Books []nPlusOneBook `json:"books"`
}
type nPlusOneBook struct {
	ID          int64     `json:"id"`
	Title       string    `json:"title"`
	PublishedAt time.Time `json:"published_at"`
}
type salesProduct struct {
	ProductID    int64  `json:"product_id"`
	ProductName  string `json:"product_name"`
	RevenueCents int64  `json:"revenue_cents"`
}
type fullScanStatusCount struct {
	Status  string `json:"status"`
	Records int64  `json:"records"`
}
type paginationLabRecord struct {
	ID      int64  `json:"id"`
	Payload string `json:"payload"`
}
type sortLabRecord struct {
	ID      int64  `json:"id"`
	SortKey int64  `json:"sort_key"`
	Payload string `json:"payload"`
}
type wildcardSearchRecord struct {
	ID      int64  `json:"id"`
	Message string `json:"message"`
}
type aggregationLabResult struct {
	AccountID        int       `json:"account_id"`
	ActivityDate     time.Time `json:"activity_date"`
	CategoryID       int       `json:"category_id"`
	EventCount       int64     `json:"event_count"`
	TotalAmountCents int64     `json:"total_amount_cents"`
}
type unboundedQueryRecord struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Details string `json:"details"`
}
type poorQueryPlanSummary struct {
	MatchingRows     int64 `json:"matching_rows"`
	TotalAmountCents int64 `json:"total_amount_cents"`
}
type parameterSensitivePlanResult struct {
	TenantID         int   `json:"tenant_id"`
	MatchingRows     int64 `json:"matching_rows"`
	TotalAmountCents int64 `json:"total_amount_cents"`
}

func New(db *pgxpool.Pool, reg *prometheus.Registry, logger *slog.Logger) http.Handler {
	a := &API{
		db:     db,
		logger: logger,
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests",
		}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request duration in seconds",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		dbQueryDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "db_query_duration_seconds",
			Help:    "Database query duration in seconds",
			Buckets: prometheus.DefBuckets,
		}, []string{"operation"}),
		dbQueries: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "db_queries_total",
			Help: "Total database queries executed by simulated operations",
		}, []string{"operation"}),
	}
	reg.MustRegister(a.requests, a.duration, a.dbQueryDuration, a.dbQueries)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", a.health)
	mux.HandleFunc("GET /ready", a.ready)
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /api/v1/simulate/slow-query", a.simulateSlowQuery)
	mux.HandleFunc("GET /api/v1/simulate/missing-index", a.simulateMissingIndex)
	mux.HandleFunc("GET /api/v1/simulate/incorrect-index", a.simulateIncorrectIndex)
	mux.HandleFunc("GET /api/v1/simulate/index-bloat", a.simulateIndexBloat)
	mux.HandleFunc("GET /api/v1/simulate/n-plus-one", a.simulateNPlusOne)
	mux.HandleFunc("GET /api/v1/simulate/n-plus-one-fixed", a.simulateNPlusOneFixed)
	mux.HandleFunc("GET /api/v1/simulate/expensive-join", a.simulateExpensiveJoin)
	mux.HandleFunc("GET /api/v1/simulate/expensive-join-fixed", a.simulateExpensiveJoinFixed)
	mux.HandleFunc("GET /api/v1/simulate/full-table-scan", a.simulateFullTableScan)
	mux.HandleFunc("GET /api/v1/simulate/inefficient-pagination", a.simulateInefficientPagination)
	mux.HandleFunc("GET /api/v1/simulate/keyset-pagination", a.simulateKeysetPagination)
	mux.HandleFunc("GET /api/v1/simulate/sorting-without-index", a.simulateSortingWithoutIndex)
	mux.HandleFunc("GET /api/v1/simulate/wildcard-search", a.simulateWildcardSearch)
	mux.HandleFunc("GET /api/v1/simulate/excessive-aggregation", a.simulateExcessiveAggregation)
	mux.HandleFunc("GET /api/v1/simulate/unbounded-query", a.simulateUnboundedQuery)
	mux.HandleFunc("GET /api/v1/simulate/bounded-query", a.simulateBoundedQuery)
	mux.HandleFunc("GET /api/v1/simulate/poor-query-plan", a.simulatePoorQueryPlan)
	mux.HandleFunc("GET /api/v1/simulate/parameter-sensitive-plan", a.simulateParameterSensitivePlan)
	mux.HandleFunc("GET /api/v1/simulate/pool-exhaustion", a.simulatePoolExhaustion)
	mux.HandleFunc("GET /api/v1/simulate/connection-leak", a.simulateConnectionLeak)
	mux.HandleFunc("GET /api/v1/simulate/stale-connection", a.simulateStaleConnection)
	mux.HandleFunc("GET /api/v1/simulate/connection-timeout", a.simulateConnectionTimeout)
	mux.HandleFunc("GET /api/v1/simulate/long-transaction", a.simulateLongTransaction)
	mux.HandleFunc("POST /api/v1/tasks", a.createTask)
	mux.HandleFunc("GET /api/v1/tasks", a.listTasks)
	mux.HandleFunc("GET /api/v1/tasks/{id}", a.getTask)
	mux.HandleFunc("PUT /api/v1/tasks/{id}", a.updateTask)
	mux.HandleFunc("DELETE /api/v1/tasks/{id}", a.deleteTask)
	return a.instrument(mux)
}
func (a *API) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(rw, r)
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		}
		a.requests.WithLabelValues(r.Method, route, strconv.Itoa(rw.status)).Inc()
		a.duration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }
func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, 200, map[string]string{"status": "ok"})
}
func (a *API) ready(w http.ResponseWriter, r *http.Request) {
	if err := a.db.Ping(r.Context()); err != nil {
		writeError(w, 503, "database unavailable")
		return
	}
	writeJSON(w, 200, map[string]string{"status": "ready", "database": "ok"})
}
func (a *API) simulateSlowQuery(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	var checksum int64
	err := a.db.QueryRow(r.Context(), `
		SELECT SUM(LENGTH(md5(n::text)))
		FROM generate_series(1, 1000000) AS series(n)
	`).Scan(&checksum)
	a.dbQueryDuration.WithLabelValues("slow_query_simulation").Observe(time.Since(start).Seconds())
	if err != nil {
		a.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}
func (a *API) simulateMissingIndex(w http.ResponseWriter, r *http.Request) {
	const serviceName = "service-7"
	const severity = "critical"
	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT id, service_name, severity, message, occurred_at
		FROM incident_events
		WHERE service_name = $1 AND severity = $2
		ORDER BY occurred_at DESC
		LIMIT 50
	`, serviceName, severity)
	if err != nil {
		a.dbQueryDuration.WithLabelValues("missing_index_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	events := make([]incidentEvent, 0, 50)
	for rows.Next() {
		var event incidentEvent
		if err := rows.Scan(&event.ID, &event.ServiceName, &event.Severity, &event.Message, &event.OccurredAt); err != nil {
			a.dbQueryDuration.WithLabelValues("missing_index_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues("missing_index_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues("missing_index_simulation").Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", "missing_index_simulation",
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(events),
		"service_name", serviceName,
		"severity", severity,
	)
	writeJSON(w, http.StatusOK, events)
}
func (a *API) simulateFullTableScan(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT status, COUNT(*)
		FROM full_scan_lab_records
		GROUP BY status
		ORDER BY status
	`)
	if err != nil {
		a.dbQueryDuration.WithLabelValues("full_table_scan_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	counts := make([]fullScanStatusCount, 0, 4)
	var totalRecords int64
	for rows.Next() {
		var count fullScanStatusCount
		if err := rows.Scan(&count.Status, &count.Records); err != nil {
			a.dbQueryDuration.WithLabelValues("full_table_scan_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		totalRecords += count.Records
		counts = append(counts, count)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues("full_table_scan_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues("full_table_scan_simulation").Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", "full_table_scan_simulation",
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"groups", len(counts),
		"records_aggregated", totalRecords,
	)
	writeJSON(w, http.StatusOK, counts)
}
func (a *API) simulateInefficientPagination(w http.ResponseWriter, r *http.Request) {
	a.simulatePagination(w, r, false)
}
func (a *API) simulateKeysetPagination(w http.ResponseWriter, r *http.Request) {
	a.simulatePagination(w, r, true)
}
func (a *API) simulatePagination(w http.ResponseWriter, r *http.Request, useKeyset bool) {
	const defaultPosition = 250000
	const pageSize = 50

	operation := "inefficient_pagination_simulation"
	positionParam := "offset"
	query := `
		SELECT id, payload
		FROM pagination_lab_records
		ORDER BY id
		LIMIT $2 OFFSET $1
	`
	position := int64(defaultPosition)
	if useKeyset {
		operation = "keyset_pagination_simulation"
		positionParam = "after_id"
		query = `
			SELECT id, payload
			FROM pagination_lab_records
			WHERE id > $1
			ORDER BY id
			LIMIT $2
		`
	}
	if _, provided := r.URL.Query()[positionParam]; provided {
		value := r.URL.Query().Get(positionParam)
		parsed, err := strconv.ParseInt(value, 10, 64)
		if err != nil || parsed < 0 {
			writeError(w, http.StatusBadRequest, positionParam+" must be a non-negative integer")
			return
		}
		position = parsed
	}

	start := time.Now()
	rows, err := a.db.Query(r.Context(), query, position, pageSize)
	a.dbQueries.WithLabelValues(operation).Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	records := make([]paginationLabRecord, 0, pageSize)
	for rows.Next() {
		var record paginationLabRecord
		if err := rows.Scan(&record.ID, &record.Payload); err != nil {
			a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(records),
		positionParam, position,
	)
	writeJSON(w, http.StatusOK, records)
}
func (a *API) simulateSortingWithoutIndex(w http.ResponseWriter, r *http.Request) {
	const sortGroup = 3
	const pageSize = 50
	const operation = "sorting_without_index_simulation"

	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT id, sort_key, payload
		FROM sorting_lab_records
		WHERE sort_group = $1
		ORDER BY sort_key DESC, id DESC
		LIMIT $2
	`, sortGroup, pageSize)
	a.dbQueries.WithLabelValues(operation).Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	records := make([]sortLabRecord, 0, pageSize)
	for rows.Next() {
		var record sortLabRecord
		if err := rows.Scan(&record.ID, &record.SortKey, &record.Payload); err != nil {
			a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(records),
		"sort_group", sortGroup,
	)
	writeJSON(w, http.StatusOK, records)
}
func (a *API) simulateWildcardSearch(w http.ResponseWriter, r *http.Request) {
	const searchPattern = "%timeout%"
	const pageSize = 50
	const operation = "wildcard_search_simulation"

	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT id, message
		FROM wildcard_search_lab_records
		WHERE message ILIKE $1
		ORDER BY id
		LIMIT $2
	`, searchPattern, pageSize)
	a.dbQueries.WithLabelValues(operation).Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	records := make([]wildcardSearchRecord, 0, pageSize)
	for rows.Next() {
		var record wildcardSearchRecord
		if err := rows.Scan(&record.ID, &record.Message); err != nil {
			a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(records),
		"search_pattern", searchPattern,
	)
	writeJSON(w, http.StatusOK, records)
}
func (a *API) simulateExcessiveAggregation(w http.ResponseWriter, r *http.Request) {
	const pageSize = 50
	const operation = "excessive_aggregation_simulation"

	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT account_id, activity_date, category_id,
		       COUNT(*) AS event_count,
		       SUM(amount_cents) AS total_amount_cents
		FROM aggregation_lab_events
		GROUP BY account_id, activity_date, category_id
		ORDER BY total_amount_cents DESC, account_id, activity_date, category_id
		LIMIT $1
	`, pageSize)
	a.dbQueries.WithLabelValues(operation).Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	results := make([]aggregationLabResult, 0, pageSize)
	for rows.Next() {
		var result aggregationLabResult
		if err := rows.Scan(
			&result.AccountID,
			&result.ActivityDate,
			&result.CategoryID,
			&result.EventCount,
			&result.TotalAmountCents,
		); err != nil {
			a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(results),
		"page_size", pageSize,
	)
	writeJSON(w, http.StatusOK, results)
}
func (a *API) simulateUnboundedQuery(w http.ResponseWriter, r *http.Request) {
	a.simulateRecordQuery(w, r, false)
}
func (a *API) simulateBoundedQuery(w http.ResponseWriter, r *http.Request) {
	a.simulateRecordQuery(w, r, true)
}
func (a *API) simulateRecordQuery(w http.ResponseWriter, r *http.Request, bounded bool) {
	const pageSize = 100

	operation := "unbounded_query_simulation"
	query := `
		SELECT id, title, details
		FROM unbounded_query_lab_records
		ORDER BY id
	`
	if bounded {
		operation = "bounded_query_simulation"
		query += " LIMIT $1"
	}

	start := time.Now()
	var rows pgx.Rows
	var err error
	if bounded {
		rows, err = a.db.Query(r.Context(), query, pageSize)
	} else {
		rows, err = a.db.Query(r.Context(), query)
	}
	a.dbQueries.WithLabelValues(operation).Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	records := make([]unboundedQueryRecord, 0, pageSize)
	for rows.Next() {
		var record unboundedQueryRecord
		if err := rows.Scan(&record.ID, &record.Title, &record.Details); err != nil {
			a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(records),
		"bounded", bounded,
	)
	writeJSON(w, http.StatusOK, records)
}
func (a *API) simulatePoorQueryPlan(w http.ResponseWriter, r *http.Request) {
	const operation = "poor_query_plan_simulation"
	start := time.Now()
	var summary poorQueryPlanSummary
	err := a.db.QueryRow(r.Context(), `
		SELECT COUNT(*), SUM(amount_cents)
		FROM poor_query_plan_lab_events
		WHERE cohort = 'common'
	`).Scan(&summary.MatchingRows, &summary.TotalAmountCents)
	a.dbQueries.WithLabelValues(operation).Inc()
	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if err != nil {
		a.internalError(w, err)
		return
	}

	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"matching_rows", summary.MatchingRows,
	)
	writeJSON(w, http.StatusOK, summary)
}
func (a *API) simulateParameterSensitivePlan(w http.ResponseWriter, r *http.Request) {
	const operation = "parameter_sensitive_plan_simulation"
	const maxTenantID = 60001

	tenantID, err := strconv.Atoi(r.URL.Query().Get("tenant_id"))
	if err != nil || tenantID < 1 || tenantID > maxTenantID {
		writeError(w, http.StatusBadRequest, "tenant_id must be an integer between 1 and 60001")
		return
	}

	start := time.Now()
	var result parameterSensitivePlanResult
	result.TenantID = tenantID
	err = a.db.QueryRow(r.Context(), `
		SELECT COUNT(*), SUM(amount_cents)
		FROM parameter_sensitive_lab_events
		WHERE tenant_id = $1
	`, tenantID).Scan(&result.MatchingRows, &result.TotalAmountCents)
	a.dbQueries.WithLabelValues(operation).Inc()
	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if err != nil {
		a.internalError(w, err)
		return
	}

	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"tenant_id", tenantID,
		"matching_rows", result.MatchingRows,
	)
	writeJSON(w, http.StatusOK, result)
}
func (a *API) simulatePoolExhaustion(w http.ResponseWriter, r *http.Request) {
	const operation = "pool_exhaustion_simulation"
	const holdSeconds = 5.0

	start := time.Now()
	a.dbQueries.WithLabelValues(operation).Inc()
	var result int
	err := a.db.QueryRow(r.Context(), `SELECT 1 FROM pg_sleep($1)`, holdSeconds).Scan(&result)
	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if err != nil {
		a.internalError(w, err)
		return
	}

	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
	)
	writeJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}
func (a *API) simulateConnectionLeak(w http.ResponseWriter, r *http.Request) {
	const operation = "connection_leak_simulation"
	start := time.Now()
	a.dbQueries.WithLabelValues(operation).Inc()

	conn, err := a.db.Acquire(r.Context())
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	var result int
	err = conn.QueryRow(r.Context(), `SELECT 1`).Scan(&result)
	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if err != nil {
		conn.Release()
		a.internalError(w, err)
		return
	}

	stats := a.db.Stat()
	a.logger.Info("database connection acquired for leak simulation",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"acquired_connections", stats.AcquiredConns(),
		"max_connections", stats.MaxConns(),
	)
	// Deliberately omit conn.Release() to demonstrate a connection leak.
	writeJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}
func (a *API) simulateStaleConnection(w http.ResponseWriter, r *http.Request) {
	const operation = "stale_connection_simulation"
	start := time.Now()
	a.dbQueries.WithLabelValues(operation).Inc()

	var result int
	err := a.db.QueryRow(r.Context(), `SELECT 1`).Scan(&result)
	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if err != nil {
		a.internalError(w, err)
		return
	}

	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
	)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
func (a *API) simulateConnectionTimeout(w http.ResponseWriter, r *http.Request) {
	const operation = "connection_timeout_simulation"
	const acquireTimeout = time.Second

	start := time.Now()
	acquireCtx, cancel := context.WithTimeout(r.Context(), acquireTimeout)
	defer cancel()

	conn, err := a.db.Acquire(acquireCtx)
	if err != nil {
		duration := time.Since(start)
		a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
		if errors.Is(err, context.DeadlineExceeded) {
			a.logger.Warn("database connection acquisition timed out",
				"operation", operation,
				"duration_ms", float64(duration)/float64(time.Millisecond),
				"timeout_ms", acquireTimeout.Milliseconds(),
			)
			writeError(w, http.StatusServiceUnavailable, "database connection acquisition timed out")
			return
		}
		a.internalError(w, err)
		return
	}
	defer conn.Release()

	a.dbQueries.WithLabelValues(operation).Inc()
	var result int
	err = conn.QueryRow(r.Context(), `SELECT 1`).Scan(&result)
	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	if err != nil {
		a.internalError(w, err)
		return
	}

	a.logger.Info("database connection acquired",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
	)
	writeJSON(w, http.StatusOK, map[string]string{"status": "completed"})
}
func (a *API) simulateLongTransaction(w http.ResponseWriter, r *http.Request) {
	const operation = "long_transaction_simulation"
	const holdDuration = 10 * time.Second

	start := time.Now()
	tx, err := a.db.Begin(r.Context())
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer func() {
		rollbackCtx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := tx.Rollback(rollbackCtx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			a.logger.Error("transaction rollback failed", "operation", operation, "error", err)
		}
	}()

	var guardID int
	if err := tx.QueryRow(r.Context(), `
		SELECT id
		FROM long_transaction_lab_guard
		WHERE id = 1
		FOR UPDATE
	`).Scan(&guardID); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	a.dbQueries.WithLabelValues(operation).Inc()

	timer := time.NewTimer(holdDuration)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-r.Context().Done():
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		writeError(w, http.StatusRequestTimeout, "long transaction canceled")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("long transaction completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"guard_id", guardID,
	)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":           "completed",
		"held_for_seconds": holdDuration.Seconds(),
	})
}
func (a *API) simulateIncorrectIndex(w http.ResponseWriter, r *http.Request) {
	const tenantID = 7
	const status = "open"
	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT id, tenant_id, status, details, created_at
		FROM index_lab_events
		WHERE status = $1 AND tenant_id = $2
		ORDER BY created_at DESC
		LIMIT 50
	`, status, tenantID)
	if err != nil {
		a.dbQueryDuration.WithLabelValues("incorrect_index_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	events := make([]indexLabEvent, 0, 50)
	for rows.Next() {
		var event indexLabEvent
		if err := rows.Scan(&event.ID, &event.TenantID, &event.Status, &event.Details, &event.CreatedAt); err != nil {
			a.dbQueryDuration.WithLabelValues("incorrect_index_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues("incorrect_index_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues("incorrect_index_simulation").Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", "incorrect_index_simulation",
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(events),
		"tenant_id", tenantID,
		"status", status,
	)
	writeJSON(w, http.StatusOK, events)
}
func (a *API) simulateNPlusOne(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	queryCount := 0

	rows, err := a.db.Query(r.Context(), `
		SELECT id, name
		FROM n_plus_one_authors
		ORDER BY id
		LIMIT 50
	`)
	queryCount++
	a.dbQueries.WithLabelValues("n_plus_one_simulation").Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	authors := make([]nPlusOneAuthor, 0, 50)
	for rows.Next() {
		var author nPlusOneAuthor
		if err := rows.Scan(&author.ID, &author.Name); err != nil {
			rows.Close()
			a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		authors = append(authors, author)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	rows.Close()

	for i := range authors {
		bookRows, err := a.db.Query(r.Context(), `
			SELECT id, title, published_at
			FROM n_plus_one_books
			WHERE author_id = $1
			ORDER BY id
		`, authors[i].ID)
		queryCount++
		a.dbQueries.WithLabelValues("n_plus_one_simulation").Inc()
		if err != nil {
			a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}

		for bookRows.Next() {
			var book nPlusOneBook
			if err := bookRows.Scan(&book.ID, &book.Title, &book.PublishedAt); err != nil {
				bookRows.Close()
				a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(time.Since(start).Seconds())
				a.internalError(w, err)
				return
			}
			authors[i].Books = append(authors[i].Books, book)
		}
		if err := bookRows.Err(); err != nil {
			bookRows.Close()
			a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		bookRows.Close()
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues("n_plus_one_simulation").Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", "n_plus_one_simulation",
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"query_count", queryCount,
		"authors", len(authors),
	)
	writeJSON(w, http.StatusOK, authors)
}
func (a *API) simulateNPlusOneFixed(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT a.id, a.name, b.id, b.title, b.published_at
		FROM n_plus_one_authors AS a
		LEFT JOIN n_plus_one_books AS b ON b.author_id = a.id
		WHERE a.id <= 50
		ORDER BY a.id, b.id
	`)
	a.dbQueries.WithLabelValues("n_plus_one_fixed_simulation").Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues("n_plus_one_fixed_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	authors := make([]nPlusOneAuthor, 0, 50)
	authorIndex := map[int64]int{}
	for rows.Next() {
		var authorID int64
		var authorName string
		var bookID *int64
		var bookTitle *string
		var publishedAt *time.Time
		if err := rows.Scan(&authorID, &authorName, &bookID, &bookTitle, &publishedAt); err != nil {
			a.dbQueryDuration.WithLabelValues("n_plus_one_fixed_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}

		index, exists := authorIndex[authorID]
		if !exists {
			index = len(authors)
			authorIndex[authorID] = index
			authors = append(authors, nPlusOneAuthor{ID: authorID, Name: authorName})
		}
		if bookID != nil && bookTitle != nil && publishedAt != nil {
			authors[index].Books = append(authors[index].Books, nPlusOneBook{
				ID: *bookID, Title: *bookTitle, PublishedAt: *publishedAt,
			})
		}
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues("n_plus_one_fixed_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues("n_plus_one_fixed_simulation").Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", "n_plus_one_fixed_simulation",
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"query_count", 1,
		"authors", len(authors),
	)
	writeJSON(w, http.StatusOK, authors)
}
func (a *API) simulateExpensiveJoin(w http.ResponseWriter, r *http.Request) {
	a.simulateSalesJoin(w, r, true)
}
func (a *API) simulateExpensiveJoinFixed(w http.ResponseWriter, r *http.Request) {
	a.simulateSalesJoin(w, r, false)
}
func (a *API) simulateSalesJoin(w http.ResponseWriter, r *http.Request, materializeAll bool) {
	operation := "expensive_join_fixed_simulation"
	query := `
		SELECT p.id, p.name, SUM(oi.quantity * p.price_cents) AS revenue_cents
		FROM sales_customers AS c
		JOIN sales_orders AS o ON o.customer_id = c.id
		JOIN sales_order_items AS oi ON oi.order_id = o.id
		JOIN sales_products AS p ON p.id = oi.product_id
		WHERE c.region = 'west' AND o.status = 'completed'
		GROUP BY p.id, p.name
		ORDER BY revenue_cents DESC, p.id
		LIMIT 20
	`
	if materializeAll {
		operation = "expensive_join_simulation"
		query = `
			WITH joined_sales AS MATERIALIZED (
				SELECT c.region, o.status, p.id AS product_id, p.name AS product_name,
					oi.quantity * p.price_cents AS line_revenue_cents
				FROM sales_customers AS c
				JOIN sales_orders AS o ON o.customer_id = c.id
				JOIN sales_order_items AS oi ON oi.order_id = o.id
				JOIN sales_products AS p ON p.id = oi.product_id
			)
			SELECT product_id, product_name, SUM(line_revenue_cents) AS revenue_cents
			FROM joined_sales
			WHERE region = 'west' AND status = 'completed'
			GROUP BY product_id, product_name
			ORDER BY revenue_cents DESC, product_id
			LIMIT 20
		`
	}

	start := time.Now()
	rows, err := a.db.Query(r.Context(), query)
	a.dbQueries.WithLabelValues(operation).Inc()
	if err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	results := make([]salesProduct, 0, 20)
	for rows.Next() {
		var result salesProduct
		if err := rows.Scan(&result.ProductID, &result.ProductName, &result.RevenueCents); err != nil {
			a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		results = append(results, result)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues(operation).Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues(operation).Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", operation,
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"query_count", 1,
		"rows", len(results),
	)
	writeJSON(w, http.StatusOK, results)
}
func (a *API) simulateIndexBloat(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rows, err := a.db.Query(r.Context(), `
		SELECT indexed_key
		FROM index_bloat_lab_events
		WHERE indexed_key >= 100000
		ORDER BY indexed_key
		LIMIT 50
	`)
	if err != nil {
		a.dbQueryDuration.WithLabelValues("index_bloat_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}
	defer rows.Close()

	keys := make([]int64, 0, 50)
	for rows.Next() {
		var key int64
		if err := rows.Scan(&key); err != nil {
			a.dbQueryDuration.WithLabelValues("index_bloat_simulation").Observe(time.Since(start).Seconds())
			a.internalError(w, err)
			return
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		a.dbQueryDuration.WithLabelValues("index_bloat_simulation").Observe(time.Since(start).Seconds())
		a.internalError(w, err)
		return
	}

	duration := time.Since(start)
	a.dbQueryDuration.WithLabelValues("index_bloat_simulation").Observe(duration.Seconds())
	a.logger.Info("database query completed",
		"operation", "index_bloat_simulation",
		"duration_ms", float64(duration)/float64(time.Millisecond),
		"rows", len(keys),
	)
	writeJSON(w, http.StatusOK, keys)
}
func (a *API) createTask(w http.ResponseWriter, r *http.Request) {
	var in taskInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, 400, "invalid JSON body")
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		writeError(w, 400, "title is required")
		return
	}
	status := in.Status
	if status == "" {
		status = "pending"
	}
	if !validStatus(status) {
		writeError(w, 400, "status must be pending, in_progress, or done")
		return
	}
	var t Task
	err := a.db.QueryRow(r.Context(), `INSERT INTO tasks(title,description,status) VALUES($1,$2,$3) RETURNING id,title,description,status,created_at,updated_at`, in.Title, in.Description, status).Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.CreatedAt, &t.UpdatedAt)
	if err != nil {
		a.internalError(w, err)
		return
	}
	writeJSON(w, 201, t)
}
func (a *API) listTasks(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db.Query(r.Context(), `SELECT id,title,description,status,created_at,updated_at FROM tasks ORDER BY id DESC LIMIT 200`)
	if err != nil {
		a.internalError(w, err)
		return
	}
	defer rows.Close()
	tasks := make([]Task, 0)
	for rows.Next() {
		var t Task
		if err := rows.Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.CreatedAt, &t.UpdatedAt); err != nil {
			a.internalError(w, err)
			return
		}
		tasks = append(tasks, t)
	}
	if err := rows.Err(); err != nil {
		a.internalError(w, err)
		return
	}
	writeJSON(w, 200, tasks)
}
func (a *API) getTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, 400, "invalid task id")
		return
	}
	var t Task
	err := a.db.QueryRow(r.Context(), `SELECT id,title,description,status,created_at,updated_at FROM tasks WHERE id=$1`, id).Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "task not found")
		return
	}
	if err != nil {
		a.internalError(w, err)
		return
	}
	writeJSON(w, 200, t)
}
func (a *API) updateTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, 400, "invalid task id")
		return
	}
	var in taskInput
	if err := decode(w, r, &in); err != nil {
		writeError(w, 400, "invalid JSON body")
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || !validStatus(in.Status) {
		writeError(w, 400, "title and valid status are required")
		return
	}
	var t Task
	err := a.db.QueryRow(r.Context(), `UPDATE tasks SET title=$1,description=$2,status=$3,updated_at=NOW() WHERE id=$4 RETURNING id,title,description,status,created_at,updated_at`, in.Title, in.Description, in.Status, id).Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, 404, "task not found")
		return
	}
	if err != nil {
		a.internalError(w, err)
		return
	}
	writeJSON(w, 200, t)
}
func (a *API) deleteTask(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(r)
	if !ok {
		writeError(w, 400, "invalid task id")
		return
	}
	tag, err := a.db.Exec(r.Context(), `DELETE FROM tasks WHERE id=$1`, id)
	if err != nil {
		a.internalError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, 404, "task not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
func parseID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}
func validStatus(s string) bool { return s == "pending" || s == "in_progress" || s == "done" }
func decode(w http.ResponseWriter, r *http.Request, v any) error {
	defer r.Body.Close()
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("request body must contain one JSON value")
	}
	return nil
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
func (a *API) internalError(w http.ResponseWriter, err error) {
	a.logger.Error("request failed", "error", err)
	writeError(w, 500, "internal server error")
}
