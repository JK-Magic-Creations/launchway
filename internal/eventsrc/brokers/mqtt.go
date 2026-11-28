package brokers

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"strconv"
	"sync"
	"time"

	paho "github.com/eclipse/paho.mqtt.golang"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func init() { eventsrc.Register(mqttAdapter{}) }

type mqttAdapter struct{}

func (mqttAdapter) Schema() eventsrc.Schema {
	return eventsrc.Schema{Kind: "mqtt", Summary: "Messages of an MQTT topic filter (QoS 1, persistent session, acknowledged after delivery)",
		Fields: []eventsrc.Field{
			{Name: "address", Help: "host:port of the broker", Required: true},
			{Name: "topic", Help: "the topic filter, such as plant/+/alarms", Required: true},
			{Name: "client_id", Help: "a stable client ID: the broker keeps the session, and what was not acknowledged, under it", Required: true},
			{Name: "tls", Help: "true to connect with TLS", Default: "false"},
			{Name: "ca_cert", Help: "PEM of the certificate authority that signed the broker's certificate; the system's when empty"},
			{Name: "username", Help: "user name", Secret: true},
			{Name: "password", Help: "password", Secret: true},
			{Name: "client_cert", Help: "PEM of a client certificate", Secret: true},
			{Name: "client_key", Help: "PEM of the client certificate's key", Secret: true},
		}}
}

// The client is the Eclipse Paho Go client, used with automatic acknowledgement turned off: a message's PUBACK is
// sent by Ack, after the message was delivered, and a persistent session (clean session off) makes the broker offer
// again what was not acknowledged when the connection is made again. MQTT has no message ID that is stable across
// publishes, so the adapter gives none: a redelivery may repeat a message, and a dedupe key written over the body is
// what drops repeats; a real repeat with an identical body is not dropped by guessing.

type mqttConsumer struct {
	cl   paho.Client
	in   chan paho.Message
	mu   sync.Mutex
	held map[string]paho.Message
	seq  int
}

func (mqttAdapter) Open(ctx context.Context, cfg eventsrc.Config) (eventsrc.Consumer, error) {
	scheme := "tcp"
	opts := paho.NewClientOptions().SetClientID(cfg.Settings["client_id"]).SetCleanSession(false).SetAutoAckDisabled(true).
		SetAutoReconnect(false).SetConnectTimeout(15 * time.Second).SetKeepAlive(30 * time.Second).SetOrderMatters(true).SetDialer(eventsrc.Dialer())
	if cfg.Setting("tls", "false") == "true" {
		scheme = "ssl"
		tc := &tls.Config{MinVersion: tls.VersionTLS12}
		if ca := cfg.Settings["ca_cert"]; ca != "" {
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM([]byte(ca)) {
				return nil, fmt.Errorf("ca_cert holds no certificate")
			}
			tc.RootCAs = pool
		}
		if cert := cfg.Secrets["client_cert"]; cert != "" {
			kp, err := tls.X509KeyPair([]byte(cert), []byte(cfg.Secrets["client_key"]))
			if err != nil {
				return nil, fmt.Errorf("the client certificate and key do not make a pair")
			}
			tc.Certificates = []tls.Certificate{kp}
		}
		opts.SetTLSConfig(tc)
	}
	opts.AddBroker(scheme + "://" + cfg.Settings["address"])
	if u := cfg.Secrets["username"]; u != "" {
		opts.SetUsername(u).SetPassword(cfg.Secrets["password"])
	}
	c := &mqttConsumer{in: make(chan paho.Message, 256), held: map[string]paho.Message{}}
	opts.SetDefaultPublishHandler(func(_ paho.Client, m paho.Message) { c.in <- m })
	c.cl = paho.NewClient(opts)
	t := c.cl.Connect()
	if !t.WaitTimeout(20*time.Second) || t.Error() != nil {
		err := t.Error()
		if err == nil {
			err = fmt.Errorf("the broker did not answer")
		}
		return nil, err
	}
	st := c.cl.Subscribe(cfg.Settings["topic"], 1, nil)
	if !st.WaitTimeout(15*time.Second) || st.Error() != nil {
		c.cl.Disconnect(100)
		return nil, fmt.Errorf("the broker refused the subscription")
	}
	return c, nil
}

func (c *mqttConsumer) Poll(ctx context.Context, max int) ([]eventsrc.Message, error) {
	var out []eventsrc.Message
	wait := time.After(time.Second)
	for len(out) < max {
		select {
		case m := <-c.in:
			c.mu.Lock()
			c.seq++
			tok := strconv.Itoa(c.seq)
			c.held[tok] = m
			c.mu.Unlock()
			out = append(out, eventsrc.Message{Token: tok, Body: m.Payload(), At: time.Now(),
				Headers: map[string]string{"topic": m.Topic(), "retained": strconv.FormatBool(m.Retained()), "duplicate": strconv.FormatBool(m.Duplicate())}})
			wait = time.After(20 * time.Millisecond)
		case <-wait:
			return out, c.err()
		case <-ctx.Done():
			return out, nil
		}
	}
	return out, nil
}

func (c *mqttConsumer) err() error {
	if !c.cl.IsConnectionOpen() {
		return fmt.Errorf("the connection to the broker is closed")
	}
	return nil
}

func (c *mqttConsumer) Ack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		if pm, ok := c.held[m.Token]; ok {
			pm.Ack()
			delete(c.held, m.Token)
		}
	}
	return nil
}

// Nack forgets the messages; the broker offers them again when the connection is made again, because they were not
// acknowledged and the session is kept.
func (c *mqttConsumer) Nack(_ context.Context, msgs []eventsrc.Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		delete(c.held, m.Token)
	}
	return nil
}

func (c *mqttConsumer) Health(context.Context) error { return c.err() }

func (c *mqttConsumer) Close() error {
	c.cl.Disconnect(250)
	return nil
}
