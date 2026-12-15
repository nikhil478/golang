# Sample investigation: incorrect database index

This document records one end-to-end run of the incorrect-index exercise, including the commands used and the observed output. Timings are from one local Mac/Colima run and are examples, not performance guarantees.

The beginner procedure is also available in [incorrect-indexes.md](./incorrect-indexes.md).

## Incident

The endpoint searches for the newest 50 open events for tenant 7:

```http
GET /api/v1/simulate/incorrect-index
```

The `index_lab_events` table contained 200,000 seeded rows and about 500 rows matching the query. The original index was:

```sql
CREATE INDEX idx_index_lab_events_status_created_at
    ON index_lab_events (status, created_at DESC);
```

It could filter by `status` and return rows in date order, but it did not include `tenant_id`.

## 1. Check the environment

From the repository root:

```bash
pwd
docker-compose -f practice/db/docker-compose.yml ps
```

The working directory was:

```text
/Users/nikhilmatta/dev/projects/golang
```

The API instances, PostgreSQL, Prometheus, Grafana, Nginx, and postgres_exporter were running. PostgreSQL reported healthy.

## 2. Rebuild the API

The API was rebuilt so the incorrect-index route and metrics were available:

```bash
docker-compose -f practice/db/docker-compose.yml up -d --build
```

The build succeeded; both API images were built and the services started.

## 3. Apply the fixture migration

Because the database volume already existed, its init scripts did not run again. The fixture migration was applied manually:

```bash
docker-compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/005_create_index_lab_events.sql
```

Observed output:

```text
CREATE TABLE
INSERT 0 200000
CREATE INDEX
ANALYZE
```

## 4. Verify matching rows and endpoint

The fixture count query was:

```bash
docker-compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "SELECT count(*) AS matching_events FROM index_lab_events WHERE tenant_id = 7 AND status = 'open';"
```

Observed matching count:

```text
 matching_events
-----------------
             500
```

A single request was successful:

```bash
curl -sS -o /dev/null -w 'HTTP status: %{http_code}; request time: %{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/incorrect-index
```

```text
HTTP status: 200; request time: 0.003927s
```

## 5. Capture the before-index load test

The first two-minute load test was run before creating the candidate index:

```bash
npx autocannon -d 120 -c 10 http://localhost:8080/api/v1/simulate/incorrect-index
```

Observed latency:

| Percentile/statistic | Result |
|---|---:|
| 2.5% | 4 ms |
| 50% (median) | 61 ms |
| 97.5% | 125 ms |
| 99% | 132 ms |
| Average | 61.77 ms |
| Maximum | 182 ms |

Observed throughput:

| Percentile/statistic | Result |
|---|---:|
| 1% | 2,417 requests/sec |
| 2.5% | 2,445 requests/sec |
| 50% | 2,555 requests/sec |
| 97.5% | 2,647 requests/sec |
| Average | 2,549.75 requests/sec |
| Minimum | 2,395 requests/sec |

Autocannon reported about 306,000 requests in 120 seconds and 2.07 GB transferred.

## 6. Observe the before-index metrics

Prometheus was opened at [http://localhost:9090](http://localhost:9090). The endpoint p95 query was:

```promql
histogram_quantile(
  0.95,
  sum by (instance, route, le) (
    rate(http_request_duration_seconds_bucket{
      route="GET /api/v1/simulate/incorrect-index"
    }[5m])
  )
)
```

Observed values:

```text
api-1:8080  0.008275224203620927 seconds  (~8.28 ms)
api-2:8080  0.008332507012576996 seconds  (~8.33 ms)
```

The database-call p95 query was:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation="incorrect_index_simulation"
    }[5m])
  )
)
```

Observed values:

```text
api-1:8080  0.008087781620850942 seconds  (~8.09 ms)
api-2:8080  0.008152737707879384 seconds  (~8.15 ms)
```

In Grafana at [http://localhost:3000](http://localhost:3000), the **Go API Overview** dashboard showed approximately 8.15 ms for the endpoint panel and 8.05 ms for the database panel.

## 7. Check the before-index logs

Recent logs were viewed with:

```bash
docker-compose -f practice/db/docker-compose.yml logs --tail=10 api-1 api-2
```

Representative successful entries showed:

```json
{"level":"INFO","msg":"database query completed","operation":"incorrect_index_simulation","duration_ms":4.060253,"rows":50,"tenant_id":7,"status":"open"}
{"level":"INFO","msg":"database query completed","operation":"incorrect_index_simulation","duration_ms":3.507127,"rows":50,"tenant_id":7,"status":"open"}
```

Some nearby entries were `request failed` with `context canceled`. Such entries mean a request was canceled while its database call was in progress; correlate their timestamps with the load-test stop time. The later Prometheus 5xx query showed zero errors during its one-minute window.

## 8. Inspect the original query plan

The query plan was captured in `psql` using:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT id, tenant_id, status, details, created_at
FROM index_lab_events
WHERE status = 'open' AND tenant_id = 7
ORDER BY created_at DESC
LIMIT 50;
```

Relevant observed plan:

```text
Limit (actual time=0.080..0.863 rows=50 loops=1)
  Buffers: shared hit=133
  -> Index Scan using idx_index_lab_events_status_created_at
       (actual time=0.078..0.858 rows=50 loops=1)
       Index Cond: (status = 'open'::text)
       Filter: (tenant_id = 7)
       Rows Removed by Filter: 4944
       Buffers: shared hit=133
Planning Time: 0.496 ms
Execution Time: 0.892 ms
```

This confirmed the index was being used only for `status`. PostgreSQL filtered `tenant_id` afterward, removing 4,944 rows to return 50.

## 9. Create and verify the candidate index

After saving the baseline, the candidate index was created:

```sql
CREATE INDEX idx_index_lab_events_tenant_status_created_at
    ON index_lab_events (tenant_id, status, created_at DESC);

ANALYZE index_lab_events;
```

The same `EXPLAIN (ANALYZE, BUFFERS)` query was run again. Relevant observed plan:

```text
Limit (actual time=0.037..0.091 rows=50 loops=1)
  Buffers: shared hit=50 read=3
  -> Index Scan using idx_index_lab_events_tenant_status_created_at
       (actual time=0.036..0.086 rows=50 loops=1)
       Index Cond: ((tenant_id = 7) AND (status = 'open'::text))
       Buffers: shared hit=50 read=3
Planning Time: 0.274 ms
Execution Time: 0.105 ms
```

Now both equality predicates were in `Index Cond`; there was no tenant filter and no separate sort. This one execution took about 0.105 ms versus 0.892 ms before, roughly 8.5 times faster. Single-run timings vary with cache state and machine load.

## 10. Capture the after-index load test

The same autocannon command was run after creating the candidate index:

```bash
npx autocannon -d 120 -c 10 http://localhost:8080/api/v1/simulate/incorrect-index
```

Observed latency:

| Percentile/statistic | Result |
|---|---:|
| 2.5% | 3 ms |
| 50% (median) | 60 ms |
| 97.5% | 123 ms |
| 99% | 131 ms |
| Average | 60.75 ms |
| Maximum | 187 ms |

Observed throughput:

| Percentile/statistic | Result |
|---|---:|
| 1% | 4,363 requests/sec |
| 2.5% | 4,399 requests/sec |
| 50% | 4,711 requests/sec |
| 97.5% | 4,939 requests/sec |
| Average | 4,706.44 requests/sec |
| Minimum | 4,345 requests/sec |

Autocannon reported about 565,000 requests in 120 seconds and 3.83 GB transferred. Average throughput increased by about 85%; median client-observed latency changed only slightly, from 61.77 ms to 60.75 ms.

## 11. Compare after-index metrics and errors

After the second load test, Prometheus was queried with the same expressions, using a one-minute rate window.

Endpoint p95:

```text
api-1:8080  0.004756223386832624 seconds  (~4.76 ms)
api-2:8080  0.0047548074976721585 seconds (~4.75 ms)
```

Database-call p95:

```text
api-1:8080  0.004751226017379334 seconds (~4.75 ms)
api-2:8080  0.00475 seconds              (~4.75 ms)
```

Grafana showed approximately 4.75 ms for both incorrect-index panels. The one-minute 5xx query returned:

```text
api-1:8080  0
api-2:8080  0
```

The API and database p95 both improved by roughly 40–43%, and the two API instances remained similar.

## Conclusion

The original index did not match the query's full filter shape. It supported the status predicate and ordering, but left `tenant_id` as a post-index filter. The candidate index added `tenant_id` before `status` and `created_at`, allowing PostgreSQL to use both equality predicates and the requested ordering directly.

The plans and server-side metrics showed a clear improvement. Autocannon's client median changed very little while throughput increased; client timings include more than the database call, including proxy, response-transfer, and client-side effects. The 2.07 GB and 3.83 GB transfer totals also show this test moves substantial response data. Do not treat the single-machine timings as production targets.

The candidate index remains installed in the local database. To restore the original intentionally incorrect-index baseline for another comparison, drop only the candidate index:

```sql
DROP INDEX IF EXISTS idx_index_lab_events_tenant_status_created_at;
```
