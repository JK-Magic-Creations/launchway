package testlib

import "testing"

// The URL of a service gives its endpoint, bucket, region, style and credentials, and a URL that lacks any of the required parts
// is refused.
func TestTheURLOfAnS3ServiceIsReadWhole(t *testing.T) {
	got, ok := parseS3("https://AKID:sec%2Fret@s3.example.test:9000/bucket-1?region=eu-west-1&style=virtual")
	want := S3Service{Endpoint: "https://s3.example.test:9000", Region: "eu-west-1", Bucket: "bucket-1", VirtualHosted: true, AccessKeyID: "AKID", SecretAccessKey: "sec/ret"}
	if !ok || got != want {
		t.Errorf("parsed %+v (%v), want %+v", got, ok, want)
	}
	for _, bad := range []string{
		"", "ftp://a:b@h/b", "https://h/b", "https://a@h/b", "https://a:@h/b", "https://a:b@h/", "https://a:b@h/b/c", "https://a:b@/b",
	} {
		if _, ok := parseS3(bad); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
}
