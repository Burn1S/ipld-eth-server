package prom

import (
	"sync"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// initOnce ensures Init() (which registers metrics globally via promauto) is
// called exactly once across all tests in this package, since a second call
// would panic on duplicate registration.
var initOnce sync.Once

func ensureInit() {
	initOnce.Do(Init)
}

// TestCacheMetricsNoPanicWithoutInit verifies that the cache metric wrappers
// are nil-safe and do not panic when Init() has not been called (metrics
// disabled). This is important because the cache package may be exercised in
// contexts where the prometheus metrics subsystem is never initialized.
func TestCacheMetricsNoPanicWithoutInit(t *testing.T) {
	require.NotPanics(t, RecordCacheHit, "RecordCacheHit should not panic without Init")
	require.NotPanics(t, RecordCacheMiss, "RecordCacheMiss should not panic without Init")
	require.NotPanics(t, RecordCacheEviction, "RecordCacheEviction should not panic without Init")
	require.NotPanics(t, func() { UpdateCacheEntries(42) }, "UpdateCacheEntries should not panic without Init")
	require.NotPanics(t, func() { ObserveCacheDuration(time.Millisecond) }, "ObserveCacheDuration should not panic without Init")
}

// TestCacheMetricsRecordAndObserve verifies that, after Init(), the cache
// metric wrappers actually update the underlying Prometheus metrics.
func TestCacheMetricsRecordAndObserve(t *testing.T) {
	ensureInit()

	// Metrics must be registered.
	require.NotNil(t, cacheHits)
	require.NotNil(t, cacheMisses)
	require.NotNil(t, cacheEvictions)
	require.NotNil(t, cacheEntries)
	require.NotNil(t, cacheDuration)

	hitsBefore := testutil.ToFloat64(cacheHits)
	missesBefore := testutil.ToFloat64(cacheMisses)
	evictionsBefore := testutil.ToFloat64(cacheEvictions)

	// Exercise each wrapper.
	RecordCacheHit()
	RecordCacheHit()
	RecordCacheMiss()
	RecordCacheEviction()
	UpdateCacheEntries(7)
	ObserveCacheDuration(1500 * time.Millisecond)

	// Counter increments.
	assert.Equal(t, hitsBefore+2, testutil.ToFloat64(cacheHits), "cache hits counter should increment by 2")
	assert.Equal(t, missesBefore+1, testutil.ToFloat64(cacheMisses), "cache misses counter should increment by 1")
	assert.Equal(t, evictionsBefore+1, testutil.ToFloat64(cacheEvictions), "cache evictions counter should increment by 1")

	// Gauge value.
	assert.Equal(t, float64(7), testutil.ToFloat64(cacheEntries), "cache entries gauge should be set to 7")
}

// TestUpdateCacheEntries verifies UpdateCacheEntries sets the gauge correctly
// after Init().
func TestUpdateCacheEntries(t *testing.T) {
	ensureInit()

	require.NotNil(t, cacheEntries)

	UpdateCacheEntries(0)
	assert.Equal(t, float64(0), testutil.ToFloat64(cacheEntries), "entries gauge should be 0")

	UpdateCacheEntries(123)
	assert.Equal(t, float64(123), testutil.ToFloat64(cacheEntries), "entries gauge should be 123")

	UpdateCacheEntries(-5)
	assert.Equal(t, float64(-5), testutil.ToFloat64(cacheEntries), "entries gauge should be -5")
}

// TestObserveCacheDuration verifies ObserveCacheDuration records observations
// into the histogram without panicking. The duration is converted to seconds
// internally; here we simply assert the operation is safe and idempotent.
func TestObserveCacheDuration(t *testing.T) {
	ensureInit()

	require.NotNil(t, cacheDuration)

	require.NotPanics(t, func() { ObserveCacheDuration(time.Second) }, "ObserveCacheDuration(1s) should not panic")
	require.NotPanics(t, func() { ObserveCacheDuration(1500 * time.Millisecond) }, "ObserveCacheDuration(1.5s) should not panic")
	require.NotPanics(t, func() { ObserveCacheDuration(0) }, "ObserveCacheDuration(0) should not panic")
}
