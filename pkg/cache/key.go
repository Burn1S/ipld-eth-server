package cache

import "strconv"

// parseTrailingBlockNumber extracts a block number embedded at the end of a
// cache key.
//
// The cache key convention is "type:value" where block-scoped entries embed
// the block number as a trailing numeric segment, for example:
//   - "block:number:12345"  -> 12345
//   - "block:hash:<hash>:12345" -> 12345
//
// It returns (0, false) if the key does not end with a numeric segment.
func parseTrailingBlockNumber(key string) (uint64, bool) {
	if key == "" {
		return 0, false
	}

	// Find the start of the trailing segment.
	i := len(key) - 1
	for i >= 0 && key[i] != ':' {
		i--
	}
	// i now points at the last ':' or -1.
	segment := key[i+1:]
	if segment == "" {
		return 0, false
	}

	n, err := strconv.ParseUint(segment, 10, 64)
	if err != nil {
		return 0, false
	}
	return n, true
}
