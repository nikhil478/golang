# Production debugging exercise: slow queries

## Incident brief

Requests to one API operation are taking longer than expected under concurrent traffic. The API is running as two instances behind Nginx and both instances share one PostgreSQL database. Your job is to establish where the time is being spent and what evidence best explains the latency. Do not change the query, schema, indexes, pool settings, or deployment while gathering the baseline.

The lab endpoint `GET /api/v1/simulate/slow-query` runs a bounded, repeatable database workload so the issue can be reproduced without loading a large dataset. It is for local use only.

## Start the lab

From the repository root:

```bash
docker-compose -f practice/db/docker-compose.yml up --build
```

If the PostgreSQL volume already existed when `pg_stat_statements` was added, its init scripts are skipped. The Compose configuration preloads the library, but you must create the extension in the existing database. First ensure PostgreSQL is running with the updated configuration:

```bash
docker-compose -f practice/db/docker-compose.yml up -d --force-recreate postgres
```

Then connect and create the extension without deleting the database volume:

```bash
docker-compose -f practice/db/docker-compose.yml exec postgres psql -U app -d tasks
```

In `psql`:

```sql
SHOW shared_preload_libraries;
CREATE EXTENSION IF NOT EXISTS pg_stat_statements;
```

Confirm `shared_preload_libraries` lists `pg_stat_statements` before creating the extension. The init SQL handles this automatically for a new volume.

Check the API through Nginx at `http://localhost:8080`, Prometheus at `http://localhost:9090`, and Grafana at `http://localhost:3000` (local default login: `admin` / `admin`). Prometheus scrapes each API instance separately and PostgreSQL through postgres_exporter.

## Reproduce the symptom

First send a single request and note its latency:

```bash
curl -w '\nrequest_seconds=%{time_total}\n' -o /dev/null \
  http://localhost:8080/api/v1/simulate/slow-query
```

Then apply a short, controlled load with [hey](https://github.com/rakyll/hey):

```bash
hey -z 2m -c 20 http://localhost:8080/api/v1/simulate/slow-query
```

Alternatively, with autocannon:

```bash
npx autocannon -d 120 -c 20 http://localhost:8080/api/v1/simulate/slow-query
```

Start with modest concurrency and stop the generator if the machine becomes unresponsive. Capture the tool's latency distribution and request rate, not only its average.

## Investigation: gather facts before forming a cause

1. **Confirm scope and timing.** Use the request summary and `http_requests_total` to establish when the latency changed, the affected route, request rate, and whether 5xx responses or timeouts rose too. Compare this route with a lightweight route such as `/health`.
2. **Look at tail latency.** Compare p50, p95 and p99 rather than relying on a mean. Check whether latency rises as concurrency increases, and whether it returns to baseline after the load stops.
3. **Compare API instances.** Check each `instance` target in Prometheus. Determine whether both instances receive traffic and whether latency or error rates differ between them.
4. **Separate application time from database time.** Compare `http_request_duration_seconds` for the slow route with `db_query_duration_seconds{operation="slow_query_simulation"}`. A large gap is evidence to investigate outside the measured query; similar durations point toward time spent in the database call. Treat these as clues, not a diagnosis.
5. **Check pool pressure.** Compare `db_pool_acquired_connections` with `db_pool_max_connections` for each API instance. Look for whether acquired connections stay near the limit while latency grows. Remember that these metrics are per process; reason about the combined connection demand on PostgreSQL.
6. **Check PostgreSQL while the workload is active.** Review `pg_stat_activity` for active statements, elapsed query time and wait events. Use `pg_stat_statements` to compare call counts, total execution time, mean execution time and rows for normalized statements. Note that `pg_stat_statements` values are cumulative since its last reset or server start; compare deltas over a known interval.
7. **Correlate with database resources.** Observe PostgreSQL container CPU and memory with `docker stats`. Check exporter scrape health and PostgreSQL connection/transaction metrics in Prometheus. Record whether CPU, active sessions, waits, or errors change with the latency.
8. **Build a timeline.** Record the load start/stop times, offered concurrency, requests per second, latency percentiles, per-instance pool state, top query statistics and database resource observations. Then state which observations support or weaken each hypothesis.

Useful PromQL:

```promql
# Request rate by API instance and route
sum by (instance, route) (rate(http_requests_total[1m]))

# p95 request latency by instance and route
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket[5m])
  )
)

# p95 database-call time for the simulated operation, by API instance
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{operation="slow_query_simulation"}[5m])
  )
)

# Acquired connections as a fraction of each instance's pool maximum
db_pool_acquired_connections / db_pool_max_connections

# Failed API responses per second
sum by (instance, route) (
  rate(http_requests_total{status=~"5.."}[1m])
)
```

For PostgreSQL query statistics, connect to the local database and inspect the snapshots directly:

```bash
docker-compose -f practice/db/docker-compose.yml exec postgres psql -U app -d tasks
```

In `psql`, inspect `pg_stat_activity` during load and `pg_stat_statements` after requests complete. Compare deltas over the same interval as your Prometheus observations; avoid treating lifetime totals as a rate.

```sql
-- Active requests, their elapsed time, and whether PostgreSQL reports a wait.
SELECT pid, now() - query_start AS query_age, wait_event_type, wait_event,
       state, left(query, 160) AS query
FROM pg_stat_activity
WHERE datname = current_database()
  AND state <> 'idle'
ORDER BY query_start;

-- Statements ranked by accumulated execution time (milliseconds).
SELECT queryid, calls, round(total_exec_time::numeric, 1) AS total_ms,
       round(mean_exec_time::numeric, 1) AS mean_ms, rows,
       shared_blks_hit, shared_blks_read, left(query, 160) AS query
FROM pg_stat_statements
ORDER BY total_exec_time DESC
LIMIT 10;
```

## Stop and report

Stop the load generator, then write down:

- The exact route and time window affected.
- Offered concurrency, observed request rate and p50/p95/p99 latency.
- Whether both API instances behaved similarly.
- Whether request time was predominantly inside the database call.
- Pool utilization, active query/wait observations and query-stat deltas.
- PostgreSQL resource observations and any errors or timeouts.
- Your leading hypothesis, competing hypotheses, and the next piece of evidence that would distinguish them.

This exercise intentionally stops at diagnosis evidence. Do not apply a fix as part of the exercise; the next database scenarios cover index-specific problems.
