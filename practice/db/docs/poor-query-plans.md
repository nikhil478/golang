# Production debugging exercise: poor query plans

## Incident brief

A summary query filters a large, skewed table using an indexed column. Most rows match the common value, but PostgreSQL has no column statistics and estimates selectivity using a generic guess. It may choose an index scan that is reasonable for a rare value but inefficient for the common one.

The local fixture contains 500,000 rows: 499,500 in the `common` cohort and 500 in the `rare` cohort. It has a B-tree index on `cohort` but intentionally starts without analyzed statistics. Autovacuum is disabled only on this dedicated lab table so the baseline remains reproducible. `GET /api/v1/simulate/poor-query-plan` runs the common-cohort count and sum before and after `ANALYZE`.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/015_create_poor_query_plan_lab.sql
```

The migration seeds only the dedicated fixture table if it is empty; it does not alter other database data. Its `autovacuum_enabled = false` setting is scoped to this lab table. Do not copy that setting into production.

Check the skew and whether statistics exist:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT cohort, count(*) AS rows
    FROM poor_query_plan_lab_events
    GROUP BY cohort
    ORDER BY cohort;
    SELECT last_analyze, last_autoanalyze
    FROM pg_stat_user_tables
    WHERE relname = 'poor_query_plan_lab_events';
    SELECT most_common_vals, most_common_freqs
    FROM pg_stats
    WHERE tablename = 'poor_query_plan_lab_events'
      AND attname = 'cohort';"
```

Expect 499,500 common rows and 500 rare rows. Before manual analysis, the `pg_stats` query should return no row for `cohort`.

## Capture the baseline plan

Inspect the same query used by the endpoint:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT COUNT(*), SUM(amount_cents)
    FROM poor_query_plan_lab_events
    WHERE cohort = 'common';"
```

`EXPLAIN ANALYZE` executes the query, so run it only against this local lab. Record the estimated versus actual rows, chosen scan type, buffers, and execution time. With missing statistics, PostgreSQL may underestimate the common value and choose an index-based plan; actual choices depend on PostgreSQL version and cost settings, so use the captured plan as evidence rather than assuming a specific node.

Call the endpoint and record its response and latency:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/poor-query-plan
```

## Refresh statistics and compare

Analyze only the lab table, then rerun the same plan and endpoint:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "ANALYZE poor_query_plan_lab_events;"
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT COUNT(*), SUM(amount_cents)
    FROM poor_query_plan_lab_events
    WHERE cohort = 'common';"
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/poor-query-plan
```

The query result must remain identical. Compare row estimates with actual rows, scan strategy, buffers, and execution time. With fresh statistics PostgreSQL can recognize that nearly the entire table matches and may prefer a sequential scan. A sequential scan is not inherently a bad plan; the issue is the mismatch between the chosen plan and actual data distribution.

## Observe API latency

In Prometheus at `http://localhost:9090`, inspect database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="poor_query_plan_simulation"
    }[5m])
  )
)
```

Compare endpoint p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route="GET /api/v1/simulate/poor-query-plan"
    }[5m])
  )
)
```

The API logs include query duration and matching row count. The database query counter is available as `db_queries_total`.

## Production investigation

1. Capture the exact SQL, parameter values, `EXPLAIN (ANALYZE, BUFFERS)` plan, and estimated-versus-actual row counts.
2. Check statistics freshness, table churn, data skew, correlated predicates, and whether the production plan differs for different parameter values.
3. Use targeted `ANALYZE` or adjusted statistics targets when justified; follow normal autovacuum/statistics maintenance rather than disabling it.
4. Verify indexes against representative values. An index that helps a rare value may be slower for a common value.
5. Consider extended statistics for correlated columns and query rewrites only when evidence shows estimates or query shape are the root cause.
6. Compare CPU, buffers, I/O, and latency under representative load. Do not force a plan or add indexes solely because a plan contains a sequential scan.

## Stop and report

Record:

- The row distribution and query result before and after `ANALYZE`.
- Estimated and actual rows, scan plan, buffers, and execution time.
- Endpoint/database latency and the observed metric values.
- Whether missing or stale statistics explain the plan and whether parameter values change the optimal access path.
- The production-safe statistics/index/query action and any rollout risks.
