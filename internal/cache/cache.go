package cache

import (
	"container/list"
	"sync"
	"time"
)

type Cache struct {
	mu    sync.Mutex
	max   int
	ttl   time.Duration
	items map[string]*list.Element
	order *list.List
}

type entry struct {
	key       string
	value     any
	expiresAt time.Time
}

// New creates a TTL LRU cache with a bounded number of entries.
func New(max int, ttl time.Duration) *Cache {
	return &Cache{max: max, ttl: ttl, items: make(map[string]*list.Element), order: list.New()}
}

func (c *Cache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.items[key]
	if !ok {
		return nil, false
	}
	item := element.Value.(entry)
	if time.Now().After(item.expiresAt) {
		delete(c.items, key)
		c.order.Remove(element)
		return nil, false
	}
	c.order.MoveToFront(element)
	return item.value, true
}

func (c *Cache) Set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.items[key]; ok {
		element.Value = entry{key: key, value: value, expiresAt: time.Now().Add(c.ttl)}
		c.order.MoveToFront(element)
		return
	}
	c.items[key] = c.order.PushFront(entry{key: key, value: value, expiresAt: time.Now().Add(c.ttl)})
	for len(c.items) > c.max {
		oldest := c.order.Back()
		if oldest == nil {
			break
		}
		// Evict the least recently used entry when the capacity is exceeded.
		item := oldest.Value.(entry)
		delete(c.items, item.key)
		c.order.Remove(oldest)
	}
}

func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = make(map[string]*list.Element)
	c.order.Init()
}
