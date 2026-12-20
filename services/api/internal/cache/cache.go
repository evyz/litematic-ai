// Package cache keeps short-lived data in Redis. Nothing here is lost for good if Redis restarts.
package cache

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
)

type Cache struct{ client *redis.Client }

// Open does not connect yet: the API has to start without Redis too.
func Open(url string) (*Cache, error) {
	options, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	options.DialTimeout = time.Second
	options.MaxRetries = -1
	return &Cache{redis.NewClient(options)}, nil
}

// Allow counts an action and tells whether it still fits into the limit. The count starts again
// a window after its first action.
func (c *Cache) Allow(ctx context.Context, key string, limit int64, window time.Duration) (bool, error) {
	var count *redis.IntCmd
	_, err := c.client.TxPipelined(ctx, func(p redis.Pipeliner) error {
		p.SetNX(ctx, key, 0, window)
		count = p.Incr(ctx, key)
		return nil
	})
	if err != nil {
		return false, err
	}
	return count.Val() <= limit, nil
}
