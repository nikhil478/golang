# Production debugging exercise: stale connections

## Incident brief

PostgreSQL closes a client connection during failover, restart, network interruption, or idle-session cleanup, while the application pool still has a reference to that connection. When the application next uses it, the operation may fail; the pool should discard the broken connection and establish a replacement.

The local route `GET /api/v1/simulate/stale-connection` runs a lightweight query through the pgx pool. API sessions use the explicit `application_name=go-observability-api`, allowing the lab to terminate only idle API connections and observe the next use. The route is safe to call repeatedly, but the termination step is only for the local Compose database.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

The Compose database URL labels API connections with `go-observability-api`. For an already-running stack, recreate the API containers so their pools reconnect using the updated connection string:

```bash
docker compose -f practice/db/docker-compose.yml up -d --build --force-recreate api-1 api-2
```

## Capture the baseline sessions

Make a request to ensure the pool has a recently used connection:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/stale-connection
```

Inspect the API's idle and active database sessions:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, state, backend_start, state_change
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
    ORDER BY pid;"
```

## Terminate idle API sessions locally

In the local Compose database only, terminate the currently idle API backends:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, pg_terminate_backend(pid) AS terminated
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
      AND state = 'idle';"
```

This command deliberately disrupts the API pools. Do not run it against a shared or production database.

Immediately call the endpoint again a few times:

```bash
for i in 1 2 3; do
  curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
    http://localhost:8080/api/v1/simulate/stale-connection
done
```

Depending on whether the pool health check or the application query encounters the terminated socket first, a request may fail once while the pool detects and replaces the connection, or the pool may recover before the next request. Watch API logs for the database error and subsequent successful requests. The pool metrics and new `backend_start` timestamps show replacement connections being established.

## Observe recovery

Check acquired/idle pool connections per API instance:

```promql
db_pool_acquired_connections
db_pool_idle_connections
db_pool_total_connections
```

Check the stale-connection operation's database-call latency:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="stale_connection_simulation"
    }[5m])
  )
)
```

Inspect sessions again and compare `backend_start` values. A stale connection should not remain permanently acquired; after it is detected, the pool should restore usable connections. The first request can still see an error, so read operations should only be retried under a bounded, idempotent retry policy.

## Production investigation

1. Correlate connection failures with database restarts/failovers, NAT or firewall idle timeouts, and network interruptions.
2. Compare application errors with PostgreSQL logs and pool connection/idle metrics.
3. Check `MaxConnLifetime`, `MaxConnIdleTime`, keepalive, and infrastructure connection limits; align lifetimes where a proxy or firewall closes sessions earlier.
4. Ensure the application uses request contexts, surfaces query errors, and retries only safe operations with backoff.
5. Test recovery during controlled failover and verify that stale pool connections are discarded without creating a reconnect storm.

## Stop and report

Record:

- The API sessions terminated and the reason for termination in this local exercise.
- Any request errors, retries, or latency changes on first reuse.
- Pool size and backend start times before and after recovery.
- Whether broken connections were discarded and replacement connections became usable.
- The production component most likely to terminate connections and how retry/backoff behavior will be validated.
