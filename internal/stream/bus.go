package stream

import (
	"context"

	"github.com/go-redis/redis/v8"
)

// Bus moves messages between processes over Redis.
type Bus struct{ rdb *redis.Client }

// OpenBus connects to Redis.
func OpenBus(url string) (*Bus, error) {
	opt, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	return &Bus{rdb: redis.NewClient(opt)}, nil
}

// Close releases the connections.
func (b *Bus) Close() error { return b.rdb.Close() }

// Ping checks the connection.
func (b *Bus) Ping(ctx context.Context) error { return b.rdb.Ping(ctx).Err() }

// Publish sends msg to the channel of its feed.
func (b *Bus) Publish(ctx context.Context, feed Feed, msg []byte) error {
	return b.rdb.Publish(ctx, channels[feed], msg).Err()
}

// Listen passes every message to fn until ctx ends. The client reconnects by itself.
func (b *Bus) Listen(ctx context.Context, fn func(Feed, []byte)) {
	names := make([]string, 0, len(channels))
	feeds := make(map[string]Feed, len(channels))
	for f, c := range channels {
		names, feeds[c] = append(names, c), f
	}
	sub := b.rdb.Subscribe(ctx, names...)
	defer sub.Close()
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-ch:
			if !ok {
				return
			}
			fn(feeds[m.Channel], []byte(m.Payload))
		}
	}
}
