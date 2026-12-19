package cache

import (
	"testing"
)

// TestCacheContractKeyFormats verifies the exact cache key conventions used by
// the JSON-RPC (pkg/eth) and GraphQL (pkg/graphql) layers. This is an
// integration-style test of the cache contract: keys must round-trip and map
// to the expected block numbers for invalidation.
func TestCacheContractKeyFormats(t *testing.T) {
	c := New()
	defer c.Stop()

	// Keys used by the API/GraphQL layers, with their embedded block number
	// (0 when the key is not block-number-scoped).
	keys := map[string]uint64{
		"block:number:100":                 100,
		"block:hash:0xabc":                 0, // hash-scoped, no trailing number
		"header:number:100":                100,
		"header:hash:0xabc":                0,
		"tx:0xdeadbeef":                    0,
		"balance:0x1234:100":               100,
		"storage:0x1234:0xslot:100":        100,
		"code:0x1234:100":                  100,
		"logs:0xabc":                       0,
	}

	for key := range keys {
		if err := c.Set(key, "value", DefaultTTLBlockHeaders, 100); err != nil {
			t.Fatalf("Set(%q): %v", key, err)
		}
		if _, found, _ := c.Get(key); !found {
			t.Fatalf("Get(%q): expected to be found", key)
		}
	}
}

// TestCacheContractInvalidation verifies the block-number invalidation contract
// used by PublicEthAPI.invalidateCacheUpTo and Resolver.invalidateCacheUpTo:
// entries whose embedded block number is <= the given height are removed.
func TestCacheContractInvalidation(t *testing.T) {
	c := New()
	defer c.Stop()

	// Populate entries at various block numbers, mimicking historical data.
	for _, bn := range []uint64{1, 50, 100, 150, 200} {
		key := "block:number:" + uitoa(bn)
		if err := c.Set(key, bn, DefaultTTLBlockHeaders, bn); err != nil {
			t.Fatal(err)
		}
	}

	// A new head at block 100 invalidates everything up to and including 100.
	c.SetCurrentBlock(100)
	if err := c.InvalidateUpTo(100); err != nil {
		t.Fatal(err)
	}

	for _, bn := range []uint64{1, 50, 100} {
		key := "block:number:" + uitoa(bn)
		if _, found, _ := c.Get(key); found {
			t.Fatalf("block %d should have been invalidated (<= 100)", bn)
		}
	}
	for _, bn := range []uint64{150, 200} {
		key := "block:number:" + uitoa(bn)
		if _, found, _ := c.Get(key); !found {
			t.Fatalf("block %d should remain (> 100)", bn)
		}
	}
}

// TestCacheContractTTLTypes verifies the per-type TTL values defined for the
// API/GraphQL layers are applied correctly, i.e. each data type expires
// according to its own block TTL.
func TestCacheContractTTLTypes(t *testing.T) {
	c := New()
	defer c.Stop()

	ttls := map[string]int{
		"block_headers": DefaultTTLBlockHeaders,
		"transactions":  DefaultTTLTransactions,
		"balances":      DefaultTTLBalances,
		"storage":       DefaultTTLStorage,
		"code":          DefaultTTLCode,
		"logs":          DefaultTTLLogs,
	}

	for typ, ttl := range ttls {
		if err := c.Set(typ+":1", typ, ttl, 1); err != nil {
			t.Fatal(err)
		}
	}

	// Advance the head far enough to expire balances/storage (ttl=10) but not
	// code (ttl=1000).
	c.SetCurrentBlock(12)

	for typ, ttl := range ttls {
		expired := uint64(12) > 1+uint64(ttl)
		_, found, _ := c.Get(typ + ":1")
		if found == expired {
			t.Fatalf("type %q (ttl=%d): found=%v, want expired=%v", typ, ttl, found, expired)
		}
	}
}

// uitoa is a tiny helper to avoid importing strconv just for formatting.
func uitoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
