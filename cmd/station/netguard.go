package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// metadataAddresses are where a cloud gives the machine's or the pod's identity to whoever asks from there: instance metadata (AWS, and
// the address Azure and Google use too), EKS Pod Identity, ECS task credentials, Alibaba Cloud, and the IPv6 addresses of the first two.
// Only these: their neighbours hold the cloud's resolver and time service.
func metadataAddresses() []netip.Addr {
	out := []netip.Addr{}
	for _, a := range []string{"169.254.169.254", "169.254.170.23", "169.254.170.2", "100.100.100.200", "fd00:ec2::254", "fd00:ec2::23"} {
		out = append(out, netip.MustParseAddr(a))
	}
	return out
}

// probeWait bounds the question whether a metadata service answers at one address.
const probeWait = 700 * time.Millisecond

// finding is what the question to a metadata service found: what says so, and the failure when there was one.
type finding struct {
	answers bool
	why     string
	cause   error
}

func notAsked(err error) finding { return finding{true, "the question could not be asked", err} }

// metadataAnswers says whether this machine reaches a metadata service. Anything but a clear no counts as yes: an answer of any
// status, or a failure that is not "no route", "refused" or "no answer in time".
func metadataAnswers(ctx context.Context, addresses []netip.Addr) finding {
	client, err := metadataClient(addresses)
	if err != nil {
		return notAsked(err)
	}
	for _, a := range addresses {
		if found := answersAt(ctx, client, "http://"+netip.AddrPortFrom(a, 80).String()+"/"); found.answers {
			return found
		}
	}
	return finding{why: "no metadata address answers"}
}

// metadataClient asks at those addresses and no redirected one.
func metadataClient(addresses []netip.Addr) (*httpclient.Client, error) {
	opts := []httpclient.Option{httpclient.WithMaxRedirects(0)}
	for _, a := range addresses {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "metadata " + a.String(), Prefix: netip.PrefixFrom(a, a.BitLen())}))
	}
	return httpclient.New(probeWait, opts...)
}

func answersAt(ctx context.Context, client *httpclient.Client, url string) finding {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return notAsked(err)
	}
	resp, err := client.Do(ctx, req)
	if err == nil {
		if cerr := resp.Body.Close(); cerr != nil {
			return finding{true, url + " answers, and closing its answer failed", cerr}
		}
		return finding{answers: true, why: url + " answers"}
	}
	for _, no := range []error{syscall.ECONNREFUSED, syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.EADDRNOTAVAIL, syscall.EAFNOSUPPORT} {
		if errors.Is(err, no) {
			return finding{}
		}
	}
	if os.IsTimeout(errors.Unwrap(err)) || errors.Is(err, context.DeadlineExceeded) {
		return finding{}
	}
	return finding{true, "asking " + url + " failed in a way that does not say no", err}
}

// guardProgram decides whether the steps of a container Station are kept from the cloud metadata service, and gives the program that
// does so, or "" for none. mode is --block-metadata; identity says the Station itself is set to use a cloud identity.
func guardProgram(ctx context.Context, mode string, identity bool, log *slog.Logger) (string, error) {
	found := metadataAnswers(ctx, metadataAddresses())
	block := mode == "on" || mode == "auto" && (found.answers || identity)
	switch {
	case !block && found.answers:
		log.Warn("steps can reach this machine's cloud metadata service, and with it the machine's cloud identity: --block-metadata is off", "found", found.why, "cause", found.cause)
	case !block:
		log.Info("steps are not separated from a cloud metadata service: none answers", "found", found.why, "cause", found.cause)
	default:
		log.Info("steps are kept from the cloud metadata service", "found", found.why, "cause", found.cause)
	}
	if !block {
		return "", nil
	}
	return os.Executable()
}
