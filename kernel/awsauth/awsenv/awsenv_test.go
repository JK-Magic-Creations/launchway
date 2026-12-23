package awsenv_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth/awsenv"
)

// Identity gives on what AWS hands a pod or a machine, as awsauth.Env reads it, and never an access key.
func TestIdentityGivesWhatAWSSetsAndNoAccessKey(t *testing.T) {
	set := map[string]string{
		"AWS_REGION": "eu-west-1", "AWS_DEFAULT_REGION": "us-east-1",
		"AWS_WEB_IDENTITY_TOKEN_FILE": "/example/web-token", "AWS_ROLE_ARN": "arn:aws:iam::123456789012:role/example", "AWS_ROLE_SESSION_NAME": "example",
		"AWS_CONTAINER_CREDENTIALS_FULL_URI": "http://169.254.170.23/v1/credentials", "AWS_CONTAINER_CREDENTIALS_RELATIVE_URI": "/example",
		"AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE": "/example/pod-value", "AWS_CONTAINER_AUTHORIZATION_TOKEN": "example-pod-value",
	}
	keys := map[string]string{"AWS_ACCESS_KEY_ID": "example-id", "AWS_SECRET_ACCESS_KEY": "example-key", "AWS_SESSION_TOKEN": "example-session"}
	for _, vars := range []map[string]string{set, keys} {
		for name, value := range vars {
			t.Setenv(name, value)
		}
	}
	got := awsenv.Identity()
	want := awsauth.Env(func(name string) string { return set[name] }, nil)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got.Region != "eu-west-1" || got.RoleARN != set["AWS_ROLE_ARN"] || got.ContainerURI != set["AWS_CONTAINER_CREDENTIALS_FULL_URI"] {
		t.Errorf("the variables were not read: %+v", got)
	}
	for name, value := range keys {
		if strings.Contains(fmt.Sprintf("%+v", got), value) {
			t.Errorf("%s was taken", name)
		}
	}
}
