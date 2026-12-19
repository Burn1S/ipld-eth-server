package cache

import (
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestGetSetFound(t *testing.T) {
	c := New()
	defer c.Stop()

	if err := c.Set("block:number:1", "value-1", DefaultTTLBlockHeaders, 1); err != nil {
		t.Fatalf("Set: %v", err)
	}

	v, found, err := c.Get("block:number:1")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !found {
		t.Fatal("expected found=true")
	}
	if v != "value-1" {
		t.Fatalf("got %v, want %q", v, "value-1")
	}
}

func TestGetMiss(t *testing.T) {
	c := New()
	defer c.Stop()

	v, found, err := c.Get("block:number:999")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if found {
		t.Fatal("expected found=false")
	}
	if v != nil {
		t.Fatalf("got %v, want nil", v)
	}
}

func TestGetEmptyKey(t *testing.T) {
	c := New()
	defer c.Stop()

	if _, _, err := c.Get(""); err == nil {
		t.Fatal("expected error for empty key")
	}
	if err := c.Set("", "x", 10, 1); err == nil {
		t.Fatal("expected error for empty key")
	}
	if err := c.Set("k", "x", 0, 1); err == nil {
		t.Fatal("expected error for non-positive ttl")
	}
	if err := c.Set("k", "x", -1, 1); err == nil {
		t.Fatal("expected error for negative ttl")
	}
}

func TestSetOverwriteUpdatesValueAndTTL(t *testing.T) {
	c := New()
	defer c.Stop()

	if err := c.Set("key", "first", 100, 1); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("key", "second", 100, 1); err != nil {
		t.Fatal(err)
	}

	v, found, _ := c.Get("key")
	if !found || v != "second" {
		t.Fatalf("got %v/%v, want second/true", v, found)
	}
	if c.Len() != 1 {
		t.Fatalf("len=%d, want 1", c.Len())
	}
}

// TestBlockTTLExpiryOnGet verifies that an entry expires when the current
// block number advances past blockNumber+ttl.
func TestBlockTTLExpiryOnGet(t *testing.T) {
	c := New()
	defer c.Stop()

	// Entry written at block 10 with a 10-block TTL: valid through block 20.
	if err := c.Set("block:number:10", "v", 10, 10); err != nil {
		t.Fatal(err)
	}

	// At block 20 the entry is still valid (20 <= 10+10).
	c.SetCurrentBlock(20)
	if _, found, _ := c.Get("block:number:10"); !found {
		t.Fatal("entry should still be valid at block 20")
	}

	// At block 21 the entry has expired (21 > 20).
	c.SetCurrentBlock(21)
	if _, found, _ := c.Get("block:number:10"); found {
		t.Fatal("entry should have expired at block 21")
	}
	if c.Len() != 0 {
		t.Fatalf("len=%d, want 0 after expiry", c.Len())
	}

	s := c.Stats()
	if s.Expired < 1 {
		t.Fatalf("Expired=%d, want >=1", s.Expired)
	}
}

// TestBackgroundSweep verifies the background goroutine removes expired
// entries without an explicit Get.
func TestBackgroundSweep(t *testing.T) {
	c := New(WithSweepInterval(20 * time.Millisecond))
	defer c.Stop()

	// a:1 expires once the block advances beyond 1+1=2; b:2 is long-lived.
	if err := c.Set("a:1", "va", 1, 1); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("b:2", "vb", 1000, 1); err != nil {
		t.Fatal(err)
	}

	// Advance the block so a:1 becomes expired.
	c.SetCurrentBlock(3)

	// Wait for a few sweep cycles, polling Len() (not Get) so removal is
	// performed by the background sweeper rather than a lazy Get.
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if c.Len() == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	if c.Len() != 1 {
		t.Fatalf("len=%d, want 1 (only non-expired entry remains)", c.Len())
	}
	if _, found, _ := c.Get("a:1"); found {
		t.Fatal("expired entry should have been swept")
	}
	if _, found, _ := c.Get("b:2"); !found {
		t.Fatal("non-expired entry should remain")
	}
}

func TestLRUEviction(t *testing.T) {
	c := New(WithMaxSize(3))
	defer c.Stop()

	// Insert 1, 2, 3 (recency order 3,2,1).
	for i := 1; i <= 3; i++ {
		if err := c.Set(fmt.Sprintf("k:%d", i), i, 100, 1); err != nil {
			t.Fatal(err)
		}
	}

	// Access 1 so it becomes most recently used.
	if _, found, _ := c.Get("k:1"); !found {
		t.Fatal("k:1 should exist")
	}

	// Insert 4; least recently used is 2 and should be evicted.
	if err := c.Set("k:4", 4, 100, 1); err != nil {
		t.Fatal(err)
	}

	if _, found, _ := c.Get("k:2"); found {
		t.Fatal("k:2 should have been evicted (LRU)")
	}
	if _, found, _ := c.Get("k:1"); !found {
		t.Fatal("k:1 should remain (recently used)")
	}
	if _, found, _ := c.Get("k:3"); !found {
		t.Fatal("k:3 should remain")
	}
	if _, found, _ := c.Get("k:4"); !found {
		t.Fatal("k:4 should exist")
	}
	if c.Len() != 3 {
		t.Fatalf("len=%d, want 3", c.Len())
	}
}

func TestStatsCounters(t *testing.T) {
	c := New(WithMaxSize(2))
	defer c.Stop()

	if err := c.Set("a", "1", 100, 1); err != nil {
		t.Fatal(err)
	}
	// Hit.
	c.Get("a")
	// Misses.
	c.Get("nope")
	c.Get("nope")

	// Force eviction by inserting more than maxSize.
	c.Set("b", "2", 100, 1)
	c.Set("c", "3", 100, 1) // evicts "a"

	s := c.Stats()
	if s.Hits != 1 {
		t.Fatalf("Hits=%d, want 1", s.Hits)
	}
	if s.Misses != 2 {
		t.Fatalf("Misses=%d, want 2", s.Misses)
	}
	if s.Evictions != 1 {
		t.Fatalf("Evictions=%d, want 1", s.Evictions)
	}
	if s.Size != 2 {
		t.Fatalf("Size=%d, want 2", s.Size)
	}
}

func TestInvalidateUpTo(t *testing.T) {
	c := New()
	defer c.Stop()

	keys := map[string]int{
		"block:number:10":   100,
		"block:number:20":   100,
		"block:number:30":   100,
		"block:hash:0x1:5":  100,
		"tx:0xabc":          100,
		"balance:0xdead:50": 100,
	}
	for k, ttl := range keys {
		if err := c.Set(k, "v", ttl, 1); err != nil {
			t.Fatal(err)
		}
	}

	if err := c.InvalidateUpTo(10); err != nil {
		t.Fatal(err)
	}

	for key, present := range map[string]bool{
		"block:number:10":   false, // 10 <= 10
		"block:number:20":   true,  // 20 > 10
		"block:number:30":   true,  // 30 > 10
		"block:hash:0x1:5":  false, // 5 <= 10
		"tx:0xabc":          true,  // non-numeric trailing
		"balance:0xdead:50": true,  // 50 > 10
	} {
		if _, found, _ := c.Get(key); found != present {
			t.Fatalf("key %q found=%v, want %v", key, found, present)
		}
	}
}

func TestClear(t *testing.T) {
	c := New()
	defer c.Stop()

	for i := 0; i < 5; i++ {
		if err := c.Set("k:"+strconv.Itoa(i), i, 100, 1); err != nil {
			t.Fatal(err)
		}
	}
	c.Clear()
	if c.Len() != 0 {
		t.Fatalf("len=%d, want 0", c.Len())
	}
	// Ensure the cache is still usable after Clear.
	if err := c.Set("k:new", 1, 100, 1); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := c.Get("k:new"); !found {
		t.Fatal("cache should be usable after Clear")
	}
}

func TestSetCurrentBlock(t *testing.T) {
	c := New()
	defer c.Stop()

	if c.CurrentBlock() != 0 {
		t.Fatalf("initial CurrentBlock=%d, want 0", c.CurrentBlock())
	}

	// Monotonic: never decreases.
	c.SetCurrentBlock(100)
	c.SetCurrentBlock(50)
	if c.CurrentBlock() != 100 {
		t.Fatalf("CurrentBlock=%d, want 100 (monotonic)", c.CurrentBlock())
	}

	c.SetCurrentBlock(200)
	if c.CurrentBlock() != 200 {
		t.Fatalf("CurrentBlock=%d, want 200", c.CurrentBlock())
	}
}

func TestConcurrentAccess(t *testing.T) {
	c := New(WithMaxSize(5000))
	defer c.Stop()

	const (
		workers   = 16
		opsPerWkr = 500
	)

	var wg sync.WaitGroup
	wg.Add(workers)
	for w := 0; w < workers; w++ {
		go func(w int) {
			defer wg.Done()
			for i := 0; i < opsPerWkr; i++ {
				key := fmt.Sprintf("key:%d", (w+i)%1000)
				bn := uint64(i % 2000)
				switch i % 3 {
				case 0:
					_ = c.Set(key, i, 100, bn)
				case 1:
					c.SetCurrentBlock(bn)
					_, _, _ = c.Get(key)
				case 2:
					_ = c.InvalidateUpTo(bn)
				}
			}
		}(w)
	}
	wg.Wait()

	// The cache should remain internally consistent.
	_ = c.Stats()
	_ = c.Len()
}

func TestStopIsIdempotent(t *testing.T) {
	c := New()
	c.Stop()
	c.Stop() // must not panic or block
}

func TestParseTrailingBlockNumber(t *testing.T) {
	tests := []struct {
		key  string
		want uint64
		ok   bool
	}{
		{"block:number:12345", 12345, true},
		{"block:hash:0xabc:42", 42, true},
		{"tx:0xdead", 0, false},
		{"code:0xbeef", 0, false},
		{"block:number:", 0, false},
		{"", 0, false},
		{"12345", 12345, true},
	}
	for _, tt := range tests {
		got, ok := parseTrailingBlockNumber(tt.key)
		if got != tt.want || ok != tt.ok {
			t.Fatalf("parseTrailingBlockNumber(%q) = (%d,%v), want (%d,%v)",
				tt.key, got, ok, tt.want, tt.ok)
		}
	}
}

// TestCacheWithMetrics verifies that Stats() accurately reflects hits, misses,
// and evictions across a mix of operations.
func TestCacheWithMetrics(t *testing.T) {
	c := New(WithMaxSize(3))
	defer c.Stop()

	// Populate the cache.
	for i := 1; i <= 3; i++ {
		if err := c.Set(fmt.Sprintf("k:%d", i), i, 100, uint64(i)); err != nil {
			t.Fatal(err)
		}
	}

	// Two hits.
	c.Get("k:1")
	c.Get("k:1")

	// Two misses.
	c.Get("missing:1")
	c.Get("missing:2")

	// Force one eviction by inserting a 4th entry (maxSize=3).
	if err := c.Set("k:4", 4, 100, 4); err != nil {
		t.Fatal(err)
	}

	s := c.Stats()
	if s.Hits != 2 {
		t.Fatalf("Hits=%d, want 2", s.Hits)
	}
	if s.Misses != 2 {
		t.Fatalf("Misses=%d, want 2", s.Misses)
	}
	if s.Evictions != 1 {
		t.Fatalf("Evictions=%d, want 1", s.Evictions)
	}
	if s.Size != 3 {
		t.Fatalf("Size=%d, want 3", s.Size)
	}
}

// TestInvalidateUpToEdgeCases verifies InvalidateUpTo with blockNumber=0 and
// on an empty cache.
func TestInvalidateUpToEdgeCases(t *testing.T) {
	c := New()
	defer c.Stop()

	// Invalidation on an empty cache must be a no-op and return nil.
	if err := c.InvalidateUpTo(0); err != nil {
		t.Fatalf("InvalidateUpTo(0) on empty cache: %v", err)
	}
	if err := c.InvalidateUpTo(100); err != nil {
		t.Fatalf("InvalidateUpTo(100) on empty cache: %v", err)
	}

	// Entries with embedded block number 0 are invalidated by InvalidateUpTo(0).
	if err := c.Set("block:number:0", "zero", 100, 0); err != nil {
		t.Fatal(err)
	}
	if err := c.Set("block:number:10", "ten", 100, 10); err != nil {
		t.Fatal(err)
	}

	if err := c.InvalidateUpTo(0); err != nil {
		t.Fatal(err)
	}

	if _, found, _ := c.Get("block:number:0"); found {
		t.Fatal("block:number:0 should have been invalidated (0 <= 0)")
	}
	if _, found, _ := c.Get("block:number:10"); !found {
		t.Fatal("block:number:10 should remain (10 > 0)")
	}
}

// TestSetCurrentBlockMonotonicity verifies SetCurrentBlock never decreases the
// current block number, even under out-of-order updates.
func TestSetCurrentBlockMonotonicity(t *testing.T) {
	c := New()
	defer c.Stop()

	sequence := []uint64{5, 3, 100, 42, 100, 7, 200, 1}
	expected := uint64(0)
	for _, n := range sequence {
		c.SetCurrentBlock(n)
		if n > expected {
			expected = n
		}
		if got := c.CurrentBlock(); got != expected {
			t.Fatalf("after SetCurrentBlock(%d), CurrentBlock()=%d, want %d", n, got, expected)
		}
	}
}

// TestConcurrentGetSet exercises simultaneous reads and writes from many
// goroutines, ensuring the cache stays consistent under contention.
func TestConcurrentGetSet(t *testing.T) {
	c := New(WithMaxSize(2000))
	defer c.Stop()

	const (
		readers  = 8
		writers  = 8
		ops      = 1000
	)

	var wg sync.WaitGroup
	wg.Add(readers + writers)

	// Pre-populate a few keys.
	for i := 0; i < 100; i++ {
		_ = c.Set(fmt.Sprintf("k:%d", i), i, 1000, uint64(i))
	}

	for r := 0; r < readers; r++ {
		go func(r int) {
			defer wg.Done()
			for i := 0; i < ops; i++ {
				key := fmt.Sprintf("k:%d", (r*17+i)%100)
				_, _, _ = c.Get(key)
			}
		}(r)
	}
	for w := 0; w < writers; w++ {
		go func(w int) {
			defer wg.Done()
			for i := 0; i < ops; i++ {
				key := fmt.Sprintf("k:%d", 100+(w*31+i)%900)
				_ = c.Set(key, i, 1000, uint64(i))
			}
		}(w)
	}
	wg.Wait()

	// Cache must remain internally consistent.
	_ = c.Stats()
	if c.Len() > 2000 {
		t.Fatalf("Len()=%d exceeds maxSize 2000", c.Len())
	}
}

// TestCacheKeyFormat verifies the "type:value" key convention used across the
// API and GraphQL layers can be stored and retrieved consistently.
func TestCacheKeyFormat(t *testing.T) {
	c := New()
	defer c.Stop()

	keys := []string{
		"block:number:12345",
		"block:hash:0xabc",
		"header:number:12345",
		"header:hash:0xabc",
		"tx:0xdeadbeef",
		"balance:0x1234:100",
		"storage:0x1234:0xslot:100",
		"code:0x1234:100",
		"logs:0xabc",
	}

	for i, key := range keys {
		if err := c.Set(key, i, 100, uint64(i)); err != nil {
			t.Fatalf("Set(%q): %v", key, err)
		}
	}

	for i, key := range keys {
		v, found, err := c.Get(key)
		if err != nil {
			t.Fatalf("Get(%q): %v", key, err)
		}
		if !found {
			t.Fatalf("Get(%q): expected found", key)
		}
		if v != i {
			t.Fatalf("Get(%q) = %v, want %d", key, v, i)
		}
	}
}

// TestTTLByType verifies that different data types can be cached with
// different block-based TTLs, and each expires according to its own TTL.
func TestTTLByType(t *testing.T) {
	c := New()
	defer c.Stop()

	type entry struct {
		key string
		ttl int
	}
	entries := []entry{
		{"block_headers:1", DefaultTTLBlockHeaders},
		{"transactions:1", DefaultTTLTransactions},
		{"balances:1", DefaultTTLBalances},
		{"storage:1", DefaultTTLStorage},
		{"code:1", DefaultTTLCode},
		{"logs:1", DefaultTTLLogs},
	}

	for _, e := range entries {
		if err := c.Set(e.key, e.key, e.ttl, 1); err != nil {
			t.Fatal(err)
		}
	}

	// An entry expires when currentBlock > blockNumber + ttl. With
	// blockNumber=1, an entry with ttl=10 expires when currentBlock > 11.
	for _, checkBlock := range []uint64{2, 11, 12} {
		c.SetCurrentBlock(checkBlock)
		for _, e := range entries {
			expired := checkBlock > 1+uint64(e.ttl)
			_, found, _ := c.Get(e.key)
			if found == expired {
				t.Fatalf("block=%d key=%q (ttl=%d): found=%v, want expired=%v",
					checkBlock, e.key, e.ttl, found, expired)
			}
		}
	}
}


