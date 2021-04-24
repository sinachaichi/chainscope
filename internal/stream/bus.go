package stream

import (
	"context"

	"github.com/go-redis/redis/v7"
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
func (b *Bus) Ping(ctx context.Context) error { return b.rdb.WithContext(ctx).Ping().Err() }

// Publish sends msg to the channel of its topic.
func (b *Bus) Publish(ctx context.Context, topic Topic, msg []byte) error {
	return b.rdb.WithContext(ctx).Publish(channels[topic], msg).Err()
}

// Listen passes every message to fn until ctx ends. The client reconnects by itself.
func (b *Bus) Listen(ctx context.Context, fn func(Topic, []byte)) {
	sub := b.rdb.PSubscribe(channelPattern)
	defer sub.Close()
	topics := make(map[string]Topic, len(channels))
	for t, c := range channels {
		topics[c] = t
	}
	ch := sub.Channel()
	for {
		select {
		case <-ctx.Done():
			return
		case m, ok := <-ch:
			if !ok {
				return
			}
			if t, known := topics[m.Channel]; known {
				fn(t, []byte(m.Payload))
			}
		}
	}
}
