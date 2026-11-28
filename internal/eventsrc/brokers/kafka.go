package brokers

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kgo"
	"github.com/twmb/franz-go/pkg/sasl/plain"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func init() { eventsrc.Register(kafkaAdapter{}) }

type kafkaAdapter struct{}

func (kafkaAdapter) Schema() eventsrc.Schema {
	return eventsrc.Schema{Kind: "kafka", Summary: "A Kafka topic, read as a member of a consumer group", Ordered: true,
		Fields: []eventsrc.Field{
			{Name: "brokers", Help: "comma-separated host:port of the brokers", Required: true},
			{Name: "topic", Help: "the topic to read", Required: true},
			{Name: "group", Help: "the consumer group: Kafka keeps the committed offsets under it", Required: true},
			{Name: "tls", Help: "true to connect with TLS", Default: "false"},
			{Name: "username", Help: "SASL PLAIN user name", Secret: true},
			{Name: "password", Help: "SASL PLAIN password", Secret: true},
		}}
}

type kafkaConsumer struct {
	cl   *kgo.Client
	mu   sync.Mutex
	held map[string]*kgo.Record
}

func (kafkaAdapter) Open(ctx context.Context, cfg eventsrc.Config) (eventsrc.Consumer, error) {
	opts := []kgo.Opt{kgo.SeedBrokers(strings.Split(cfg.Settings["brokers"], ",")...), kgo.ConsumerGroup(cfg.Settings["group"]),
		kgo.ConsumeTopics(cfg.Settings["topic"]), kgo.DisableAutoCommit(), kgo.Dialer(dialer{}.DialContext), kgo.ClientID("launchway")}
	if cfg.Setting("tls", "false") == "true" {
		opts = append(opts, kgo.Dialer(func(ctx context.Context, network, addr string) (net.Conn, error) {
			raw, err := dialer{}.DialContext(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			host, _, _ := net.SplitHostPort(addr)
			t := tls.Client(raw, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
			if err := t.HandshakeContext(ctx); err != nil {
				raw.Close()
				return nil, err
			}
			return t, nil
		}))
	}
	if u := cfg.Secrets["username"]; u != "" {
		opts = append(opts, kgo.SASL(plain.Auth{User: u, Pass: cfg.Secrets["password"]}.AsMechanism()))
	}
	cl, err := kgo.NewClient(opts...)
	if err != nil {
		return nil, err
	}
	pctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := cl.Ping(pctx); err != nil {
		cl.Close()
		return nil, fmt.Errorf("no Kafka broker answered: %v", err)
	}
	return &kafkaConsumer{cl: cl, held: map[string]*kgo.Record{}}, nil
}

func (c *kafkaConsumer) Poll(ctx context.Context, max int) ([]eventsrc.Message, error) {
	pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	fs := c.cl.PollRecords(pctx, max)
	if fs.IsClientClosed() {
		return nil, fmt.Errorf("the client is closed")
	}
	var out []eventsrc.Message
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range fs.Errors() {
		if e.Err != context.DeadlineExceeded && e.Err != context.Canceled {
			return out, e.Err
		}
	}
	fs.EachRecord(func(r *kgo.Record) {
		id := fmt.Sprintf("%s/%d/%d", r.Topic, r.Partition, r.Offset)
		c.held[id] = r
		h := map[string]string{"topic": r.Topic, "partition": strconv.Itoa(int(r.Partition)), "offset": strconv.FormatInt(r.Offset, 10), "key": string(r.Key)}
		for _, rh := range r.Headers {
			h["header."+rh.Key] = string(rh.Value)
		}
		out = append(out, eventsrc.Message{ID: id, Token: id, Body: r.Value, At: r.Timestamp, Headers: h})
	})
	return out, nil
}

func (c *kafkaConsumer) Ack(ctx context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	var recs []*kgo.Record
	for _, m := range msgs {
		if r := c.held[m.Token]; r != nil {
			recs = append(recs, r)
			delete(c.held, m.Token)
		}
	}
	c.mu.Unlock()
	return c.cl.CommitRecords(ctx, recs...)
}

// Nack gives the records back: they are forgotten here, and the connection that is reopened resumes from the last
// commit, which is the offset after the last record that was delivered.
func (c *kafkaConsumer) Nack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		delete(c.held, m.Token)
	}
	return nil
}

func (c *kafkaConsumer) Health(ctx context.Context) error { return c.cl.Ping(ctx) }
func (c *kafkaConsumer) Close() error {
	c.mu.Lock()
	c.held = map[string]*kgo.Record{}
	c.mu.Unlock()
	c.cl.Close()
	return nil
}
