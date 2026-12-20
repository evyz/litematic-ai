package cache

import (
	"context"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// PresenceTTL removes people whose server has crashed. Live ones are written again before it ends.
const PresenceTTL = 30 * time.Second

const (
	channelPrefix = "project:"
	channelSuffix = ":presence"
)

func onlineKey(mapID string) string { return "project:" + mapID + ":online" }

// Appear saves where a connection is and tells everyone, on other servers too.
func (c *Cache) Appear(ctx context.Context, mapID, connection string, data []byte) error {
	_, err := c.client.Pipelined(ctx, func(p redis.Pipeliner) error {
		p.HSetEXWithArgs(ctx, onlineKey(mapID), &redis.HSetEXOptions{
			ExpirationType: redis.HSetEXExpirationEX, ExpirationVal: int64(PresenceTTL / time.Second),
		}, connection, string(data))
		p.Publish(ctx, channelPrefix+mapID+channelSuffix, data)
		return nil
	})
	return err
}

func (c *Cache) Disappear(ctx context.Context, mapID, connection string, data []byte) error {
	_, err := c.client.Pipelined(ctx, func(p redis.Pipeliner) error {
		p.HDel(ctx, onlineKey(mapID), connection)
		p.Publish(ctx, channelPrefix+mapID+channelSuffix, data)
		return nil
	})
	return err
}

// Online returns the last data of every connection to a project.
func (c *Cache) Online(ctx context.Context, mapID string) (map[string]string, error) {
	return c.client.HGetAll(ctx, onlineKey(mapID)).Result()
}

// WatchPresence passes on news about all projects until ctx is done. It reconnects by itself.
func (c *Cache) WatchPresence(ctx context.Context, news func(mapID string, data []byte)) {
	subscription := c.client.PSubscribe(ctx, channelPrefix+"*"+channelSuffix)
	defer subscription.Close()
	messages := subscription.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case message, ok := <-messages:
			if !ok {
				return
			}
			mapID := strings.TrimSuffix(strings.TrimPrefix(message.Channel, channelPrefix), channelSuffix)
			news(mapID, []byte(message.Payload))
		}
	}
}
