package brokers

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func init() { eventsrc.Register(natsAdapter{}) }

type natsAdapter struct{}

func (natsAdapter) Schema() eventsrc.Schema {
	return eventsrc.Schema{Kind: "nats", Summary: "A NATS JetStream stream, read by a durable pull consumer", Ordered: true,
		Fields: []eventsrc.Field{
			{Name: "url", Help: "the server's address, such as nats://nats.example.com:4222", Required: true},
			{Name: "subject", Help: "the subject (or filter) to read", Required: true},
			{Name: "durable", Help: "the durable consumer's name: JetStream keeps what was not acknowledged under it", Required: true},
			{Name: "stream", Help: "the stream's name; found from the subject when empty"},
			{Name: "token", Help: "an authentication token", Secret: true},
			{Name: "username", Help: "user name", Secret: true},
			{Name: "password", Help: "password", Secret: true},
		}}
}

type natsConsumer struct {
	nc   *nats.Conn
	sub  *nats.Subscription
	mu   sync.Mutex
	held map[string]*nats.Msg
}

func (natsAdapter) Open(ctx context.Context, cfg eventsrc.Config) (eventsrc.Consumer, error) {
	opts := []nats.Option{nats.Name("launchway"), nats.Timeout(15 * time.Second), nats.SetCustomDialer(dialer{})}
	if t := cfg.Secrets["token"]; t != "" {
		opts = append(opts, nats.Token(t))
	} else if u := cfg.Secrets["username"]; u != "" {
		opts = append(opts, nats.UserInfo(u, cfg.Secrets["password"]))
	}
	nc, err := nats.Connect(cfg.Settings["url"], opts...)
	if err != nil {
		return nil, err
	}
	js, err := nc.JetStream()
	if err != nil {
		nc.Close()
		return nil, err
	}
	sopts := []nats.SubOpt{nats.ManualAck()}
	if s := cfg.Settings["stream"]; s != "" {
		sopts = append(sopts, nats.BindStream(s))
	}
	sub, err := js.PullSubscribe(cfg.Settings["subject"], cfg.Settings["durable"], sopts...)
	if err != nil {
		nc.Close()
		return nil, err
	}
	return &natsConsumer{nc: nc, sub: sub, held: map[string]*nats.Msg{}}, nil
}

func (c *natsConsumer) Poll(ctx context.Context, max int) ([]eventsrc.Message, error) {
	ms, err := c.sub.Fetch(max, nats.MaxWait(2*time.Second), nats.Context(ctx))
	if err != nil {
		if err == nats.ErrTimeout || ctx.Err() != nil {
			return nil, nil
		}
		return nil, err
	}
	out := make([]eventsrc.Message, 0, len(ms))
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range ms {
		md, err := m.Metadata()
		if err != nil {
			continue
		}
		id := fmt.Sprintf("%s/%d", md.Stream, md.Sequence.Stream)
		c.held[id] = m
		h := map[string]string{"subject": m.Subject, "stream": md.Stream, "sequence": strconv.FormatUint(md.Sequence.Stream, 10)}
		out = append(out, eventsrc.Message{ID: id, Token: id, Body: m.Data, At: md.Timestamp, Headers: h})
	}
	return out, nil
}

func (c *natsConsumer) Ack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		if nm := c.held[m.Token]; nm != nil {
			if err := nm.Ack(); err != nil {
				return err
			}
			delete(c.held, m.Token)
		}
	}
	return nil
}

// Nack asks JetStream to deliver the messages again at once.
func (c *natsConsumer) Nack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		if nm := c.held[m.Token]; nm != nil {
			_ = nm.Nak()
			delete(c.held, m.Token)
		}
	}
	return nil
}

func (c *natsConsumer) Health(context.Context) error {
	if !c.nc.IsConnected() {
		return fmt.Errorf("not connected to the NATS server")
	}
	return nil
}

func (c *natsConsumer) Close() error { c.nc.Close(); return nil }
