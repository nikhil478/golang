# Go Backend Observability Lab

A small REST API built with Go and PostgreSQL, instrumented with Prometheus and visualized in Grafana. Nginx fronts two API instances. Everything runs with Docker Compose.

## Stack
- Go 1.23, `net/http`, pgx v5
- PostgreSQL 16
- Prometheus 2.55
- Grafana 11.4
- Nginx and postgres_exporter
- Docker Compose

## Run

```bash
docker compose up --build
```

Open:
- API through Nginx: http://localhost:8080
- Prometheus: http://localhost:9090
- Grafana: http://localhost:3000 (admin / admin)

The database schema is initialized on the first PostgreSQL volume creation. If you change the init SQL and want a clean local database, run `docker compose down -v` (this deletes local database data), then start again.

## API examples

```bash
curl -i http://localhost:8080/health
curl -i http://localhost:8080/ready
curl -i http://localhost:8080/api/v1/simulate/slow-query
curl -i http://localhost:8080/api/v1/simulate/missing-index
curl -i http://localhost:8080/api/v1/simulate/incorrect-index
curl -i http://localhost:8080/api/v1/simulate/index-bloat
curl -i http://localhost:8080/api/v1/simulate/n-plus-one
curl -i http://localhost:8080/api/v1/simulate/n-plus-one-fixed
curl -i http://localhost:8080/api/v1/simulate/expensive-join
curl -i http://localhost:8080/api/v1/simulate/expensive-join-fixed
curl -i http://localhost:8080/api/v1/simulate/full-table-scan
curl -i http://localhost:8080/api/v1/simulate/inefficient-pagination
curl -i http://localhost:8080/api/v1/simulate/keyset-pagination
curl -i http://localhost:8080/api/v1/simulate/sorting-without-index
curl -i http://localhost:8080/api/v1/simulate/wildcard-search
curl -i http://localhost:8080/api/v1/simulate/excessive-aggregation
curl -i http://localhost:8080/api/v1/simulate/unbounded-query
curl -i http://localhost:8080/api/v1/simulate/bounded-query
curl -i http://localhost:8080/api/v1/simulate/poor-query-plan
curl -i 'http://localhost:8080/api/v1/simulate/parameter-sensitive-plan?tenant_id=1'
curl -i http://localhost:8080/api/v1/simulate/pool-exhaustion
curl -i http://localhost:8080/api/v1/simulate/connection-leak
curl -i http://localhost:8080/api/v1/simulate/stale-connection
curl -i http://localhost:8080/api/v1/simulate/connection-timeout
curl -i http://localhost:8080/api/v1/simulate/long-transaction

curl -i -X POST http://localhost:8080/api/v1/tasks \
  -H 'Content-Type: application/json' \
  -d '{"title":"Learn Prometheus","description":"Instrument a Go API","status":"pending"}'

curl -s http://localhost:8080/api/v1/tasks
curl -s http://localhost:8080/api/v1/tasks/1
curl -i -X PUT http://localhost:8080/api/v1/tasks/1 \
  -H 'Content-Type: application/json' \
  -d '{"title":"Learn Prometheus deeply","description":"Build dashboards","status":"in_progress"}'
curl -i -X DELETE http://localhost:8080/api/v1/tasks/1
curl -s http://localhost:8080/metrics
```

## Metrics
- `http_requests_total{method,route,status}` — request counter
- `http_request_duration_seconds{method,route}` — request latency histogram
- `db_pool_total_connections`, `db_pool_idle_connections`, `db_pool_acquired_connections`, `db_pool_max_connections` — pgx pool state
- `db_query_duration_seconds{operation}` — database query duration for simulated database operations
- `db_queries_total{operation}` — database query count for simulated database operations
- PostgreSQL server metrics, including `pg_stat_statements`, from postgres_exporter
- Go runtime and process collectors — goroutines, GC, heap, CPU and memory process metrics

## Useful PromQL

```promql
# Request rate
sum(rate(http_requests_total[1m]))

# Error ratio
sum(rate(http_requests_total{status=~"5.."}[5m])) / clamp_min(sum(rate(http_requests_total[5m])), 1)

# p95 latency
histogram_quantile(0.95, sum by (le) (rate(http_request_duration_seconds_bucket[5m])))

# p95 simulated database-call latency by API instance
histogram_quantile(0.95, sum by (instance, operation, le) (rate(db_query_duration_seconds_bucket[5m])))

# PostgreSQL pool saturation
 db_pool_acquired_connections / db_pool_max_connections

# Goroutines
 go_goroutines
```

## Important production notes
This is a learning baseline, not a production deployment template. Before exposing it publicly: move credentials to secrets, change Grafana's default password, add authentication/authorization and TLS, configure backups and migration tooling, define resource limits, add alert rules, and review metric label cardinality. Avoid putting user IDs, task IDs, raw URLs, or other unbounded values in metric labels.

## Suggested failure experiments
1. Stop PostgreSQL and observe `/ready` fail while `/health` stays up.
2. Generate concurrent API traffic and watch request rate and p95 latency.
3. Use the local slow-query exercise to observe API latency, PostgreSQL query statistics and pool pressure. Follow [docs/slow-queries.md](./docs/slow-queries.md) for the investigation.
4. Use the missing-index exercise to investigate a selective query doing a sequential scan. Follow [docs/missing-indexes.md](./docs/missing-indexes.md) for the production-incident simulation.
5. Use the incorrect-index exercise to investigate an available but poorly ordered index. Follow [docs/incorrect-indexes.md](./docs/incorrect-indexes.md) and compare the endpoint and database latency panels in Grafana.
6. Use the index-bloat exercise to create sparse pages in a dedicated B-tree index, compare its size and query buffers, then rebuild it with `REINDEX`. Follow [docs/index-bloat.md](./docs/index-bloat.md).
7. Use the N+1 exercise to compare 51 database round trips with one join query. Follow [docs/n-plus-one.md](./docs/n-plus-one.md).
8. Use the expensive-JOIN exercise to examine broad materialization and filter placement across joined tables. Follow [docs/expensive-joins.md](./docs/expensive-joins.md).
9. Use the full-table-scan exercise to investigate an aggregate that legitimately reads every row, and distinguish it from a selective query missing an index. Follow [docs/full-table-scans.md](./docs/full-table-scans.md).
10. Use the pagination exercise to compare deep `OFFSET` pagination with keyset pagination. Follow [docs/inefficient-pagination.md](./docs/inefficient-pagination.md).
11. Use the sorting exercise to compare a sort without a supporting index against an indexed plan. Follow [docs/sorting-without-index.md](./docs/sorting-without-index.md).
12. Use the wildcard-search exercise to compare an unindexed substring search with a trigram index. Follow [docs/wildcard-searches.md](./docs/wildcard-searches.md).
13. Use the excessive-aggregation exercise to inspect high-cardinality grouping, memory use, and temporary I/O. Follow [docs/excessive-aggregation.md](./docs/excessive-aggregation.md).
14. Use the unbounded-query exercise to compare returning the entire dataset with a bounded page. Follow [docs/unbounded-queries.md](./docs/unbounded-queries.md).
15. Use the poor-query-plan exercise to compare a plan before and after refreshing statistics on skewed data. Follow [docs/poor-query-plans.md](./docs/poor-query-plans.md).
16. Use the parameter-sensitive-plan exercise to compare custom and generic plans for hot and rare parameter values. Follow [docs/parameter-sensitive-plans.md](./docs/parameter-sensitive-plans.md).
17. Use the connection-pool exercise to observe per-instance pool saturation under controlled concurrency. Follow [docs/connection-pool-exhaustion.md](./docs/connection-pool-exhaustion.md).
18. Use the incorrect-pool-sizing exercise to compare pool saturation under a small limit with configured capacity and database connection budgets under a large limit. Follow [docs/incorrect-pool-sizing.md](./docs/incorrect-pool-sizing.md).
19. Use the connection-leak exercise to observe connections that remain acquired after a request completes. Follow [docs/connection-leaks.md](./docs/connection-leaks.md).
20. Use the too-many-connections exercise to compare combined API pool demand with a constrained PostgreSQL connection limit. Follow [docs/too-many-connections.md](./docs/too-many-connections.md).
21. Use the idle-connections exercise to distinguish reusable idle pool connections from leaks and excess capacity. Follow [docs/idle-connections.md](./docs/idle-connections.md).
22. Use the connection-storm exercise to observe connection creation during a synchronized API scale-up/restart. Follow [docs/connection-storms.md](./docs/connection-storms.md).
23. Use the stale-connections exercise to terminate local idle API sessions and observe pool recovery on reuse. Follow [docs/stale-connections.md](./docs/stale-connections.md).
24. Use the missing-connection-lifetime exercise to simulate infrastructure closing aged connections and compare reactive recovery with proactive pool rotation. Follow [docs/missing-connection-lifetime.md](./docs/missing-connection-lifetime.md).
25. Use the connection-timeout exercise to trigger a one-second pool-acquisition timeout under controlled load. Follow [docs/connection-timeouts.md](./docs/connection-timeouts.md).
26. Use the long-running-transaction exercise to observe a held row lock, `idle in transaction`, and occupied pool connections. Follow [docs/long-running-transactions.md](./docs/long-running-transactions.md).
27. Use the database-failover exercise to observe API behavior during database unavailability and pool recovery after the database returns. Follow [docs/database-failover.md](./docs/database-failover.md).
28. Use the pool-starvation exercise to observe a few long transactions delaying short database requests. Follow [docs/pool-starvation.md](./docs/pool-starvation.md).
29. Trigger invalid requests and compare 4xx and 5xx rates.
30. Restart the API and inspect Prometheus scrape health and Grafana gaps.
