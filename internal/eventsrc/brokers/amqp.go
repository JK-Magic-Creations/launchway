package brokers

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func init() { eventsrc.Register(amqpAdapter{}) }

type amqpAdapter struct{}

func (amqpAdapter) Schema() eventsrc.Schema {
	return eventsrc.Schema{Kind: "amqp", Summary: "A queue of an AMQP 0-9-1 broker such as RabbitMQ", Ordered: true,
		Fields: []eventsrc.Field{
			{Name: "url", Help: "the broker's address with its user and password, such as amqps://user:pass@host:5671/vhost", Required: true, Secret: true},
			{Name: "queue", Help: "the queue to read; it must exist", Required: true},
			{Name: "prefetch", Help: "how many unacknowledged messages the broker may hold out at once", Default: "10"},
		}}
}

type amqpConsumer struct {
	conn *amqp.Connection
	ch   *amqp.Channel
	in   <-chan amqp.Delivery
	mu   sync.Mutex
	held map[string]amqp.Delivery
}

func (amqpAdapter) Open(_ context.Context, cfg eventsrc.Config) (eventsrc.Consumer, error) {
	pf, err := strconv.Atoi(cfg.Setting("prefetch", "10"))
	if err != nil || pf < 1 || pf > 1000 {
		return nil, fmt.Errorf("prefetch is 1 to 1000")
	}
	conn, err := amqp.DialConfig(cfg.Secrets["url"], amqp.Config{Dial: func(network, addr string) (net.Conn, error) {
		return dialer{}.Dial(network, addr)
	}, Heartbeat: 10 * time.Second})
	if err != nil {
		return nil, fmt.Errorf("the broker would not take the connection: %v", err)
	}
	ch, err := conn.Channel()
	if err == nil {
		err = ch.Qos(pf, 0, false)
	}
	var in <-chan amqp.Delivery
	if err == nil {
		in, err = ch.Consume(cfg.Settings["queue"], "launchway", false, false, false, false, nil)
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &amqpConsumer{conn: conn, ch: ch, in: in, held: map[string]amqp.Delivery{}}, nil
}

func (c *amqpConsumer) Poll(ctx context.Context, max int) ([]eventsrc.Message, error) {
	var out []eventsrc.Message
	wait := time.After(time.Second)
	for len(out) < max {
		select {
		case d, ok := <-c.in:
			if !ok {
				return out, fmt.Errorf("the broker closed the channel")
			}
			tok := strconv.FormatUint(d.DeliveryTag, 10)
			id := d.MessageId
			if id == "" {
				id = d.Exchange + "/" + d.RoutingKey + "#" + eventsrc.HexDigest(d.Body)
			}
			c.mu.Lock()
			c.held[tok] = d
			c.mu.Unlock()
			out = append(out, eventsrc.Message{ID: id, Token: tok, Body: d.Body, At: d.Timestamp,
				Headers: map[string]string{"exchange": d.Exchange, "routing_key": d.RoutingKey, "content_type": d.ContentType}})
			wait = time.After(20 * time.Millisecond)
		case <-wait:
			return out, nil
		case <-ctx.Done():
			return out, nil
		}
	}
	return out, nil
}

func (c *amqpConsumer) Ack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		if d, ok := c.held[m.Token]; ok {
			if err := d.Ack(false); err != nil {
				return err
			}
			delete(c.held, m.Token)
		}
	}
	return nil
}

// Nack returns the deliveries to their queue.
func (c *amqpConsumer) Nack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		if d, ok := c.held[m.Token]; ok {
			_ = d.Nack(false, true)
			delete(c.held, m.Token)
		}
	}
	return nil
}

func (c *amqpConsumer) Health(context.Context) error {
	if c.conn.IsClosed() {
		return fmt.Errorf("the connection to the broker is closed")
	}
	return nil
}

func (c *amqpConsumer) Close() error { return c.conn.Close() }
