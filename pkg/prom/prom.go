// VulcanizeDB
// Copyright © 2020 Vulcanize

// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.

// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.

// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <http://www.gnu.org/licenses/>.

package prom

import (
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

const (
	namespace = "ipld_eth_server"

	subsystemHTTP  = "http"
	subsystemWS    = "ws"
	subsystemIPC   = "ipc"
	subsystemCache = "cache"
)

var (
	metrics bool

	httpCount    *prometheus.CounterVec
	httpDuration *prometheus.HistogramVec
	wsCount      prometheus.Gauge
	ipcCount     prometheus.Gauge

	cacheHits      prometheus.Counter
	cacheMisses    prometheus.Counter
	cacheEvictions prometheus.Counter
	cacheEntries   prometheus.Gauge
	cacheDuration  prometheus.Histogram
)

// Init module initialization
func Init() {
	metrics = true

	httpCount = promauto.NewCounterVec(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: subsystemHTTP,
		Name:      "count",
		Help:      "http request count",
	}, []string{"method"})

	httpDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Namespace: namespace,
		Subsystem: subsystemHTTP,
		Name:      "duration",
		Help:      "http request duration",
	}, []string{"method"})

	wsCount = promauto.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace,
		Subsystem: subsystemWS,
		Name:      "count",
		Help:      "websocket connection count",
	})

	ipcCount = promauto.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace,
		Subsystem: subsystemIPC,
		Name:      "count",
		Help:      "unix socket connection count",
	})

	cacheHits = promauto.NewCounter(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: subsystemCache,
		Name:      "hits_total",
		Help:      "Total number of cache hits",
	})

	cacheMisses = promauto.NewCounter(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: subsystemCache,
		Name:      "misses_total",
		Help:      "Total number of cache misses",
	})

	cacheEvictions = promauto.NewCounter(prometheus.CounterOpts{
		Namespace: namespace,
		Subsystem: subsystemCache,
		Name:      "evictions_total",
		Help:      "Total number of cache evictions",
	})

	cacheEntries = promauto.NewGauge(prometheus.GaugeOpts{
		Namespace: namespace,
		Subsystem: subsystemCache,
		Name:      "entries",
		Help:      "Current number of cache entries",
	})

	cacheDuration = promauto.NewHistogram(prometheus.HistogramOpts{
		Namespace: namespace,
		Subsystem: subsystemCache,
		Name:      "access_duration_seconds",
		Help:      "Cache access duration in seconds",
		Buckets:   prometheus.DefBuckets,
	})
}

// RegisterDBCollector create metric colletor for given connection
func RegisterDBCollector(name string, db *sqlx.DB) {
	if metrics {
		prometheus.Register(NewDBStatsCollector(name, db))
	}
}

// RecordCacheHit increments the cache hits counter.
func RecordCacheHit() {
	if cacheHits != nil {
		cacheHits.Inc()
	}
}

// RecordCacheMiss increments the cache misses counter.
func RecordCacheMiss() {
	if cacheMisses != nil {
		cacheMisses.Inc()
	}
}

// RecordCacheEviction increments the cache evictions counter.
func RecordCacheEviction() {
	if cacheEvictions != nil {
		cacheEvictions.Inc()
	}
}

// UpdateCacheEntries sets the cache entries gauge to the given count.
func UpdateCacheEntries(count int64) {
	if cacheEntries != nil {
		cacheEntries.Set(float64(count))
	}
}

// ObserveCacheDuration records a cache access duration.
func ObserveCacheDuration(duration time.Duration) {
	if cacheDuration != nil {
		cacheDuration.Observe(duration.Seconds())
	}
}
