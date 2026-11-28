package eventsrc

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/awssig"
)

// An S3-compatible bucket, followed by listing: every object under the prefix that is new (a key and ETag not seen
// before) and modified after the source started is a message. Listing needs no notification setup on the bucket and
// works with every compatible store; the cost is a delay of one poll. The message ID is key and ETag, so an object
// that is rewritten is a new message and one that is only listed again is not.

func init() { Register(s3Adapter{}) }

type s3Adapter struct{}

func (s3Adapter) Schema() Schema {
	return Schema{Kind: "s3", Summary: "New objects in an S3-compatible bucket, found by listing",
		Fields: []Field{
			{Name: "bucket", Help: "the bucket's name", Required: true},
			{Name: "prefix", Help: "only keys that start with this"},
			{Name: "endpoint", Help: "the store's address; the AWS service's own when empty"},
			{Name: "region", Help: "the region", Default: "us-east-1"},
			{Name: "from_start", Help: "true to offer the objects already there, not only new ones", Default: "false"},
			{Name: "access_key", Help: "access key ID", Required: true, Secret: true},
			{Name: "secret_key", Help: "secret access key", Required: true, Secret: true},
			{Name: "session_token", Help: "session token of temporary credentials", Secret: true},
		}}
}

// minListEvery is the least time between two listings: a bucket is listed, not notified, and every listing is a paid
// request.
const minListEvery = 30 * time.Second

// maxListPages bounds one listing: a prefix with more objects than this many pages is a prefix to narrow.
const maxListPages = 20

type s3Consumer struct {
	hc     *http.Client
	base   string
	bucket string
	prefix string
	signer awssig.Signer
	now    func() time.Time
	mu     sync.Mutex
	// mark is the watermark: the last-modified time up to which objects were taken. atMark holds the IDs taken whose
	// time is exactly the mark, because objects can share a second; anything older than the mark is not offered, so
	// the memory is bounded by the objects of one second, not by every object ever seen.
	mark       time.Time
	atMark     map[string]bool
	lastListed time.Time
}

func (s3Adapter) Open(_ context.Context, cfg Config) (Consumer, error) {
	region := cfg.Setting("region", "us-east-1")
	ep := cfg.Settings["endpoint"]
	if ep == "" {
		ep = "https://s3." + region + ".amazonaws.com"
	}
	u, err := url.Parse(ep)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("endpoint is not an address")
	}
	c := &s3Consumer{hc: httpClient(), base: strings.TrimSuffix(ep, "/"), bucket: cfg.Settings["bucket"], prefix: cfg.Settings["prefix"], now: time.Now, atMark: map[string]bool{},
		signer: awssig.Signer{Creds: awssig.Credentials{AccessKeyID: cfg.Secrets["access_key"], SecretAccessKey: cfg.Secrets["secret_key"], SessionToken: cfg.Secrets["session_token"]}, Region: region, Service: "s3"}}
	if cfg.Setting("from_start", "false") != "true" {
		c.mark = c.now()
	}
	return c, nil
}

type s3Object struct {
	Key          string    `xml:"Key"`
	ETag         string    `xml:"ETag"`
	Size         int64     `xml:"Size"`
	LastModified time.Time `xml:"LastModified"`
}

type s3List struct {
	Contents              []s3Object `xml:"Contents"`
	IsTruncated           bool       `xml:"IsTruncated"`
	NextContinuationToken string     `xml:"NextContinuationToken"`
}

func (c *s3Consumer) page(ctx context.Context, max int, token string) (s3List, error) {
	pairs := []string{"list-type", "2", "max-keys", fmt.Sprint(max), "prefix", c.prefix}
	if token != "" {
		pairs = append(pairs, "continuation-token", token)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/"+url.PathEscape(c.bucket)+"?"+awssig.EncodeQuery(pairs...), nil)
	if err != nil {
		return s3List{}, err
	}
	req.Header.Set("X-Amz-Content-Sha256", awssig.EmptySHA256)
	c.signer.Sign(req, awssig.EmptySHA256, c.now())
	resp, err := c.hc.Do(req)
	if err != nil {
		return s3List{}, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 300 {
		return s3List{}, fmt.Errorf("the store answered %d", resp.StatusCode) // never its words: they may hold what it is not meant to show
	}
	var out s3List
	if err := xml.Unmarshal(b, &out); err != nil {
		return s3List{}, fmt.Errorf("the store's listing is not what the API sends")
	}
	return out, nil
}

func (c *s3Consumer) Poll(ctx context.Context, max int) ([]Message, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.now().Sub(c.lastListed) < minListEvery {
		return nil, nil
	}
	var fresh []s3Object
	token := ""
	for range maxListPages {
		l, err := c.page(ctx, 1000, token)
		if err != nil {
			return nil, err
		}
		for _, o := range l.Contents {
			id := o.Key + "|" + strings.Trim(o.ETag, `"`)
			if o.LastModified.After(c.mark) || (o.LastModified.Equal(c.mark) && !c.atMark[id]) {
				fresh = append(fresh, o)
			}
		}
		if !l.IsTruncated || l.NextContinuationToken == "" {
			break
		}
		token = l.NextContinuationToken
	}
	c.lastListed = c.now()
	sort.Slice(fresh, func(i, j int) bool { return fresh[i].LastModified.Before(fresh[j].LastModified) })
	var out []Message
	for _, o := range fresh {
		if len(out) >= max {
			break
		}
		id := o.Key + "|" + strings.Trim(o.ETag, `"`)
		body, _ := json.Marshal(map[string]any{"bucket": c.bucket, "key": o.Key, "etag": strings.Trim(o.ETag, `"`), "size": o.Size, "last_modified": o.LastModified.UTC().Format(time.RFC3339)})
		out = append(out, Message{ID: id, Token: id, Body: body, At: o.LastModified, Headers: map[string]string{"bucket": c.bucket, "key": o.Key}})
	}
	if len(fresh) > len(out) {
		c.lastListed = time.Time{} // more are waiting: the next poll lists again without the pause
	}
	return out, nil
}

// Ack moves the watermark to the newest object acknowledged. Messages are offered oldest first, so everything older
// than that was acknowledged before it.
func (c *s3Consumer) Ack(_ context.Context, msgs []Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, m := range msgs {
		switch {
		case m.At.After(c.mark):
			c.mark, c.atMark = m.At, map[string]bool{m.Token: true}
		case m.At.Equal(c.mark):
			c.atMark[m.Token] = true
		}
	}
	return nil
}

func (c *s3Consumer) Health(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err := c.page(ctx, 1, "")
	return err
}

func (c *s3Consumer) Close() error { return nil }
