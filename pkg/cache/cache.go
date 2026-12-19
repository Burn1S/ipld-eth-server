// VulcanizeDB
// Copyright © 2026 Vulcanize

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

// Package cache provides a thread-safe LRU cache with per-entry TTL measured
// in blocks.
//
// The cache is designed to hold immutable Ethereum chain data (headers,
// transactions, balances, storage, code and logs). Entries are keyed by a
// "type:value" string (for example "block:number:12345"). Each entry records
// the block number at which it was written, and expires once the chain has
// advanced by its block-based TTL. Entries are also evicted on LRU order when
// the cache exceeds its maximum size.
package cache

import (
	"container/list"
	"errors"
	"sync"
	"time"

	"github.com/cerc-io/ipld-eth-server/v5/pkg/prom"
)

// Default TTLs (in blocks) for the various data types stored in the cache.
const (
	DefaultTTLBlockHeaders  = 100
	DefaultTTLTransactions  = 50
	DefaultTTLBalances      = 10
	DefaultTTLStorage       = 10
	DefaultTTLCode          = 1000
	DefaultTTLLogs          = 20
	defaultSweepInterval    = 30 * time.Second
	defaultMaxSize          = 10000
	defaultCleanupBatchSize = 256
)

// cacheItem is a single entry stored in the LRU list.
type cacheItem struct {
	key         string
	value       interface{}
	// blockNumber is the chain height at which the entry was written.
	blockNumber uint64
	// ttl is the entry's time-to-live measured in blocks.
	ttl int
	listElem *list.Element
}

// CacheStats is a snapshot of the cache's runtime counters.
type CacheStats struct {
	// Hits is the total number of successful Get lookups.
	Hits uint64
	// Misses is the total number of unsuccessful Get lookups.
	Misses uint64
	// Evictions is the total number of entries removed because the cache
	// reached its maximum size (LRU eviction).
	Evictions uint64
	// Expired is the total number of entries removed because their block
	// TTL elapsed.
	Expired uint64
	// Size is the current number of entries in the cache.
	Size int
}

// Option configures a Cache.
type Option func(*Cache)

// WithMaxSize sets the maximum number of entries the cache may hold before
// LRU eviction kicks in. A value <= 0 keeps the default.
func WithMaxSize(maxSize int) Option {
	return func(c *Cache) {
		if maxSize > 0 {
			c.maxSize = maxSize
		}
	}
}

// WithSweepInterval sets the interval of the background expired-entry sweep.
// A value <= 0 keeps the default.
func WithSweepInterval(interval time.Duration) Option {
	return func(c *Cache) {
		if interval > 0 {
			c.sweepInterval = interval
		}
	}
}

// Cache is a thread-safe LRU cache with per-entry block-based TTL.
//
// It is safe for concurrent use by multiple goroutines. Use New to construct
// one and Stop to shut down its background goroutine.
type Cache struct {
	mu            sync.RWMutex
	items         map[string]*cacheItem
	lru           *list.List // front = most recently used, back = least recently used
	maxSize       int
	sweepInterval time.Duration

	// currentBlock is the latest chain height known to the cache. It is used
	// to evaluate block-based expiry of entries.
	currentBlock uint64

	hits      uint64
	misses    uint64
	evictions uint64
	expired   uint64

	stopCh   chan struct{}
	doneCh   chan struct{}
	stopOnce sync.Once
}

// New creates a cache and starts its background sweep goroutine.
func New(opts ...Option) *Cache {
	c := &Cache{
		items:         make(map[string]*cacheItem),
		lru:           list.New(),
		maxSize:       defaultMaxSize,
		sweepInterval: defaultSweepInterval,
		stopCh:        make(chan struct{}),
		doneCh:        make(chan struct{}),
	}
	for _, opt := range opts {
		opt(c)
	}
	go c.sweepLoop()
	return c
}

// SetCurrentBlock updates the cache's notion of the current chain height.
//
// Entries whose block TTL has already elapsed relative to this height become
// eligible for expiry on the next Get or background sweep. This is useful when
// the cache is populated at a height lower than the live chain head.
func (c *Cache) SetCurrentBlock(blockNumber uint64) {
	c.mu.Lock()
	if blockNumber > c.currentBlock {
		c.currentBlock = blockNumber
	}
	c.mu.Unlock()
}

// Get returns the value associated with key and whether it was found.
//
// A successful lookup refreshes the entry's LRU recency. An entry is
// considered expired when the current block number has advanced by more than
// its block TTL past the block at which it was written; expired entries are
// removed and reported as a miss.
func (c *Cache) Get(key string) (interface{}, bool, error) {
	start := time.Now()
	defer func() { prom.ObserveCacheDuration(time.Since(start)) }()

	if key == "" {
		return nil, false, errors.New("cache: empty key")
	}

	c.mu.Lock()
	item, ok := c.items[key]
	if !ok {
		c.misses++
		prom.RecordCacheMiss()
		c.mu.Unlock()
		return nil, false, nil
	}
	if c.isExpiredLocked(item) {
		c.removeItem(item, true)
		c.misses++
		prom.RecordCacheMiss()
		c.mu.Unlock()
		return nil, false, nil
	}
	c.lru.MoveToFront(item.listElem)
	c.hits++
	prom.RecordCacheHit()
	value := item.value
	c.mu.Unlock()
	return value, true, nil
}

// Set stores value under key with the given block-based TTL.
//
// ttl is measured in blocks, not wall-clock time: the entry expires once the
// current block number exceeds blockNumber+ttl. blockNumber is the chain
// height at which value was produced.
//
// If key already exists its value, TTL and block number are updated and it is
// moved to the front of the LRU list. A ttl <= 0 is treated as an error to
// avoid storing immediately-expired entries.
func (c *Cache) Set(key string, value interface{}, ttl int, blockNumber uint64) error {
	start := time.Now()
	defer func() { prom.ObserveCacheDuration(time.Since(start)) }()

	if key == "" {
		return errors.New("cache: empty key")
	}
	if ttl <= 0 {
		return errors.New("cache: ttl must be positive")
	}

	c.mu.Lock()
	if item, ok := c.items[key]; ok {
		item.value = value
		item.ttl = ttl
		item.blockNumber = blockNumber
		c.lru.MoveToFront(item.listElem)
		c.mu.Unlock()
		return nil
	}

	item := &cacheItem{
		key:         key,
		value:       value,
		ttl:         ttl,
		blockNumber: blockNumber,
	}
	item.listElem = c.lru.PushFront(item)
	c.items[key] = item

	if c.lru.Len() > c.maxSize {
		c.evictLRU()
	}
	c.mu.Unlock()
	return nil
}

// InvalidateUpTo removes all entries whose key contains a block number equal
// to or lower than blockNumber.
//
// Block numbers are embedded in keys following the convention
// "block:number:<n>" (or otherwise end with ":<n>"). Entries whose key does
// not embed a trailing numeric block number are left untouched.
func (c *Cache) InvalidateUpTo(blockNumber uint64) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key, item := range c.items {
		if blockNum, ok := parseTrailingBlockNumber(key); ok && blockNum <= blockNumber {
			c.removeItem(item, false)
		}
	}
	return nil
}

// Clear removes all entries from the cache.
func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()

	c.lru.Init()
	for key := range c.items {
		delete(c.items, key)
	}
}

// Stats returns a snapshot of the cache's runtime counters.
func (c *Cache) Stats() CacheStats {
	c.mu.RLock()
	defer c.mu.RUnlock()

	prom.UpdateCacheEntries(int64(len(c.items)))

	return CacheStats{
		Hits:      c.hits,
		Misses:    c.misses,
		Evictions: c.evictions,
		Expired:   c.expired,
		Size:      len(c.items),
	}
}

// Len returns the current number of entries in the cache.
func (c *Cache) Len() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.items)
}

// CurrentBlock returns the current chain height known to the cache.
func (c *Cache) CurrentBlock() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.currentBlock
}

// Stop terminates the background sweep goroutine. It is safe to call multiple
// times. The cache must not be used after Stop.
func (c *Cache) Stop() {
	c.stopOnce.Do(func() {
		close(c.stopCh)
		<-c.doneCh
	})
}

// sweepLoop periodically removes expired entries until Stop is called.
func (c *Cache) sweepLoop() {
	ticker := time.NewTicker(c.sweepInterval)
	defer ticker.Stop()
	defer close(c.doneCh)

	for {
		select {
		case <-c.stopCh:
			return
		case <-ticker.C:
			c.sweepExpired()
		}
	}
}

// sweepExpired removes expired entries. It is bounded so a single sweep does
// not stall the cache for too long under a large number of expired entries.
func (c *Cache) sweepExpired() {
	c.mu.Lock()
	defer c.mu.Unlock()

	removed := 0
	for _, item := range c.items {
		if c.isExpiredLocked(item) {
			c.removeItem(item, true)
			removed++
			if removed >= defaultCleanupBatchSize {
				break
			}
		}
	}
}

// isExpiredLocked reports whether item has expired relative to the cache's
// current block height. The caller must hold c.mu (read or write lock).
func (c *Cache) isExpiredLocked(item *cacheItem) bool {
	return c.currentBlock > item.blockNumber+uint64(item.ttl)
}

// removeItem removes item from the cache. The caller must hold c.mu (write
// lock). If expired is true the entry is counted against the Expired counter.
func (c *Cache) removeItem(item *cacheItem, expired bool) {
	if item.listElem != nil {
		c.lru.Remove(item.listElem)
	}
	delete(c.items, item.key)
	if expired {
		c.expired++
	}
}

// evictLRU removes the least-recently-used entry. The caller must hold c.mu.
func (c *Cache) evictLRU() {
	elem := c.lru.Back()
	if elem == nil {
		return
	}
	item := elem.Value.(*cacheItem)
	c.removeItem(item, false)
	c.evictions++
	prom.RecordCacheEviction()
}
