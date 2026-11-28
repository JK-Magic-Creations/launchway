// Package brokers holds the event source adapters that use a client library: NATS (JetStream), Kafka, AMQP
// (RabbitMQ) and Redis streams. They live apart from the adapters that need none (internal/eventsrc) so that a build
// that does not want a library leaves this package out: the server's main package imports it for its effect, and
// removing that one import removes every library here. Each adapter acknowledges to its broker only when the
// runner says a message was delivered, which is the broker's own redelivery mechanism: an unacknowledged JetStream
// message is redelivered after its ack wait, an AMQP delivery returns to its queue when the channel closes, a Redis
// entry stays in the group's pending list, and a Kafka offset is not committed.
package brokers
