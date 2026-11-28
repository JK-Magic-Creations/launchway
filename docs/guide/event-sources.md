# Event sources

An event source is an address other systems call to start a Flight (run). Use one when a system that is not a Git host
(a release tool, a ticket system, a monitoring alert, another team's service) should start a pipeline, with values
taken from what it sends. Unlike a [webhook trigger](triggers.md#webhooks), which a pipeline file declares and the
server's configuration secures, an event source is made in Launchway, keeps its own sealed signing secret, can check
the body against a schema, and can filter, deduplicate and hold calls back. Every call is an [event](events.md).

## Make one

In the web interface, **Activity, Event sources** lists the sources of a Repository with their kind, health and last event, and makes or changes one. The form for a broker, stream, bucket or calendar kind is drawn from the server's own list of settings (`launchway event-sources kinds`); only an administrator may choose those kinds, as the server enforces. **Activity, Events** says why an event did or did not start a Flight.

```sh
launchway event-sources create payments --name deploy-request \
  --map version=body.release.version \
  --map environment='default(body.env, "dev")' \
  --filter 'body.action == "released"' \
  --dedupe-key body.release.id \
  --schema-file release.schema.json
```

The answer shows the address (`/api/v1/projects/payments/sources/deploy-request`) and the **signing secret, once**.
The secret is sealed under the installation's root key, so a server with no root key refuses to make a source (409,
with how to make a key). Replace a secret with `launchway event-sources change payments deploy-request --rotate-secret`;
the old one stops working at once.

## Sign each call

Send the JSON body to the address with two headers:

```text
X-Launchway-Timestamp: 1763721600
X-Launchway-Signature: sha256=<hex HMAC-SHA256 of "<timestamp>.<body>" with the secret>
```

A call is accepted if its timestamp is within five minutes, and **once**: the same signature again is refused with
409 and recorded. A call that cannot prove itself, and a call to a source that does not exist or is off, get the same
`404`, so the address reveals nothing. A failed call counts towards the limit on failed attempts from its address.
The refused call is still an event, shown as not verified, so an attempt to guess a secret is visible.

## What happens to a call

1. **Limits.** Over the source's calls a minute (60 by default; per server), or larger than its body limit (64 KiB by
   default, at most 1 MiB): refused, recorded.
2. **Schema.** If the source has a JSON Schema, the body must match it; the problems are listed (refused, 422). A
   schema may not refer to another address: put what it needs inside it.
3. **Filter.** A CEL expression that must be true. `body.action == "released"`: anything else is recorded as
   *filtered*, with the filter in the reason, and starts nothing.
4. **Mapping.** One expr expression for each input. The values are checked exactly like a person's, against the
   pipeline's inputs at the source's `ref` (the default branch if none); a value that does not fit is an error that
   says which input.
5. **Dedupe key.** An expr expression; a second call with the same key within a week is *duplicate*, and its reason names
   the first event. A call that could not start a run does not use up its key.
6. **Window.** With `--debounce N` the Flight starts once N seconds pass with no new call, using the newest; with
   `--batch N` it starts N seconds after the first call, using the newest. The calls folded in say so.
7. **Start.** A run with event `webhook`, the source's name as its webhook and `source:<name>` as its actor, subject
   to the pipeline's lane and the installation's limits like any Flight.

Every step ends in a decision with its reason on the [Events](events.md) page.

## Expressions

Two languages, and the field decides which (the [expressions reference](../reference/expressions.md) has the
helpers, the limits and the same task written in each):

- The **filter** decides, so it is [CEL](https://cel.dev): `body.action == "released"`,
  `begins(at(body, "ref"), "refs/tags/")`.
- The **mapping** and the **dedupe key** produce values, so they are [expr](https://expr-lang.org):
  `at(body, "release.version")`, `upper(body.env) + "-" + text(body.n)`.

Both see `body` (the JSON), `headers` (the call's headers, without any that carry a credential) and `source` (its
name). Neither can call out, loop or read anything else, and the work, the time and the size are limited. A field
that is missing is `null`, not an error, when you read it with `at(body, "a.b")`, so a filter on a field that some
senders leave out is simply false. A filter must give true or false; anything else is an error that the event says.
An expression that cannot be read, or is in the wrong language for its field, is refused when the source is saved.

## Try it first

```sh
launchway event-sources test payments deploy-request --body sample.json
```

shows whether the body would be accepted, the inputs the run would get, and the dedupe key, and records and starts
nothing. The page for the Repository in the web interface has the same button.

## Safety

- The secret is never shown again, never in a list, a log, an event or the audit log (`event_source.*`).
- The body is kept in the event with credential-looking values removed, cut at 16 KiB. Do not send secrets on
  purpose.
- A source can start only what a person who may operate the Repository could start, and only the pipeline at its `ref`.
- Delete a source and calls to its address are answered not found at once; its events stay.

## Feed a source from a broker, a stream, a bucket or the clock

A source does not have to wait for a call. An **adapter** connects out from the server to somewhere that holds messages
and offers each one to the source, which judges it exactly as it judges a call: schema, filter, dedupe key, mapping,
window, then the trigger. Nothing listens for an adapter, so it needs no open port; it only needs to reach the address
you give it. Making such a source is for administrators, because the server opens the connection.

```sh
launchway event-sources kinds                    # every kind, with its settings
launchway event-sources create payments --name orders --kind sqs \
  --setting queue_url=https://sqs.us-east-1.amazonaws.com/123456789012/orders --setting region=us-east-1 \
  --secret access_key=AKIA... --secret secret_key=... \
  --map order='body.id' --filter 'body.status == "paid"'
```

| Kind | What feeds the source | Notes |
| --- | --- | --- |
| `webhook` | A signed call to the source's address | The default; described above |
| `cron` | Times from a cron expression, or the opening and closing of a window | `mode=window` offers `window.open` and `window.close`; the message ID is the time, so two servers agree |
| `sqs` | A cloud message service with the SQS API (the AWS service or a compatible one) | Deleted after delivery; hidden meanwhile by the visibility timeout |
| `s3` | New objects in an S3-compatible bucket, found by listing | The message is the object's bucket, key, ETag and size |
| `mqtt` | An MQTT 3.1.1 topic filter, QoS 1, persistent session | Acknowledged to the broker only after delivery |
| `nats` | A NATS JetStream stream through a durable pull consumer | |
| `kafka` | A Kafka topic as a member of a consumer group | Offsets are committed only after delivery |
| `amqp` | A message broker of the AMQP 0-9-1 family such as RabbitMQ | |
| `redis-stream` | A Redis stream as a member of a consumer group | |

Adapters connect only where the server's egress control allows: a public address is allowed, an internal one (the
network around the server, the cloud's metadata address) only if `forge.adapter_allow` lists it, and the check is made
again at the moment of each connection. Credentials are never sent without TLS unless the source says
`--setting allow_insecure=true`. A refusal by the service is shown as its status code only, never its words. On a hosted
installation no adapter runs on the server and making one is refused: a customer's systems are reached from a
Site agent.

Credentials are given as `--secret`; they are sealed under the root key, never shown again and never in a list, a log or
an event. Settings are shown. The body of a message that is not JSON arrives as `{"text": "..."}`; its origin's own
fields (topic, subject, key, routing key) are in `headers`, together with `adapter` and `message_id`.

### What is guaranteed

Delivery is **at least once**. A message is acknowledged to its origin only after the event model has recorded its
decision; if the server stops or the decision cannot be recorded, the origin offers the message again. The adapter
remembers each message's ID for the same time as a dedupe key, so an offered-again message that was already judged is
counted as a duplicate and not run twice. **Back-pressure** is the source's rate limit: over it, the rest of a batch
stays at the origin and the poll size halves until the source catches up. A connection that fails is opened again with
a growing wait, and the source's last error and counts (received, delivered, duplicates, failed, last message) are in
`launchway event-sources list` and in the list tool and API. A message that cannot be delivered ends the batch: what came before it is acknowledged, it and the rest are given back,
and the connection is opened again, so an origin that acknowledges by position (Kafka) never skips a message. After
five failed tries a message is given up on: it is recorded in the event log with the reason and acknowledged, so one bad
message cannot hold a source. MQTT has no message ID, so a redelivered message can repeat; write a dedupe key over the
body if repeats matter. An S3 source lists at most every 30 seconds. Order is whatever the origin keeps (marked in the kind's
description); no global order is promised.

Adapters run in the server process today and connect outward only. A site agent that hosts them near what they read is
the intended home, and the loop that runs an adapter needs nothing from the server but the function that delivers a message.

### Add an adapter

An adapter is a Go type with two methods, `Schema` (its kind, summary and settings, each marked required or secret) and
`Open` (connect, and return a consumer), registered with `eventsrc.Register` in `internal/eventsrc`. The consumer polls
for up to a batch of messages, acknowledges the ones delivered, reports its health and closes. Give each message a
stable `ID` (an offset, a key and version, a message ID) and a `Token` for acknowledging it. An adapter that needs a
client library goes in `internal/eventsrc/brokers`, which the server imports for its effect: delete that import to build
without every library there. Only libraries under the allowed licenses (`make license-check`) may be added. Test an
adapter against a fake of its service in process; a test against a real service is written, skipped without the
environment variable that names one (see `brokers_test.go`).
