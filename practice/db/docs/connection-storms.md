# Production debugging exercise: connection storms

## Incident brief

Several application instances start or reconnect at nearly the same time. Each process initializes its own database pool and opens its minimum connections, creating a burst of handshakes and authentication work. Even if the steady-state connection count fits within PostgreSQL's limit, a synchronized burst can cause transient connection pressure, retries, or startup delays.

The local API pool maintains a minimum of two connections per process. The default Compose stack has two API instances; this exercise temporarily scales one service to eight replicas and recreates both API services together to observe their connection startup burst.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build -d
```

The API pool's `MinConns`, `MaxConns`, and lifetime settings are in [postgres.go](../internal/database/postgres.go). No schema migration is required.

## Observe PostgreSQL connections

Open a `psql` session in one terminal:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks
```

In `psql`, start a one-second connection-count sample:

```sql
SELECT now(),
       count(*) AS current_connections,
       count(*) FILTER (WHERE state = 'active') AS active_connections,
       count(*) FILTER (WHERE state = 'idle') AS idle_connections,
       current_setting('max_connections') AS max_connections
FROM pg_stat_activity
WHERE datname = current_database();
\watch 1
```

The sampling `psql` session is included in the counts.

## Create a synchronized startup burst

In a second terminal, recreate eight `api-1` replicas and `api-2` together:

```bash
docker compose -f practice/db/docker-compose.yml \
  up -d --force-recreate --scale api-1=8 api-1 api-2
```

Each of the nine API processes has a pool minimum of two, so steady-state pool warm-up can open about 18 API connections, in addition to PostgreSQL exporter and administrative connections. The process restarts cause those connections to be established close together. This small local test demonstrates the shape of the burst; larger fleets or retries can amplify it.

Watch the connection-count samples during startup. Compare startup logs, the time until all APIs are ready, and the connection count after pools settle. If the event is too brief for one-second sampling, repeat the controlled restart and use PostgreSQL connection logs or a shorter sampling interval.

The regular Prometheus scrape configuration targets the two named API services, so it may not expose every temporary replica as a separate target. `pg_stat_activity` is the primary observation for this scaled exercise.

## Restore the normal scale

Exit `psql` with `\q`, then return `api-1` to one replica. This removes the seven extra containers and closes their pool connections without touching database data:

```bash
docker compose -f practice/db/docker-compose.yml \
  up -d --scale api-1=1 api-1 api-2
```

Confirm the database connection count falls back to the normal two-instance baseline.

## Production investigation and mitigations

1. Correlate deployment, restart, failover, or network-recovery events with connection counts, authentication load, and API startup/readiness delays.
2. Count the minimum and maximum pool connections across all replicas, workers, migration jobs, and monitoring clients.
3. Check retry behavior: synchronized retries can turn a short outage into a repeated connection storm.
4. Consider staggered rollout, startup jitter, bounded exponential backoff, and gradual pool warm-up where appropriate.
5. Keep pool sizes within the database-wide connection budget; use a pooler such as PgBouncer when client counts substantially exceed desired PostgreSQL backends.
6. Avoid raising `max_connections` without considering backend memory and query concurrency.

## Stop and report

Record:

- The API replica count and configured minimum pool size.
- Connection count during startup versus after pools settled.
- Startup/readiness delays, retries, and any connection errors.
- Whether the steady-state budget is safe and what event synchronized the connections.
- Which rollout, retry, or pool-warm-up control would reduce the burst without exceeding the database capacity.
