# Production debugging exercise: connection pool exhaustion

## Incident brief

API latency rises under concurrent load even though PostgreSQL is not necessarily CPU-bound. Each request holds a database connection while its query runs. When all connections in a process's pool are acquired, later requests wait for a connection; request latency then grows even before PostgreSQL accepts more work.

The local API has two instances, each configured with a maximum of 20 pgx connections. `GET /api/v1/simulate/pool-exhaustion` holds a connection for five seconds using `pg_sleep`. A controlled burst of requests can occupy both pools and make subsequent requests wait. This endpoint is for local diagnosis only; do not expose it or run an uncontrolled load against it.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

No schema migration is required. The pool maximum is configured in [postgres.go](../internal/database/postgres.go); the Compose stack starts two API replicas behind Nginx.

## Capture the baseline

Send one request and observe that it takes about five seconds:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

Compare with a lightweight health request:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/health
```

## Reproduce pool saturation carefully

There are 40 API connections available across the two instances (20 per instance). Use only a short, controlled concurrency slightly above that total:

```bash
npx autocannon -d 30 -c 50 \
  http://localhost:8080/api/v1/simulate/pool-exhaustion
```

The endpoint waits five seconds per request, so up to 40 requests can be executing at once while later requests wait for an available pool connection. Keep the concurrency near 50, monitor local resources, and stop the generator if the machine becomes unresponsive. Avoid running other database load during this test.

While the load is active, inspect the per-instance acquired-connection ratio in Prometheus at `http://localhost:9090`:

```promql
db_pool_acquired_connections / db_pool_max_connections
```

Check request latency for the simulation route:

```promql
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route="GET /api/v1/simulate/pool-exhaustion"
    }[1m])
  )
)
```

And database-call latency:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="pool_exhaustion_simulation"
    }[1m])
  )
)
```

The database-call timer includes waiting to acquire a pool connection as well as the five-second query. Compare these metrics with `/health`, and check each API instance separately; the pool metrics are per process.

PostgreSQL activity can show the connections currently sleeping in the test query:

```sql
SELECT count(*) AS active_pool_exhaustion_queries
FROM pg_stat_activity
WHERE datname = current_database()
  AND state = 'active'
  AND query LIKE '%pg_sleep%';
```

Requests waiting inside the Go pool do not yet have a PostgreSQL backend query, so they will not appear in this count.

## Interpret the results

Record whether acquired connections reached each instance's maximum, whether query/request latency rose, and whether PostgreSQL CPU or active query count also increased. Pool saturation is a symptom, not automatically a reason to raise the pool maximum: extra connections can overload PostgreSQL and make latency worse.

In a real incident, investigate:

1. Connection acquisition wait and pool saturation by process.
2. Long-running queries/transactions and whether every acquired connection is released.
3. Request concurrency, pool maximum per replica, and total connections across all replicas and workers.
4. PostgreSQL capacity, CPU, locks, I/O, and active sessions.
5. Request context propagation, query timeouts, and cancellation behavior.
6. Pool sizing against database capacity; tune only after confirming the workload and connection budget.

## Stop and report

Stop the load generator and record:

- Offered concurrency, request rate, latency percentiles, and errors.
- Acquired/max connections for each API instance.
- Database-call versus total request latency.
- Active PostgreSQL `pg_sleep` queries and database resource observations.
- Whether requests queued for connections, queries themselves slowed, or both.
- The safest remediation hypothesis and the evidence needed to validate it.
