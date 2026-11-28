package eventsrc

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// DialControl is called for every connection an adapter makes, at the moment of connecting, so that an adapter cannot
// be pointed at an address the installation does not allow (the cloud's metadata address, the database, the cluster's
// API). The server sets it from its egress guard with the adapters' own allow list. Unset, every connection is refused:
// an adapter fails closed.
var DialControl func(network, address string, c syscall.RawConn) error

// ErrNoEgress is what an adapter's connection is refused with when no egress control was set.
var ErrNoEgress = errors.New("no egress control is set, so adapters may not connect anywhere")

// Control is the Control of every adapter's dialer, in this package and in brokers.
func Control(network, address string, c syscall.RawConn) error {
	if DialControl == nil {
		return ErrNoEgress
	}
	return DialControl(network, address, c)
}

func dialer() *net.Dialer { return &net.Dialer{Timeout: 15 * time.Second, Control: Control} }

func httpClient() *http.Client {
	return &http.Client{Timeout: 40 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DialContext: dialer().DialContext, DisableKeepAlives: true}}
}

// Dialer is the dialer adapters in other packages use.
func Dialer() *net.Dialer { return dialer() }

// Addresses lists the addresses a configuration will connect to, as https://host:port, for the egress check at the
// time a source is made or changed. A kind that connects nowhere (cron, webhook) has none. The default address of a
// cloud service is public and listed too, so the check is the same everywhere.
func Addresses(kind string, cfg Config) []string {
	var raw []string
	switch kind {
	case "sqs":
		raw = []string{cfg.Settings["endpoint"], cfg.Settings["queue_url"]}
	case "s3":
		raw = []string{cfg.Settings["endpoint"]}
	case "mqtt", "redis-stream":
		raw = []string{cfg.Settings["address"]}
	case "nats":
		raw = []string{cfg.Settings["url"]}
	case "kafka":
		raw = strings.Split(cfg.Settings["brokers"], ",")
	case "amqp":
		raw = []string{cfg.Secrets["url"]}
	}
	var out []string
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if !strings.Contains(r, "://") {
			r = "https://" + r
		}
		if u, err := url.Parse(r); err == nil && u.Host != "" {
			out = append(out, "https://"+u.Host)
		} else {
			out = append(out, r)
		}
	}
	return out
}

// Insecure says the connection would carry credentials without TLS.
func Insecure(kind string, cfg Config) bool {
	if len(cfg.Secrets) == 0 {
		return false
	}
	scheme := func(raw string) string { u, _ := url.Parse(raw); return u.Scheme }
	switch kind {
	case "sqs":
		return cfg.Settings["endpoint"] != "" && scheme(cfg.Settings["endpoint"]) == "http"
	case "s3":
		return cfg.Settings["endpoint"] != "" && scheme(cfg.Settings["endpoint"]) == "http"
	case "mqtt", "redis-stream", "kafka":
		return cfg.Setting("tls", "false") != "true"
	case "nats":
		return scheme(cfg.Settings["url"]) != "tls"
	case "amqp":
		return scheme(cfg.Secrets["url"]) != "amqps"
	}
	return false
}
