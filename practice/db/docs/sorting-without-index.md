# Production debugging exercise: sorting without an index

## Incident brief

A feed endpoint filters records to one group, sorts them by a score and a unique ID, then returns only the first 50. Without an index matching the filter and ordering, PostgreSQL must read matching rows and sort them before it can return the page. Depending on the row count and `work_mem`, that sort may run in memory or spill temporary data to disk.

The local fixture contains 400,000 records across four groups. `GET /api/v1/simulate/sorting-without-index` returns the top 50 records for group 3. The fixture starts without a supporting sort index so you can capture the baseline, add the index, and repeat the same query and endpoint.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/011_create_sort_lab.sql
```

The migration seeds only the dedicated fixture table if it is empty; it does not alter other database data. Confirm the fixture size and distribution:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT count(*) AS total_rows,
           count(*) FILTER (WHERE sort_group = 3) AS rows_in_group
    FROM sorting_lab_records;
    SELECT indexname
    FROM pg_indexes
    WHERE tablename = 'sorting_lab_records';"
```

Expect 400,000 rows, 100,000 in group 3, and only the primary-key index.

## Capture the unindexed baseline

Call the endpoint and run a modest load test. Record latency percentiles, request rate, and errors:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/sorting-without-index
npx autocannon -d 60 -c 5 \
  http://localhost:8080/api/v1/simulate/sorting-without-index
```

Capture the query plan:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT id, sort_key, payload
    FROM sorting_lab_records
    WHERE sort_group = 3
    ORDER BY sort_key DESC, id DESC
    LIMIT 50;"
```

`EXPLAIN ANALYZE` executes the query, so run it only against this local lab. Record the scan type, actual rows, sort method, memory or disk usage, temporary blocks, buffers, and execution time. A sequential scan followed by `Sort` is expected before adding the index. Whether the sort spills depends on PostgreSQL settings and machine resources; report what the plan shows rather than assuming it used disk.

If you want to observe how sort memory affects this query, use a local `psql` session and temporarily lower `work_mem` for that session:

```sql
SET work_mem = '1MB';
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, sort_key, payload
FROM sorting_lab_records
WHERE sort_group = 3
ORDER BY sort_key DESC, id DESC
LIMIT 50;
RESET work_mem;
```

This setting only affects the current database session. Do not change server-wide memory settings for the exercise.

## Add an index that supports the filter and order

Create a composite index whose leading column matches the equality filter, followed by the requested ordering:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    CREATE INDEX idx_sorting_lab_group_order
    ON sorting_lab_records (sort_group, sort_key DESC, id DESC);
    ANALYZE sorting_lab_records;"
```

Repeat the endpoint load test and the `EXPLAIN (ANALYZE, BUFFERS)` query. Compare the plan and measurements with the baseline. The index can provide rows in the required order, allowing PostgreSQL to avoid sorting the full matching set and stop after 50 rows. The planner may still choose another plan based on statistics, cost estimates, cache state, and table size; verify the observed plan.

In Prometheus at `http://localhost:9090`, inspect database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="sorting_without_index_simulation"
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
      route="GET /api/v1/simulate/sorting-without-index"
    }[5m])
  )
)
```

The API log reports the query duration, rows returned, and sort group. The query count is available as `db_queries_total`.

## Production investigation and trade-offs

1. Capture the exact query and representative parameters, then inspect `EXPLAIN (ANALYZE, BUFFERS)` for the sort method, spill, actual rows, and estimates.
2. Match index columns to the query's equality predicates first, followed by its ordering columns; include a deterministic tie-breaker when needed.
3. Check whether the index can serve the query's ordering and limit. Avoid adding indexes that the workload does not use.
4. Account for extra storage and write cost, and verify plans for queries affected by the new index.
5. Treat higher `work_mem` as a workload-wide concurrency decision; each active sort can consume memory. It is not a substitute for an appropriate access path.
6. Re-test with production-like data distribution, concurrency, and cache conditions before rollout.

## Reset the local fixture

To return the exercise to its unindexed baseline, remove only the lab index:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "DROP INDEX IF EXISTS idx_sorting_lab_group_order; ANALYZE sorting_lab_records;"
```

## Stop and report

Record:

- The fixture size and number of rows matching the sort filter.
- Baseline and indexed plans, including scan type, sort method, memory/disk usage, buffers, and execution time.
- Endpoint/database latency percentiles, request rate, and errors before and after the index.
- Whether the index changed the plan and avoided sorting the full matching set.
- The production impact of index storage and write overhead, plus a safe rollout approach.
