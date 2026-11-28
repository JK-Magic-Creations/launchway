package brokers

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/eventsrc"
)

func TestEveryBrokerAdapterIsRegisteredAndValidatesItsConfig(t *testing.T) {
	good := map[string]eventsrc.Config{
		"nats":         {Settings: map[string]string{"url": "nats://x:4222", "subject": "a.b", "durable": "d"}},
		"kafka":        {Settings: map[string]string{"brokers": "x:9092", "topic": "t", "group": "g"}},
		"amqp":         {Settings: map[string]string{"queue": "q", "allow_insecure": "true"}, Secrets: map[string]string{"url": "amqp://u:p@x/"}},
		"redis-stream": {Settings: map[string]string{"address": "x:6379", "stream": "s", "group": "g"}},
	}
	for kind, cfg := range good {
		if _, ok := eventsrc.Lookup(kind); !ok {
			t.Errorf("%s is not registered", kind)
			continue
		}
		if err := eventsrc.Validate(kind, cfg); err != nil {
			t.Errorf("%s: %v", kind, err)
		}
		if err := eventsrc.Validate(kind, eventsrc.Config{}); err == nil {
			t.Errorf("%s: an empty configuration passed", kind)
		}
	}
}

func TestAMQPRefusesAnOutOfRangePrefetchBeforeConnecting(t *testing.T) {
	_, err := amqpAdapter{}.Open(context.Background(), eventsrc.Config{Settings: map[string]string{"queue": "q", "prefetch": "0"}, Secrets: map[string]string{"url": "amqp://x/"}})
	if err == nil {
		t.Fatal("accepted")
	}
}

// The live tests need a broker of each kind that the person running them provides; they are skipped otherwise.
// LAUNCHWAY_TEST_NATS, _KAFKA, _AMQP and _REDIS hold the address (a URL for NATS and AMQP, host:port for the others);
// the topic, queue, stream or subject is "launchway-test" and must exist and hold nothing else.
func TestLiveBrokers(t *testing.T) {
	cases := map[string]eventsrc.Config{}
	if v := os.Getenv("LAUNCHWAY_TEST_NATS"); v != "" {
		cases["nats"] = eventsrc.Config{Settings: map[string]string{"url": v, "subject": "launchway-test", "durable": "lw-live"}}
	}
	if v := os.Getenv("LAUNCHWAY_TEST_KAFKA"); v != "" {
		cases["kafka"] = eventsrc.Config{Settings: map[string]string{"brokers": v, "topic": "launchway-test", "group": "lw-live"}}
	}
	if v := os.Getenv("LAUNCHWAY_TEST_AMQP"); v != "" {
		cases["amqp"] = eventsrc.Config{Settings: map[string]string{"queue": "launchway-test"}, Secrets: map[string]string{"url": v}}
	}
	if v := os.Getenv("LAUNCHWAY_TEST_REDIS"); v != "" {
		cases["redis-stream"] = eventsrc.Config{Settings: map[string]string{"address": v, "stream": "launchway-test", "group": "lw-live"}}
	}
	if len(cases) == 0 {
		t.Skip("no broker given: set LAUNCHWAY_TEST_NATS, _KAFKA, _AMQP or _REDIS")
	}
	for kind, cfg := range cases {
		t.Run(kind, func(t *testing.T) {
			a, _ := eventsrc.Lookup(kind)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			c, err := a.Open(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			if err := c.Health(ctx); err != nil {
				t.Fatal(err)
			}
			ms, err := c.Poll(ctx, 5)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Ack(ctx, ms); err != nil {
				t.Fatal(err)
			}
		})
	}
}
