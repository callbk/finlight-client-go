package finlight

import "sync"

// DedupeCacheSize is the most eventIds a stream remembers to drop replayed
// frames (contract 3.3). It is the default of Config.DedupeCacheSize and its
// upper bound: a larger setting is capped to it with a warning.
const DedupeCacheSize = 10000

// eventIDCache is a bounded set of the eventIds of one stream. When it is full
// the id that was added first is forgotten (FIFO: a hit does not refresh the
// position). It belongs to one stream, outlives its reconnects and rotations
// and is never shared with another stream. A capacity of 0 or less turns it
// off: nothing is remembered and add always reports a new id. The mutex keeps
// it safe if more than one goroutine ever touches it.
type eventIDCache struct {
	mu       sync.Mutex
	capacity int
	ring     []string // insertion order, used as a ring once full
	next     int      // slot of the oldest id once the ring is full
	set      map[string]struct{}
}

func newEventIDCache(capacity int) *eventIDCache {
	if capacity < 0 {
		capacity = 0
	}
	return &eventIDCache{capacity: capacity, set: map[string]struct{}{}}
}

// add records id and reports whether it is new (true: deliver, false: drop).
func (c *eventIDCache) add(id string) bool {
	if c.capacity == 0 {
		return true
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.set[id]; ok {
		return false
	}
	if len(c.ring) < c.capacity {
		c.ring = append(c.ring, id)
	} else {
		delete(c.set, c.ring[c.next])
		c.ring[c.next] = id
		c.next = (c.next + 1) % c.capacity
	}
	c.set[id] = struct{}{}
	return true
}

func (c *eventIDCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.set)
}
