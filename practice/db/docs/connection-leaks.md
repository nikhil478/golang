# Production debugging exercise: connection leaks

## Incident brief

An API's acquired-connection count rises after requests complete and does not return to its baseline. The application acquired connections but failed to release them, so each request permanently reduces the pool capacity until the process exits.

The local route `GET /api/v1/simulate/connection-leak` intentionally acquires one pgx connection, runs a trivial query, and omits `Release()` on success. Each successful request leaks one connection in whichever API instance Nginx selects. The two API instances each have a maximum pool size of 20.

This simulation is deliberately stateful and can make database-backed routes wait or fail after enough requests. Run it only against the local Compose stack, do not expose it, and do not use a load generator.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

No schema migration is required. Pool metrics are scraped separately for each API instance.

## Capture the baseline

In Prometheus at `http://localhost:9090`, note the acquired and maximum connections for each API instance:

```promql
db_pool_acquired_connections
db_pool_max_connections
```

The pool starts with a small number of idle connections. Check the baseline health and database readiness:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/health
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/ready
```

## Reproduce the leak with a small number of requests

Send six sequential requests—well below the 20-connection maximum per API instance:

```bash
for i in 1 2 3 4 5 6; do
  curl -sS http://localhost:8080/api/v1/simulate/connection-leak
  printf '\n'
done
```

Each successful request returns normally but keeps its acquired connection. Wait for a Prometheus scrape and compare the per-instance `db_pool_acquired_connections` values with the baseline. Since Nginx routes requests between two instances, the connections will be distributed between their pools.

Try `/ready` again and observe that it may still succeed while the leak is small. If the pool becomes fully acquired, later database-backed requests wait for an available connection; `/health` remains independent of PostgreSQL. Avoid continuing until the pools are completely exhausted.

The route increments `db_queries_total{operation="connection_leak_simulation"}` and logs the acquired/max values after each successful acquisition. Database backends may appear idle in `pg_stat_activity`: the leaked connection is no longer executing a query, but the Go pool still considers it acquired.

## Understand and fix the bug

When acquiring a connection directly, always release it, including on error paths. Prefer pool query helpers when a dedicated connection is not required:

```go
conn, err := pool.Acquire(ctx)
if err != nil {
    return err
}
defer conn.Release()

// Use conn for operations that need the same connection.
```

For rows returned by `pool.Query`, close them even when returning early:

```go
rows, err := pool.Query(ctx, query, args...)
if err != nil {
    return err
}
defer rows.Close()
```

Use the repository's normal error handling and check `rows.Err()` after iteration. Context cancellation and timeouts help bound work, but they do not replace releasing acquired connections.

## Recover the local lab

Leaked pool connections belong to the API processes. Restart both API instances to close them and restore their pools:

```bash
docker compose -f practice/db/docker-compose.yml restart api-1 api-2
```

Then confirm `db_pool_acquired_connections` returns to its baseline and `/ready` succeeds. Do not remove the PostgreSQL volume; the exercise has no database fixture.

## Stop and report

Record:

- Acquired/max connections per API instance before and after the six requests.
- Whether acquired connections returned to baseline without restarting the process.
- `/ready` behavior and any database-backed request latency or timeout changes.
- The code path that owns the connection and the required release/rows-close behavior.
- How application shutdown or deployment restart restored capacity.
