package eventsrc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway/internal/awssig"
)

// A cloud queue that speaks the SQS API (the AWS service or a compatible one): messages are received with
// ReceiveMessage (long poll, the visibility timeout hides them from other consumers), and deleted with
// DeleteMessageBatch only after delivery, so a message that is not acknowledged reappears when its visibility
// timeout ends. The calls are the JSON protocol, signed with awssig; no SDK.

func init() { Register(sqsAdapter{}) }

type sqsAdapter struct{}

func (sqsAdapter) Schema() Schema {
	return Schema{Kind: "sqs", Summary: "A cloud queue with the SQS API: the AWS service or a compatible one",
		Fields: []Field{
			{Name: "queue_url", Help: "the queue's address", Required: true},
			{Name: "region", Help: "the region the queue is in", Default: "us-east-1"},
			{Name: "endpoint", Help: "the API address, for a compatible service; the AWS service's own when empty"},
			{Name: "visibility_seconds", Help: "how long a received message is hidden from others", Default: "60"},
			{Name: "access_key", Help: "access key ID", Required: true, Secret: true},
			{Name: "secret_key", Help: "secret access key", Required: true, Secret: true},
			{Name: "session_token", Help: "session token of temporary credentials", Secret: true},
		}}
}

type sqsConsumer struct {
	hc       *http.Client
	endpoint string
	queue    string
	vis      int
	signer   awssig.Signer
	now      func() time.Time
}

func (sqsAdapter) Open(_ context.Context, cfg Config) (Consumer, error) {
	region := cfg.Setting("region", "us-east-1")
	ep := cfg.Settings["endpoint"]
	if ep == "" {
		ep = "https://sqs." + region + ".amazonaws.com"
	}
	if u, err := url.Parse(ep); err != nil || u.Host == "" {
		return nil, fmt.Errorf("endpoint is not an address")
	}
	vis, err := strconv.Atoi(cfg.Setting("visibility_seconds", "60"))
	if err != nil || vis < 1 || vis > 43200 {
		return nil, fmt.Errorf("visibility_seconds is 1 to 43200")
	}
	return &sqsConsumer{hc: httpClient(), endpoint: ep, queue: cfg.Settings["queue_url"], vis: vis, now: time.Now,
		signer: awssig.Signer{Creds: awssig.Credentials{AccessKeyID: cfg.Secrets["access_key"], SecretAccessKey: cfg.Secrets["secret_key"], SessionToken: cfg.Secrets["session_token"]},
			Region: region, Service: "sqs"}}, nil
}

func (c *sqsConsumer) call(ctx context.Context, op string, in, out any) error {
	body, _ := json.Marshal(in)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-amz-json-1.0")
	req.Header.Set("X-Amz-Target", "AmazonSQS."+op)
	c.signer.Sign(req, awssig.HexSHA256(body), c.now())
	resp, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the service answered %d", resp.StatusCode) // never its words: they may hold what it is not meant to show
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (c *sqsConsumer) Poll(ctx context.Context, max int) ([]Message, error) {
	var out struct {
		Messages []struct {
			MessageId     string            `json:"MessageId"`
			ReceiptHandle string            `json:"ReceiptHandle"`
			Body          string            `json:"Body"`
			Attributes    map[string]string `json:"Attributes"`
		} `json:"Messages"`
	}
	err := c.call(ctx, "ReceiveMessage", map[string]any{"QueueUrl": c.queue, "MaxNumberOfMessages": min(max, 10), "WaitTimeSeconds": 2,
		"VisibilityTimeout": c.vis, "AttributeNames": []string{"SentTimestamp"}}, &out)
	if err != nil {
		return nil, err
	}
	var msgs []Message
	for _, m := range out.Messages {
		at := time.Time{}
		if ms, err := strconv.ParseInt(m.Attributes["SentTimestamp"], 10, 64); err == nil {
			at = time.UnixMilli(ms)
		}
		msgs = append(msgs, Message{ID: m.MessageId, Body: []byte(m.Body), At: at, Token: m.ReceiptHandle, Headers: map[string]string{"message_id": m.MessageId}})
	}
	return msgs, nil
}

func (c *sqsConsumer) Ack(ctx context.Context, msgs []Message) error {
	for len(msgs) > 0 {
		n := min(10, len(msgs))
		var entries []map[string]string
		for i, m := range msgs[:n] {
			entries = append(entries, map[string]string{"Id": strconv.Itoa(i), "ReceiptHandle": m.Token})
		}
		if err := c.call(ctx, "DeleteMessageBatch", map[string]any{"QueueUrl": c.queue, "Entries": entries}, nil); err != nil {
			return err
		}
		msgs = msgs[n:]
	}
	return nil
}

func (c *sqsConsumer) Health(ctx context.Context) error {
	return c.call(ctx, "GetQueueAttributes", map[string]any{"QueueUrl": c.queue, "AttributeNames": []string{"QueueArn"}}, nil)
}

func (c *sqsConsumer) Close() error { return nil }
