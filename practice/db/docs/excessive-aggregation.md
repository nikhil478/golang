# Production debugging exercise: excessive aggregation

## Incident brief

A reporting endpoint groups a large event table by account, day, and category, computes counts and totals, then returns only the 50 largest groups. The small response hides the fact that PostgreSQL must process all 800,000 input rows and maintain a high-cardinality aggregate before it can determine the top results. Depending on the plan and memory settings, aggregation may use multiple hash batches or spill intermediate data to disk.

The local fixture contains 800,000 events across 50,000 accounts, 30 days, and 16 categories. `GET /api/v1/simulate/excessive-aggregation` runs the full grouping and returns the top 50 groups. The point is to inspect actual CPU, memory, temporary I/O, and cardinality evidence—not to assume every full-table aggregate is a bug.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/013_create_aggregation_lab.sql
```

The migration seeds only the dedicated fixture table if it is empty; it does not alter other database data. Verify the input and group counts:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT count(*) AS event_rows,
           count(DISTINCT (account_id, activity_date, category_id)) AS groups
    FROM aggregation_lab_events;"
```

Expect 800,000 input rows and 150,000 distinct groups, enough high-cardinality output to make aggregation work visible.

## Capture the baseline

Call the endpoint and run a modest load test. Record latency percentiles, request rate, and errors:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/excessive-aggregation
npx autocannon -d 60 -c 5 \
  http://localhost:8080/api/v1/simulate/excessive-aggregation
```

Inspect the same aggregate used by the endpoint:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT account_id, activity_date, category_id,
           COUNT(*) AS event_count,
           SUM(amount_cents) AS total_amount_cents
    FROM aggregation_lab_events
    GROUP BY account_id, activity_date, category_id
    ORDER BY total_amount_cents DESC, account_id, activity_date, category_id
    LIMIT 50;"
```

`EXPLAIN ANALYZE` executes the query, so run it only against this local lab. Record actual versus estimated rows, aggregate strategy, hash batches or sort method, memory and disk usage, temporary blocks, buffers, and execution time. A `LIMIT 50` does not let the database stop early when it must aggregate and rank every group first.

To see how a lower per-operation memory budget affects the plan, run this only in a local `psql` session:

```sql
BEGIN;
SET LOCAL work_mem = '1MB';
EXPLAIN (ANALYZE, BUFFERS)
SELECT account_id, activity_date, category_id,
       COUNT(*) AS event_count,
       SUM(amount_cents) AS total_amount_cents
FROM aggregation_lab_events
GROUP BY account_id, activity_date, category_id
ORDER BY total_amount_cents DESC, account_id, activity_date, category_id
LIMIT 50;
ROLLBACK;
```

Compare hash batches, sort method, and temporary I/O with the default session. `work_mem` applies per operation and concurrent query; do not increase the server-wide value as a first-line fix.

## Observe API latency and database load

In Prometheus at `http://localhost:9090`, inspect database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="excessive_aggregation_simulation"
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
      route="GET /api/v1/simulate/excessive-aggregation"
    }[5m])
  )
)
```

The API log reports query duration and rows returned. Use PostgreSQL's `pg_stat_statements` and host/container CPU and disk metrics to distinguish CPU-heavy grouping from temporary-file I/O and application/network overhead.

## Production investigation and options

1. Verify the report's required dimensions, time range, and freshness. A `LIMIT` on the final result does not reduce work if all groups must be ranked.
2. Compare estimated and actual input/group counts; stale statistics or skew can lead to a poor aggregate strategy.
3. Filter to the smallest correct time range before grouping. Do not remove dimensions or records if that changes the report's meaning.
4. For repeated reports, evaluate incremental summaries, materialized views, or a maintained rollup table, and define acceptable freshness and refresh cost.
5. Consider partitioning for retention and queries that can exclude partitions. An index alone may not eliminate the cost of processing every qualifying row.
6. Treat `work_mem` as a concurrency-sensitive limit: hash and sort operations can each consume memory, and concurrent queries multiply that demand.
7. Re-test using production-like volume, cardinality, skew, concurrency, and cache state before deploying a change.

## Stop and report

Record:

- Input row count and distinct group count.
- Estimated and actual rows, aggregate strategy, hash batches/sort method, memory/disk use, temporary blocks, buffers, and execution time.
- Endpoint/database latency percentiles, request rate, errors, and CPU/disk evidence.
- Whether the entire data range and all group dimensions are required for the result.
- The safest option—query reduction, pre-aggregation, partitioning, memory tuning, or no change—and its freshness/write-cost trade-offs.
