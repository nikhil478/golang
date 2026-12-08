package metrics

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

type DBCollector struct {
	pool                       *pgxpool.Pool
	total, idle, acquired, max *prometheus.Desc
}

func NewRegistry() *prometheus.Registry { return prometheus.NewRegistry() }
func RegisterGoCollectors(r *prometheus.Registry) {
	r.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
}
func RegisterDBCollectors(r *prometheus.Registry, pool *pgxpool.Pool) {
	r.MustRegister(&DBCollector{pool: pool, total: prometheus.NewDesc("db_pool_total_connections", "Total connections in the PostgreSQL pool", nil, nil), idle: prometheus.NewDesc("db_pool_idle_connections", "Idle connections in the PostgreSQL pool", nil, nil), acquired: prometheus.NewDesc("db_pool_acquired_connections", "Acquired connections in the PostgreSQL pool", nil, nil), max: prometheus.NewDesc("db_pool_max_connections", "Maximum configured PostgreSQL pool connections", nil, nil)})
}
func (c *DBCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- c.total
	ch <- c.idle
	ch <- c.acquired
	ch <- c.max
}
func (c *DBCollector) Collect(ch chan<- prometheus.Metric) {
	s := c.pool.Stat()
	ch <- prometheus.MustNewConstMetric(c.total, prometheus.GaugeValue, float64(s.TotalConns()))
	ch <- prometheus.MustNewConstMetric(c.idle, prometheus.GaugeValue, float64(s.IdleConns()))
	ch <- prometheus.MustNewConstMetric(c.acquired, prometheus.GaugeValue, float64(s.AcquiredConns()))
	ch <- prometheus.MustNewConstMetric(c.max, prometheus.GaugeValue, float64(s.MaxConns()))
}
