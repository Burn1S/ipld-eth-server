package eth

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/cerc-io/ipld-eth-server/v5/pkg/cache"
)

// newTestAPI builds a PublicEthAPI with a real cache and a nil backend. The nil
// backend is intentional: a cache hit must short-circuit before any backend
// access, so the tests below prove the cache integration works without
// touching the database.
func newTestAPI(t *testing.T, cacheCfg *CacheConfig) *PublicEthAPI {
	t.Helper()
	return &PublicEthAPI{
		B:        nil, // must not be touched on a cache hit
		cache:    cache.New(),
		cacheCfg: cacheCfg,
	}
}

func enabledCacheConfig() *CacheConfig {
	return &CacheConfig{
		Enabled: true,
		TTLBlocks: map[string]int{
			"block_headers": 100,
			"transactions":  50,
			"balances":      10,
			"storage":       10,
			"code":          1000,
			"logs":          20,
		},
	}
}

func TestCacheEnabled(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	assert.True(t, api.cacheEnabled())

	// Disabled when cache is nil.
	api.cache = nil
	assert.False(t, api.cacheEnabled())

	// Disabled when cacheCfg is nil.
	api2 := &PublicEthAPI{cache: cache.New()}
	defer api2.cache.Stop()
	assert.False(t, api2.cacheEnabled())

	// Disabled when Enabled=false.
	api3 := newTestAPI(t, &CacheConfig{Enabled: false, TTLBlocks: map[string]int{"code": 1000}})
	assert.False(t, api3.cacheEnabled())
}

func TestCacheTTL(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())

	assert.Equal(t, 100, api.cacheTTL("block_headers"))
	assert.Equal(t, 50, api.cacheTTL("transactions"))
	assert.Equal(t, 10, api.cacheTTL("balances"))
	assert.Equal(t, 10, api.cacheTTL("storage"))
	assert.Equal(t, 1000, api.cacheTTL("code"))
	assert.Equal(t, 20, api.cacheTTL("logs"))
	// Unknown type returns 0.
	assert.Equal(t, 0, api.cacheTTL("unknown"))

	// Nil cacheCfg returns 0.
	api2 := &PublicEthAPI{cache: cache.New()}
	defer api2.cache.Stop()
	assert.Equal(t, 0, api2.cacheTTL("code"))
}

func TestBlockNumberOrHash(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())

	// Concrete block number.
	bn, ok := api.blockNumberOrHash(rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(42)))
	assert.True(t, ok)
	assert.Equal(t, uint64(42), bn)

	// Tagged numbers return false.
	_, ok = api.blockNumberOrHash(rpc.BlockNumberOrHashWithNumber(rpc.LatestBlockNumber))
	assert.False(t, ok)
	_, ok = api.blockNumberOrHash(rpc.BlockNumberOrHashWithNumber(rpc.EarliestBlockNumber))
	assert.False(t, ok)
	_, ok = api.blockNumberOrHash(rpc.BlockNumberOrHashWithNumber(rpc.PendingBlockNumber))
	assert.False(t, ok)

	// Hash-based returns false (no stable number).
	_, ok = api.blockNumberOrHash(rpc.BlockNumberOrHashWithHash(common.HexToHash("0x1234"), false))
	assert.False(t, ok)
}

func TestInvalidateCacheUpTo(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	// Populate the cache with entries at various block numbers.
	require.NoError(t, api.cache.Set("block:number:10", "a", 100, 10))
	require.NoError(t, api.cache.Set("block:number:20", "b", 100, 20))
	require.NoError(t, api.cache.Set("block:number:30", "c", 100, 30))

	// Invalidate up to block 20.
	api.invalidateCacheUpTo(20)

	_, found, _ := api.cache.Get("block:number:10")
	assert.False(t, found, "block 10 should be invalidated")
	_, found, _ = api.cache.Get("block:number:20")
	assert.False(t, found, "block 20 should be invalidated")
	_, found, _ = api.cache.Get("block:number:30")
	assert.True(t, found, "block 30 should remain")

	// The current block was advanced.
	assert.Equal(t, uint64(20), api.cache.CurrentBlock())

	// Disabled cache: invalidateCacheUpTo is a no-op.
	apiDisabled := &PublicEthAPI{cache: nil, cacheCfg: nil}
	apiDisabled.invalidateCacheUpTo(999)
}

func TestGetBlockByNumberCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	expected := map[string]interface{}{"number": "0x2a", "hash": "0xabc"}
	require.NoError(t, api.cache.Set("block:number:42", expected, api.cacheTTL("block_headers"), 42))

	res, err := api.GetBlockByNumber(context.Background(), rpc.BlockNumber(42), false)
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}

func TestGetBlockByHashCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	hash := common.HexToHash("0xabcdef")
	expected := map[string]interface{}{"hash": "0xabcdef"}
	require.NoError(t, api.cache.Set("block:hash:"+hash.Hex(), expected, api.cacheTTL("block_headers"), 0))

	res, err := api.GetBlockByHash(context.Background(), hash, false)
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}

func TestGetHeaderByNumberCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	expected := map[string]interface{}{"number": "0x2a"}
	require.NoError(t, api.cache.Set("header:number:42", expected, api.cacheTTL("block_headers"), 42))

	res, err := api.GetHeaderByNumber(context.Background(), rpc.BlockNumber(42))
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}

func TestGetHeaderByHashCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	hash := common.HexToHash("0xbeef")
	expected := map[string]interface{}{"hash": "0xbeef"}
	require.NoError(t, api.cache.Set("header:hash:"+hash.Hex(), expected, api.cacheTTL("block_headers"), 0))

	res := api.GetHeaderByHash(context.Background(), hash)
	assert.Equal(t, expected, res)
}

func TestGetBalanceCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	addr := common.HexToAddress("0x1234")
	block := rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(5))
	expected := (*hexutil.Big)(new(big.Int).SetUint64(12345))
	require.NoError(t, api.cache.Set("balance:"+addr.Hex()+":"+block.String(), expected, api.cacheTTL("balances"), 5))

	res, err := api.GetBalance(context.Background(), addr, block)
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}

func TestGetCodeCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	addr := common.HexToAddress("0x5678")
	block := rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(5))
	expected := hexutil.Bytes{0x60, 0x60}
	require.NoError(t, api.cache.Set("code:"+addr.Hex()+":"+block.String(), expected, api.cacheTTL("code"), 5))

	res, err := api.GetCode(context.Background(), addr, block)
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}

func TestGetStorageAtCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	addr := common.HexToAddress("0x9abc")
	key := "0x01"
	block := rpc.BlockNumberOrHashWithNumber(rpc.BlockNumber(7))
	expected := hexutil.Bytes{0x01, 0x02, 0x03}
	require.NoError(t, api.cache.Set("storage:"+addr.Hex()+":"+key+":"+block.String(), expected, api.cacheTTL("storage"), 7))

	res, err := api.GetStorageAt(context.Background(), addr, key, block)
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}

func TestGetTransactionByHashCacheHit(t *testing.T) {
	api := newTestAPI(t, enabledCacheConfig())
	defer api.cache.Stop()

	hash := common.HexToHash("0xdead")
	expected := &RPCTransaction{Hash: hash}
	require.NoError(t, api.cache.Set("tx:"+hash.Hex(), expected, api.cacheTTL("transactions"), 0))

	res, err := api.GetTransactionByHash(context.Background(), hash)
	require.NoError(t, err)
	assert.Equal(t, expected, res)
}
