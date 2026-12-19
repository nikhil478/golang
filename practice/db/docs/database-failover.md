# Production debugging exercise: database failover connection issues

## Incident brief

When a database primary fails or changes, existing connections to it are lost. The application must reach the new primary through its configured writer endpoint, discard broken connections, and establish new ones. During recovery, readiness checks and database requests may fail temporarily; retry behavior must be bounded and safe.

The local Compose stack has one PostgreSQL container, not a primary/standby pair. This exercise restarts that container to simulate a database outage and test pool recovery at the same endpoint. It does not perform a real promotion or validate replication, DNS, or managed-service failover.

## Start the lab and confirm baseline

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

In another terminal, confirm the API and database are ready and create a pooled connection:

```bash
curl -i http://localhost:8080/health
curl -i http://localhost:8080/ready
curl -i http://localhost:8080/api/v1/simulate/stale-connection
```

`/health` checks that the HTTP process is running. `/ready` also pings PostgreSQL, so it should return `503` while the database is unavailable.

## Simulate a database outage and recovery

Poll readiness while restarting the local database:

```bash
while true; do
  curl -sS -o /dev/null -w 'status=%{http_code} time=%{time_total}s\n' \
    http://localhost:8080/ready || true
  sleep 1
done
```

In a second terminal, restart PostgreSQL:

```bash
docker compose -f practice/db/docker-compose.yml restart postgres
```

Stop the polling loop with Ctrl-C after readiness returns `200`. The restart interrupts existing database sessions. During the interruption, `/health` can continue returning `200` while `/ready` returns `503`; a request using a broken pooled connection can also fail. Once PostgreSQL is available again, call the query route repeatedly and watch whether the pool establishes usable connections:

```bash
for i in 1 2 3; do
  curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
    http://localhost:8080/api/v1/simulate/stale-connection
done
```

Inspect API sessions after recovery and compare their `backend_start` timestamps:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT pid, state, backend_start, application_name
    FROM pg_stat_activity
    WHERE datname = current_database()
      AND application_name = 'go-observability-api'
    ORDER BY backend_start;"
```

The pool may recover before a query visibly fails, or the first query may return an error while the pool detects a broken connection. Record both outcomes; do not assume recovery means no requests were lost.

## Observe impact

Compare API liveness/readiness and request errors in Prometheus:

```promql
sum by (status) (
  rate(http_requests_total{route="GET /ready"}[1m])
)
```

```promql
sum by (status) (
  rate(http_requests_total{route="GET /api/v1/simulate/stale-connection"}[1m])
)
```

Also check API logs, pool connection counts, and PostgreSQL logs around the restart. Pool reconnection does not by itself retry a failed application request; any retry must be bounded, use backoff, and be restricted to operations safe to repeat.

## Production failover investigation

For a real primary promotion, use an approved HA staging environment or managed database failover procedure. Confirm:

1. `DATABASE_URL` points to a stable writer endpoint that resolves/routes to the new primary, rather than a retired node address.
2. DNS, proxy, TLS, credentials, and network policy allow new connections to the promoted node.
3. Pool connections to the old primary are discarded and the application can open new connections through the writer endpoint.
4. Readiness recovers, transient request errors are measured, and retry budgets do not amplify load during promotion.
5. Writes are retried only when their outcome is known or the operation is idempotent.

The local restart exercise tests the connection-loss and pool-recovery path only; it is not evidence that production promotion, replication, or endpoint routing works.
