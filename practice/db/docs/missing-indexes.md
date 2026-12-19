# Production debugging exercise: missing index

## Incident brief

The incident-search endpoint has become slow under concurrent traffic. The API is running as two instances behind Nginx, and both share PostgreSQL. Your task is to use request and database metrics, PostgreSQL query plans and statistics, and application logs to determine whether the query is scanning more rows than necessary.

The local-only route `GET /api/v1/simulate/missing-index` searches a seeded 200,000-row `incident_events` table by service and severity, then returns the newest 50 matching events. The table intentionally has no index for those selective filters and sort order. This exercise looks for a missing access path: the full scan is the symptom, and adding a suitable index is one candidate remedy. Do not add an index or change the query until you have captured the baseline. For a full scan that may be appropriate because the query needs every row, see [full-table-scans.md](./full-table-scans.md).

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

The database init scripts run only when PostgreSQL creates a new data volume. For an existing volume, apply the fixture migration and its seed correction, in order:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/003_create_incident_events.sql
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/004_repair_incident_event_seed.sql
```

The first migration creates and seeds the exercise table only if it is empty. The correction updates only the dedicated simulation fixture rows with IDs 1 through 200,000; it does not delete or reset other database data.

After applying the correction, verify the filter has matches before starting the load test:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT count(*) FROM incident_events WHERE service_name = 'service-7' AND severity = 'critical';"
```

The count should be greater than zero.

Check the API through Nginx at `http://localhost:8080`, Prometheus at `http://localhost:9090`, and Grafana at `http://localhost:3000` (local default login: `admin` / `admin`). Prometheus scrapes each API instance separately and PostgreSQL through postgres_exporter.

## Reproduce the symptom

Send a single request and note its latency and response status:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/missing-index
```

Apply a short, controlled load:

```bash
hey -z 2m -c 10 http://localhost:8080/api/v1/simulate/missing-index
```

Or use autocannon:

```bash
npx autocannon -d 120 -c 10 http://localhost:8080/api/v1/simulate/missing-index
```

Start with modest concurrency and stop the generator if your machine becomes unresponsive. Record percentiles and request rate, not only average latency.

## Investigation: gather evidence before changing the schema

1. **Confirm scope.** Compare request rate, latency and error rate for `/api/v1/simulate/missing-index` against `/health` and the slow-query route. Check whether both API instances are affected.
2. **Compare request time with DB-call time.** Request histograms are labeled by route; `db_query_duration_seconds` is labeled by operation. If DB time tracks total route time, the database call is a strong lead, but not proof that an index is missing.
3. **Inspect logs.** The API emits one structured `database query completed` JSON log per successful simulated query, including the operation, duration, returned row count, service and severity. Correlate timestamps and durations with the load window:

   ```bash
   docker compose -f practice/db/docker-compose.yml logs --since 5m api-1 api-2
   ```

4. **Inspect the plan.** Connect to PostgreSQL and capture the plan for the exact query shape. `EXPLAIN ANALYZE` executes the query, so use it only against this local lab:

   ```bash
   docker compose -f practice/db/docker-compose.yml exec postgres \
     psql -U app -d tasks
   ```

   In `psql`:

   ```sql
   EXPLAIN (ANALYZE, BUFFERS)
   SELECT id, service_name, severity, message, occurred_at
   FROM incident_events
   WHERE service_name = 'service-7' AND severity = 'critical'
   ORDER BY occurred_at DESC
   LIMIT 50;
   ```

   Look for a sequential scan that visits a large fraction of the table, followed by sorting, even though only 50 rows are returned. Compare rows scanned with rows returned and note shared buffer reads/hits and execution time. A sequential scan alone is not always wrong; table size, selectivity and the complete plan matter.
5. **Use statement statistics.** `pg_stat_statements` aggregates normalized SQL. Inspect the matching statement's calls, total/mean execution time, rows and block activity. Values are cumulative since the last reset or server start; compare deltas over a known interval rather than reading lifetime totals as a rate:

   ```sql
   SELECT queryid, calls,
          round(total_exec_time::numeric, 1) AS total_ms,
          round(mean_exec_time::numeric, 1) AS mean_ms,
          rows, shared_blks_hit, shared_blks_read,
          left(query, 200) AS query
   FROM pg_stat_statements
   WHERE query ILIKE '%incident_events%'
   ORDER BY total_exec_time DESC;
   ```

6. **Rule out competing pressure.** Check pool use per API instance and PostgreSQL CPU, active sessions and waits. `docker stats` can show container resource use. If pool connections are saturated or unrelated database work is slow too, the index may not be the only cause.
7. **Build a timeline.** Record load start/stop, concurrency, request rate and percentiles, per-instance metrics, log durations, plan details and statement-stat deltas. State the evidence for and against the missing-index hypothesis.

Useful PromQL:

```promql
# Request rate by instance and route
sum by (instance, route) (rate(http_requests_total[1m]))
```

```promql
# p95 endpoint latency by instance
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route="GET /api/v1/simulate/missing-index"
    }[5m])
  )
)
```

```promql
# p95 time in the simulated database operation
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="missing_index_simulation"
    }[5m])
  )
)
```

```promql
# Pool utilization per API instance
db_pool_acquired_connections / db_pool_max_connections
```

```promql
# Failed responses for the endpoint
sum by (instance) (
  rate(http_requests_total{
    route="GET /api/v1/simulate/missing-index",
    status=~"5.."
  }[1m])
)
```

## Optional remediation comparison

After you have saved the baseline, you can test the likely index in the local lab:

```sql
CREATE INDEX idx_incident_events_service_severity_occurred_at
    ON incident_events (service_name, severity, occurred_at DESC);
```

Repeat the same `EXPLAIN (ANALYZE, BUFFERS)` query and controlled load. Compare the plan, rows/buffers read, execution time, API p95 and DB-call p95. Explain why this column order supports the equality filters and requested ordering. Also note that indexes take storage and add write/maintenance cost; validate the real workload and deployment impact before proposing production DDL.

## Stop and report

Stop the load generator and report:

- The route and time window affected, request rate, concurrency and p50/p95/p99 latency.
- Whether both API instances behaved similarly and whether pool saturation occurred.
- What the request and DB-call metrics showed.
- The log duration pattern and PostgreSQL plan/statement-stat evidence.
- The leading cause, alternative explanations and the next production-safe validation step.
- If you ran the optional comparison, the before/after plan and metric evidence, plus index write/storage trade-offs.

Treat the simulation as diagnostic practice, not proof that every slow production query needs an index. Validate with representative data, query plans and workload measurements before making production changes.
