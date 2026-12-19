# Production debugging exercise: missing connection lifetime

## Incident brief

Database proxies, firewalls, and managed services can close connections after a maximum age or idle period. If a client pool keeps connections longer than that limit, a later request can encounter a terminated socket. A bounded pool connection lifetime rotates old connections proactively; it should be shorter than the infrastructure's known maximum connection age, with enough margin for jitter and reconnect time.

The API uses pgx and defaults `DB_POOL_MAX_CONN_LIFETIME` to `1h`. Set this value to change the pool's maximum connection age. This exercise uses the existing `/api/v1/simulate/stale-connection` route and manually terminates old local API sessions to model an infrastructure age limit.

## Start the lab with a lifetime longer than the simulated limit

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml down
DB_POOL_MAX_CONN_LIFETIME=24h \
  docker compose -f practice/db/docker-compose.yml up --build
```

Create API connections and inspect their ages:

```bash
curl -sS http://localhost:8080/api/v1/simulate/stale-connection
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, state, backend_start, now() - backend_start AS connection_age
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
    ORDER BY backend_start;"
```

Assume the infrastructure closes sessions after 30 seconds. Wait at least 30 seconds, then simulate that limit by terminating only API sessions older than 30 seconds:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, pg_terminate_backend(pid) AS terminated
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
      AND backend_start < now() - interval '30 seconds';"
```

This command intentionally interrupts local API connections; do not run it against a shared or production database. Call the route again and observe whether the request reports an error before the pool replaces the broken connection:

```bash
curl -i http://localhost:8080/api/v1/simulate/stale-connection
```

## Rotate connections before the simulated limit

Stop the stack, then configure a maximum lifetime shorter than the 30-second cutoff:

```bash
docker compose -f practice/db/docker-compose.yml down
DB_POOL_MAX_CONN_LIFETIME=20s \
  docker compose -f practice/db/docker-compose.yml up --build
```

Generate modest periodic use for longer than the configured lifetime:

```bash
for i in $(seq 1 10); do
  curl -sS http://localhost:8080/api/v1/simulate/stale-connection
  sleep 5
done
```

Compare API `backend_start` values before and after the requests. Connections should be retired and replaced as they exceed the configured lifetime. Check pool behavior in Prometheus:

```promql
db_pool_total_connections
db_pool_idle_connections
db_pool_acquired_connections
```

The local termination command is an approximation of an intermediary's age cutoff, not a literal proxy. PostgreSQL's `backend_start` shows when a server session began; it does not reveal the configured pool lifetime. In production, confirm the relevant limit from the proxy, firewall, or database service and set the pool lifetime below that limit. Keep `MaxConnIdleTime` distinct: it controls how long an unused pooled connection can remain idle, not its total age.

## Investigate and report

Record:

- The infrastructure limit and the safety margin used for the pool lifetime.
- Connection ages and pool total/idle counts before and after rotation.
- Any errors on first use of a terminated connection and how quickly the pool recovered.
- Whether a bounded reconnect rate and backoff prevent a connection storm.
- The production evidence needed to validate the lifetime against the actual infrastructure.
