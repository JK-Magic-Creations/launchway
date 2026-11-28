package eventsrc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

func allow(t *testing.T) {
	old := DialControl
	DialControl = func(string, string, syscall.RawConn) error { return nil }
	t.Cleanup(func() { DialControl = old })
}

func TestAnAdapterFailsClosedWithNoEgressControl(t *testing.T) {
	old := DialControl
	DialControl = nil
	defer func() { DialControl = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "{}") }))
	defer srv.Close()
	c, _ := sqsAdapter{}.Open(context.Background(), Config{Settings: map[string]string{"queue_url": srv.URL, "endpoint": srv.URL}, Secrets: map[string]string{"access_key": "a", "secret_key": "b"}})
	if err := c.Health(context.Background()); err == nil || !strings.Contains(err.Error(), "no egress control") {
		t.Fatalf("%v", err)
	}
}

func TestAddressesAndInsecure(t *testing.T) {
	cfg := Config{Settings: map[string]string{"brokers": "k1:9092, k2:9092"}}
	if a := Addresses("kafka", cfg); len(a) != 2 || a[0] != "https://k1:9092" {
		t.Errorf("%v", a)
	}
	if a := Addresses("amqp", Config{Secrets: map[string]string{"url": "amqps://u:p@mq.example.com:5671/v"}}); len(a) != 1 || a[0] != "https://mq.example.com:5671" {
		t.Errorf("%v", a)
	}
	if !Insecure("amqp", Config{Secrets: map[string]string{"url": "amqp://u:p@x/"}}) || Insecure("amqp", Config{Secrets: map[string]string{"url": "amqps://u:p@x/"}}) {
		t.Error("amqp scheme")
	}
	if err := Validate("sqs", Config{Settings: map[string]string{"queue_url": "q", "endpoint": "http://x"}, Secrets: map[string]string{"access_key": "a", "secret_key": "b"}}); err == nil {
		t.Error("credentials over http passed")
	}
	if err := Validate("sqs", Config{Settings: map[string]string{"queue_url": "q", "endpoint": "http://x", "allow_insecure": "true"}, Secrets: map[string]string{"access_key": "a", "secret_key": "b"}}); err != nil {
		t.Error(err)
	}
}

func TestCronTicksAndWindows(t *testing.T) {
	a := cronAdapter{}
	c, err := a.Open(context.Background(), Config{Settings: map[string]string{"cron": "0 * * * *", "mode": "window", "duration": "30m", "timezone": "UTC"}})
	if err != nil {
		t.Fatal(err)
	}
	cc := c.(*cronConsumer)
	base := time.Date(2026, 11, 27, 10, 59, 0, 0, time.UTC)
	cc.last = base
	cc.now = func() time.Time { return base.Add(time.Minute) }
	ms, _ := cc.Poll(context.Background(), 10)
	if len(ms) != 1 || ms[0].ID != "window.open@2026-11-27T11:00:00Z" {
		t.Fatalf("%+v", ms)
	}
	_ = cc.Ack(context.Background(), ms)
	cc.now = func() time.Time { return base.Add(time.Hour) }
	ms, _ = cc.Poll(context.Background(), 10)
	if len(ms) != 1 || ms[0].Headers["kind"] != "window.close" {
		t.Fatalf("close: %+v", ms)
	}
	if _, err := a.Open(context.Background(), Config{Settings: map[string]string{"cron": "nonsense"}}); err == nil {
		t.Error("a bad expression opened")
	}
}

func TestSQSReceivesAndDeletesAfterAck(t *testing.T) {
	allow(t)
	var mu sync.Mutex
	var deleted []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256") || !strings.Contains(r.Header.Get("Authorization"), "/sqs/aws4_request") {
			http.Error(w, "unsigned", 403)
			return
		}
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch r.Header.Get("X-Amz-Target") {
		case "AmazonSQS.ReceiveMessage":
			_, _ = io.WriteString(w, `{"Messages":[{"MessageId":"m1","ReceiptHandle":"rh1","Body":"{\"a\":1}","Attributes":{"SentTimestamp":"1790000000000"}}]}`)
		case "AmazonSQS.DeleteMessageBatch":
			mu.Lock()
			for _, e := range in["Entries"].([]any) {
				deleted = append(deleted, e.(map[string]any)["ReceiptHandle"].(string))
			}
			mu.Unlock()
			_, _ = io.WriteString(w, `{}`)
		case "AmazonSQS.GetQueueAttributes":
			_, _ = io.WriteString(w, `{}`)
		default:
			http.Error(w, "unknown", 400)
		}
	}))
	defer srv.Close()
	cfg := Config{Settings: map[string]string{"queue_url": srv.URL + "/1/q", "endpoint": srv.URL}, Secrets: map[string]string{"access_key": "AK", "secret_key": "SK"}}
	c, err := sqsAdapter{}.Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
	ms, err := c.Poll(context.Background(), 5)
	if err != nil || len(ms) != 1 || ms[0].ID != "m1" || string(ms[0].Body) != `{"a":1}` {
		t.Fatalf("%+v %v", ms, err)
	}
	mu.Lock()
	n := len(deleted)
	mu.Unlock()
	if n != 0 {
		t.Fatal("deleted before the acknowledgement")
	}
	if err := c.Ack(context.Background(), ms); err != nil || len(deleted) != 1 || deleted[0] != "rh1" {
		t.Fatalf("%v %v", err, deleted)
	}
}

func TestS3OffersNewObjectsOnce(t *testing.T) {
	allow(t)
	now := time.Now().UTC()
	listing := func(keys ...string) string {
		s := `<ListBucketResult>`
		for _, k := range keys {
			s += fmt.Sprintf(`<Contents><Key>%s</Key><ETag>"e-%s"</ETag><Size>3</Size><LastModified>%s</LastModified></Contents>`, k, k, now.Add(time.Hour).Format(time.RFC3339))
		}
		return s + `</ListBucketResult>`
	}
	keys := []string{"in/a.txt"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bkt" || r.URL.Query().Get("prefix") != "in/" || r.URL.Query().Get("list-type") != "2" || r.Header.Get("Authorization") == "" {
			http.Error(w, "bad", 400)
			return
		}
		_, _ = io.WriteString(w, listing(keys...))
	}))
	defer srv.Close()
	c, err := s3Adapter{}.Open(context.Background(), Config{Settings: map[string]string{"bucket": "bkt", "prefix": "in/", "endpoint": srv.URL}, Secrets: map[string]string{"access_key": "AK", "secret_key": "SK"}})
	if err != nil {
		t.Fatal(err)
	}
	ms, err := c.Poll(context.Background(), 10)
	if err != nil || len(ms) != 1 || ms[0].Headers["key"] != "in/a.txt" {
		t.Fatalf("%+v %v", ms, err)
	}
	_ = c.Ack(context.Background(), ms)
	keys = append(keys, "in/b.txt")
	if again, _ := c.Poll(context.Background(), 10); len(again) != 0 {
		t.Fatal("listed again inside the minimum interval")
	}
	c.(*s3Consumer).lastListed = time.Time{}
	ms, _ = c.Poll(context.Background(), 10)
	if len(ms) != 1 || ms[0].Headers["key"] != "in/b.txt" {
		t.Fatalf("the object already taken was offered again: %+v", ms)
	}
	if err := c.Health(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestS3FollowsContinuationTokens(t *testing.T) {
	allow(t)
	at := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("continuation-token") == "" {
			_, _ = fmt.Fprintf(w, `<ListBucketResult><Contents><Key>a</Key><ETag>"1"</ETag><LastModified>%s</LastModified></Contents><IsTruncated>true</IsTruncated><NextContinuationToken>t2</NextContinuationToken></ListBucketResult>`, at)
			return
		}
		if r.URL.Query().Get("continuation-token") != "t2" {
			http.Error(w, "bad token", 400)
			return
		}
		_, _ = fmt.Fprintf(w, `<ListBucketResult><Contents><Key>b</Key><ETag>"2"</ETag><LastModified>%s</LastModified></Contents></ListBucketResult>`, at)
	}))
	defer srv.Close()
	c, _ := s3Adapter{}.Open(context.Background(), Config{Settings: map[string]string{"bucket": "bkt", "endpoint": srv.URL}, Secrets: map[string]string{"access_key": "a", "secret_key": "b"}})
	ms, err := c.Poll(context.Background(), 10)
	if err != nil || len(ms) != 2 {
		t.Fatalf("%+v %v", ms, err)
	}
}
