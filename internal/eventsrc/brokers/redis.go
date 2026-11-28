package brokers

import (
	"context"
	"crypto/tls"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func init() { eventsrc.Register(redisAdapter{}) }

type redisAdapter struct{}

func (redisAdapter) Schema() eventsrc.Schema {
	return eventsrc.Schema{Kind: "redis-stream", Summary: "A Redis stream, read as a member of a consumer group", Ordered: true,
		Fields: []eventsrc.Field{
			{Name: "address", Help: "host:port of the server", Required: true},
			{Name: "stream", Help: "the stream's key", Required: true},
			{Name: "group", Help: "the consumer group; made if it does not exist, reading new entries only", Required: true},
			{Name: "consumer", Help: "this reader's name in the group", Default: "launchway"},
			{Name: "tls", Help: "true to connect with TLS", Default: "false"},
			{Name: "password", Help: "password", Secret: true},
		}}
}

type redisConsumer struct {
	rdb           *redis.Client
	stream, group string
	consumer      string
	pendingFirst  bool
}

func (redisAdapter) Open(ctx context.Context, cfg eventsrc.Config) (eventsrc.Consumer, error) {
	o := &redis.Options{Addr: cfg.Settings["address"], Password: cfg.Secrets["password"], DialTimeout: 15 * time.Second,
		Dialer: dialer{}.DialContext}
	if cfg.Setting("tls", "false") == "true" {
		host := cfg.Settings["address"]
		if i := strings.LastIndex(host, ":"); i > 0 {
			host = host[:i]
		}
		o.TLSConfig = &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	}
	rdb := redis.NewClient(o)
	c := &redisConsumer{rdb: rdb, stream: cfg.Settings["stream"], group: cfg.Settings["group"], consumer: cfg.Setting("consumer", "launchway"), pendingFirst: true}
	err := rdb.XGroupCreateMkStream(ctx, c.stream, c.group, "$").Err()
	if err != nil && !strings.HasPrefix(err.Error(), "BUSYGROUP") {
		rdb.Close()
		return nil, err
	}
	return c, nil
}

func (c *redisConsumer) Poll(ctx context.Context, max int) ([]eventsrc.Message, error) {
	// Entries delivered to this reader and never acknowledged come first ("0"), then new ones (">").
	id := ">"
	block := 2 * time.Second
	if c.pendingFirst {
		id, block = "0", -1
	}
	rs, err := c.rdb.XReadGroup(ctx, &redis.XReadGroupArgs{Group: c.group, Consumer: c.consumer, Streams: []string{c.stream, id}, Count: int64(max), Block: block}).Result()
	if err == redis.Nil || ctx.Err() != nil {
		err = nil
	}
	if err != nil {
		return nil, err
	}
	var out []eventsrc.Message
	for _, s := range rs {
		for _, e := range s.Messages {
			body := e.Values["body"]
			if body == nil {
				body = e.Values["data"]
			}
			bs := ""
			if body != nil {
				bs = fmt.Sprint(body)
			} else {
				bs = fmt.Sprint(e.Values)
			}
			h := map[string]string{"stream": c.stream, "entry": e.ID}
			for k, v := range e.Values {
				h["field."+k] = fmt.Sprint(v)
			}
			var at time.Time
			if ms, _, ok := strings.Cut(e.ID, "-"); ok {
				if n, err := strconv.ParseInt(ms, 10, 64); err == nil {
					at = time.UnixMilli(n)
				}
			}
			out = append(out, eventsrc.Message{ID: c.stream + "/" + e.ID, Token: e.ID, Body: []byte(bs), At: at, Headers: h})
		}
	}
	if c.pendingFirst && len(out) == 0 {
		c.pendingFirst = false
	}
	return out, nil
}

func (c *redisConsumer) Ack(ctx context.Context, msgs []eventsrc.Message) error {
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.Token
	}
	return c.rdb.XAck(ctx, c.stream, c.group, ids...).Err()
}

func (c *redisConsumer) Health(ctx context.Context) error { return c.rdb.Ping(ctx).Err() }
func (c *redisConsumer) Close() error                     { return c.rdb.Close() }
