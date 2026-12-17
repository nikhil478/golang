# Production debugging exercise: expensive JOINs

## Incident brief

A sales-summary endpoint has high database latency. It joins customers, orders, order items, and products, but its query materializes the full joined dataset before applying selective region and order-status filters. This forces PostgreSQL to process rows that are discarded later.

The local fixture contains 1,000 customers, 20,000 orders, 100,000 order items, and 200 products. `GET /api/v1/simulate/expensive-join` uses the intentionally broad materialized join; `GET /api/v1/simulate/expensive-join-fixed` pushes filters into the join query. Both return the top 20 products by revenue for west-region customers with completed orders.

The materialized CTE is an explicit way to reproduce the symptom consistently; real production issues can arise from much larger relations, poor join order, missing join-key indexes, weak selectivity, or accidental many-to-many joins. A JOIN is not inherently expensive—use plans and workload evidence before changing it.

## Start the lab

From the repository root:

```bash
docker compose -f practice/db/docker-compose.yml up --build
```

For an existing PostgreSQL volume, apply the fixture migration:

```bash
docker compose -f practice/db/docker-compose.yml exec -T postgres \
  psql -U app -d tasks < practice/db/migrations/008_create_expensive_join_lab.sql
```

Verify the fixture size and selectivity:

```bash
docker compose -f practice/db/docker-compose.yml exec postgres \
  psql -U app -d tasks -c "
    SELECT (SELECT count(*) FROM sales_customers) AS customers,
           (SELECT count(*) FROM sales_orders) AS orders,
           (SELECT count(*) FROM sales_order_items) AS order_items,
           (SELECT count(*) FROM sales_products) AS products;
    SELECT count(*) AS qualifying_orders
    FROM sales_orders AS o
    JOIN sales_customers AS c ON c.id = o.customer_id
    WHERE c.region = 'west' AND o.status = 'completed';"
```

Expect 1,000 customers, 20,000 orders, 100,000 items, and 200 products; the qualifying order count should be much smaller than the full order count.

## Capture the baseline

Check the broad-join endpoint:

```bash
curl -sS -o /dev/null -w 'status=%{http_code} total=%{time_total}s\n' \
  http://localhost:8080/api/v1/simulate/expensive-join
```

Capture a modest load-test baseline:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/expensive-join
```

Record latency percentiles, requests per second, and errors. The response contains up to 20 products. The API log reports `operation=expensive_join_simulation`, `query_count=1`, and the number of returned rows.

## Inspect query plans and telemetry

In PostgreSQL, capture the same broad materialization used by the endpoint:

```sql
EXPLAIN (ANALYZE, BUFFERS)
WITH joined_sales AS MATERIALIZED (
    SELECT c.region, o.status, p.id AS product_id, p.name AS product_name,
           oi.quantity * p.price_cents AS line_revenue_cents
    FROM sales_customers AS c
    JOIN sales_orders AS o ON o.customer_id = c.id
    JOIN sales_order_items AS oi ON oi.order_id = o.id
    JOIN sales_products AS p ON p.id = oi.product_id
)
SELECT product_id, product_name, SUM(line_revenue_cents) AS revenue_cents
FROM joined_sales
WHERE region = 'west' AND status = 'completed'
GROUP BY product_id, product_name
ORDER BY revenue_cents DESC, product_id
LIMIT 20;
```

Look at the number of rows produced by the CTE versus the rows that survive the filters, sort/aggregate work, shared buffers, and execution time. `EXPLAIN ANALYZE` executes the query; run it only against this local lab.

Compare database-call p95 in Prometheus at `http://localhost:9090`:

```promql
histogram_quantile(
  0.95,
  sum by (instance, operation, le) (
    rate(db_query_duration_seconds_bucket{
      operation=~"expensive_join.*_simulation"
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
      route=~"GET /api/v1/simulate/expensive-join(-fixed)?"
    }[5m])
  )
)
```

Application logs from both API instances are available with:

```bash
docker compose -f practice/db/docker-compose.yml logs --since 5m api-1 api-2
```

## Compare with filter pushdown

Run the optimized route under the same load:

```bash
npx autocannon -d 60 -c 5 http://localhost:8080/api/v1/simulate/expensive-join-fixed
```

Capture its plan:

```sql
EXPLAIN (ANALYZE, BUFFERS)
SELECT p.id, p.name, SUM(oi.quantity * p.price_cents) AS revenue_cents
FROM sales_customers AS c
JOIN sales_orders AS o ON o.customer_id = c.id
JOIN sales_order_items AS oi ON oi.order_id = o.id
JOIN sales_products AS p ON p.id = oi.product_id
WHERE c.region = 'west' AND o.status = 'completed'
GROUP BY p.id, p.name
ORDER BY revenue_cents DESC, p.id
LIMIT 20;
```

The fixed route applies the same filters and computes the same top products, but makes them available to the planner before it joins the larger order-item relation. Compare actual rows at each join, rows removed by filters, buffers, aggregate/sort work, database p95, and request p95. Plans can vary with PostgreSQL estimates and machine state; assess the observed plan rather than expecting a particular join algorithm.

## Production investigation

When a JOIN is expensive:

1. Capture the exact SQL and an `EXPLAIN (ANALYZE, BUFFERS)` plan using representative parameters.
2. Compare estimated and actual rows at each join; large discrepancies can lead to poor join choices.
3. Check join cardinality and uniqueness constraints. Accidental many-to-many joins can multiply rows unexpectedly.
4. Apply selective predicates as early as semantics allow, and aggregate large child relations before joining when that preserves the required result.
5. Verify indexes on join keys and selective filter columns, and account for their write/storage costs.
6. Avoid selecting unused columns and return bounded, paginated results.
7. Recheck correctness and plans with realistic data distributions before deploying.

## Stop and report

Record:

- Baseline and fixed-route latency percentiles, request rate, and errors.
- Actual rows and buffers at each join, plus aggregate/sort work.
- Whether filters reduced rows before the large join in the fixed plan.
- Confirmation that both routes return the same ranked products and revenue.
- Remaining production risks, including data skew and plan changes with different parameters.
