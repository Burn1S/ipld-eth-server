package serve

import (
	"testing"

	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadCacheConfigDefaults verifies the default values returned by
// loadCacheConfig when no cache environment variables are set.
func TestLoadCacheConfigDefaults(t *testing.T) {
	viper.Reset()

	c := &Config{}
	cfg := c.loadCacheConfig()

	require.NotNil(t, cfg)
	// The cache is disabled by default.
	assert.False(t, cfg.Enabled, "cache should be disabled by default")
	// CACHE_SIZE_MB is unset, so loadCacheConfig falls back to the default 256.
	assert.Equal(t, 256, cfg.SizeMB, "SizeMB should default to 256 when unset")
}

// TestLoadCacheConfigDisabledByDefault verifies Enabled is false when
// CACHE_ENABLED is not set.
func TestLoadCacheConfigDisabledByDefault(t *testing.T) {
	viper.Reset()

	c := &Config{}
	cfg := c.loadCacheConfig()

	require.NotNil(t, cfg)
	assert.False(t, cfg.Enabled, "cache must be disabled (Enabled=false) by default")
}

// TestLoadCacheConfigTTLBlocks verifies that TTLBlocks contains all six data
// types with the expected block-based TTLs.
func TestLoadCacheConfigTTLBlocks(t *testing.T) {
	viper.Reset()

	c := &Config{}
	cfg := c.loadCacheConfig()

	require.NotNil(t, cfg)
	require.NotNil(t, cfg.TTLBlocks)

	expected := map[string]int{
		"block_headers": 100,
		"transactions":  50,
		"balances":      10,
		"storage":       10,
		"code":          1000,
		"logs":          20,
	}

	assert.Len(t, cfg.TTLBlocks, len(expected), "TTLBlocks must contain exactly the expected data types")
	for dataType, ttl := range expected {
		assert.Equal(t, ttl, cfg.TTLBlocks[dataType], "TTL for %q", dataType)
	}
}

// TestLoadCacheConfigEnabled verifies the cache can be enabled and its size
// configured via viper.
func TestLoadCacheConfigEnabled(t *testing.T) {
	viper.Reset()
	viper.Set(CACHE_ENABLED, true)
	viper.Set(CACHE_SIZE_MB, 256)

	c := &Config{}
	cfg := c.loadCacheConfig()

	require.NotNil(t, cfg)
	assert.True(t, cfg.Enabled, "cache should be enabled when CACHE_ENABLED=true")
	assert.Equal(t, 256, cfg.SizeMB, "SizeMB should reflect the configured value")
}
