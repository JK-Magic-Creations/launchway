package main

import (
	"context"
	"errors"
	"fmt"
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

// metadataAnswers says whether this machine reaches a metadata service, and what says so. Anything but a clear no counts as yes: an
// answer of any status, or a failure that is not "no route", "refused" or "no answer in time".
func metadataAnswers(ctx context.Context, addresses []netip.Addr) (bool, string) {
	client, err := metadataClient(addresses)
	if err != nil {
		return true, fmt.Sprintf("the question could not be asked: %v", err)
	}
	for _, a := range addresses {
		if yes, why := answersAt(ctx, client, "http://"+netip.AddrPortFrom(a, 80).String()+"/"); yes {
			return true, why
		}
	}
	return false, "no metadata address answers"
}

// metadataClient asks at those addresses and no redirected one.
func metadataClient(addresses []netip.Addr) (*httpclient.Client, error) {
	opts := []httpclient.Option{httpclient.WithMaxRedirects(0)}
	for _, a := range addresses {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "metadata " + a.String(), Prefix: netip.PrefixFrom(a, a.BitLen())}))
	}
	return httpclient.New(probeWait, opts...)
}

func answersAt(ctx context.Context, client *httpclient.Client, url string) (bool, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return true, fmt.Sprintf("the question could not be asked: %v", err)
	}
	resp, err := client.Do(ctx, req)
	if err == nil {
		if cerr := resp.Body.Close(); cerr != nil {
			return true, fmt.Sprintf("%s answers, and %v", url, cerr)
		}
		return true, url + " answers"
	}
	for _, no := range []error{syscall.ECONNREFUSED, syscall.ENETUNREACH, syscall.EHOSTUNREACH, syscall.EADDRNOTAVAIL, syscall.EAFNOSUPPORT} {
		if errors.Is(err, no) {
			return false, ""
		}
	}
	if os.IsTimeout(errors.Unwrap(err)) || errors.Is(err, context.DeadlineExceeded) {
		return false, ""
	}
	return true, fmt.Sprintf("asking %s failed in a way that does not say no: %v", url, err)
}

// guardProgram decides whether the steps of a container Station are kept from the cloud metadata service, and gives the program that
// does so, or "" for none. mode is --block-metadata; identity says the Station itself is set to use a cloud identity.
func guardProgram(ctx context.Context, mode string, identity bool, log *slog.Logger) (string, error) {
	answers, why := metadataAnswers(ctx, metadataAddresses())
	block := mode == "on" || mode == "auto" && (answers || identity)
	switch {
	case !block && answers:
		log.Warn("steps can reach this machine's cloud metadata service, and with it the machine's cloud identity: --block-metadata is off", "found", why)
	case !block:
		log.Info("steps are not separated from a cloud metadata service: none answers", "found", why)
	default:
		log.Info("steps are kept from the cloud metadata service", "found", why)
	}
	if !block {
		return "", nil
	}
	return os.Executable()
}
