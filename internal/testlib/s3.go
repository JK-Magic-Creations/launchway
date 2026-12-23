package testlib

import (
	"net/url"
	"os"
	"strings"
	"testing"
)

// Names of the environment variables that tell the test of a real object store where one is. This package is the one place the
// tests read them.
const (
	// EnvS3 names an S3-compatible service and a bucket the test may fill and empty, as a URL:
	// https://ACCESS_KEY_ID:SECRET_ACCESS_KEY@host[:port]/bucket[?region=REGION&style=virtual]. The credentials are those of
	// the URL; the bucket must exist.
	EnvS3 = "LAUNCHWAY_TEST_S3"
	// EnvS3Required, set to 1, makes the test of a real store fail when EnvS3 is not set: the run that must prove a real service
	// sets it, so it cannot pass by testing the fake. To the tests, any other value is the same as unset. The real-store gate
	// (scripts/ci/real-store.sh) fails without a service unless it is 0, which shows the gate as skipped.
	EnvS3Required = "LAUNCHWAY_TEST_S3_REQUIRED"
)

// S3Service is an S3-compatible service a test runs against.
type S3Service struct {
	// Endpoint is the scheme and the host (and port) of the service.
	Endpoint string
	Region   string
	Bucket   string
	// VirtualHosted says requests go to bucket.host instead of host/bucket.
	VirtualHosted   bool
	AccessKeyID     string
	SecretAccessKey string
}

// RealS3 is the service EnvS3 names, and false when it names none. When it names none and EnvS3Required is 1, or when the URL is
// not of the form EnvS3 describes, the test fails: it never skips. No error names the credentials.
func RealS3(t testing.TB) (S3Service, bool) {
	t.Helper()
	raw := os.Getenv(EnvS3)
	if raw == "" {
		if os.Getenv(EnvS3Required) == "1" {
			t.Fatalf("no S3-compatible service: %s is 1 and %s is not set (%s)", EnvS3Required, EnvS3, "https://KEY:SECRET@host/bucket")
		}
		return S3Service{}, false
	}
	svc, ok := parseS3(raw)
	if !ok {
		t.Fatalf("%s is not https://KEY:SECRET@host[:port]/bucket[?region=REGION&style=virtual]", EnvS3)
	}
	return svc, true
}

func parseS3(raw string) (S3Service, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User == nil {
		return S3Service{}, false
	}
	secret, hasSecret := u.User.Password()
	bucket := strings.Trim(u.Path, "/")
	if !hasSecret || u.User.Username() == "" || secret == "" || bucket == "" || strings.Contains(bucket, "/") {
		return S3Service{}, false
	}
	q := u.Query()
	return S3Service{Endpoint: u.Scheme + "://" + u.Host, Region: q.Get("region"), Bucket: bucket, VirtualHosted: q.Get("style") == "virtual",
		AccessKeyID: u.User.Username(), SecretAccessKey: secret}, true
}
