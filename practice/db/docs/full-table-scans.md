# Production debugging exercise: full table scans

## Incident brief

A dashboard endpoint reports counts for every status in an event table. PostgreSQL scans the full table to compute the grouped counts. Here, that scan may be the right plan: the result depends on every row, and an index cannot skip rows that must contribute to the totals.

The local route `GET /api/v1/simulate/full-table-scan` runs this aggregation against a seeded 200,000-row `full_scan_lab_records` table. It returns four status counts. Use the plan and workload evidence to decide whether the scan is unnecessary—not just whether a sequential scan appears in `EXPLAIN`.

This differs from a missing-index problem: a selective query needing only a few rows may scan the table because no suitable index exists. See [missing-indexes.md](./missing-indexes.md) for that case.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/009_create_full_table_scan_lab.sql
```

Verify the fixture size and groups:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT count(*) AS total_rows FROM full_scan_lab_records;
    SELECT status, count(*) AS records
    FROM full_scan_lab_records
    GROUP BY status
    ORDER BY status;"
```

Expect 200,000 rows split evenly across four statuses.

## Capture the plan and endpoint baseline

Inspect the same aggregate used by the endpoint:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    EXPLAIN (ANALYZE, BUFFERS)
    SELECT status, COUNT(*)
    FROM full_scan_lab_records
    GROUP BY status
    ORDER BY status;"
```

The plan will typically include a sequential scan and an aggregate. That can be appropriate because all records contribute to the answer. Record actual rows, buffers, execution time, and the aggregate strategy. `EXPLAIN ANALYZE` executes the query, so run it only against this local lab.

Check the endpoint:

```bash
curl -sS -w '\nstatus=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/full-table-scan
```

Run a modest load test and record latency percentiles, request rate, and errors:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/full-table-scan
```

The endpoint should return the four counts. Its application log includes `operation=full_table_scan_simulation`, query duration, group count, and total records aggregated.

## Observe API latency

In Prometheus at `http://localhost:9090`, inspect database-query p95:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="full_table_scan_simulation"
    }[5m])
  )
)
```

The Grafana **Go API Overview** dashboard also includes endpoint and database-query p95 panels for this route. Compare database time with total request time and use PostgreSQL buffers and CPU to determine whether the scan is actually a bottleneck.

## Decide whether a full scan is a problem

For this aggregate, adding an index does not remove the need to account for every row. An index might change the access path or reduce I/O in some circumstances, but it still has to examine all relevant entries, and index maintenance has a cost. Do not add an index solely to eliminate the words `Seq Scan` from a plan.

Investigate further if the endpoint is slow or runs too frequently:

1. Confirm the application really needs counts over the entire table on every request.
2. Check whether a cached or incrementally maintained summary, materialized view, or pre-aggregated table would meet freshness requirements.
3. Consider partitioning or retention when queries can safely exclude old data.
4. Compare query latency, buffers, CPU, and freshness needs before and after any change.
5. For queries that return only a small fraction of rows, check whether a suitable selective index is missing; that is the separate case in [missing-indexes.md](./missing-indexes.md).

## Stop and report

Record:

- Table row count and status counts.
- Plan type, rows scanned, buffers, aggregate strategy, and execution time.
- Endpoint/database latency percentiles, request rate, and errors.
- Whether reading all rows is required by the endpoint's semantics.
- Whether caching, pre-aggregation, partitioning, or no change is the safest option.
