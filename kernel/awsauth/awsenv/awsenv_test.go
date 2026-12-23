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
	set, keys := map[string]string{}, map[string]string{}
	for _, name := range []string{
		"AWS_REGION", "AWS_DEFAULT_REGION", "AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_ARN", "AWS_ROLE_SESSION_NAME", "AWS_CONTAINER_CREDENTIALS_FULL_URI",
		"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE", "AWS_CONTAINER_AUTHORIZATION_TOKEN",
	} {
		set[name] = "value of " + name
		t.Setenv(name, set[name])
	}
	for _, name := range []string{"AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY", "AWS_SESSION_TOKEN"} {
		keys[name] = "value of " + name
		t.Setenv(name, keys[name])
	}
	got := awsenv.Identity()
	want := awsauth.Env(func(name string) string { return set[name] }, nil)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got.Region != set["AWS_REGION"] || got.RoleARN != set["AWS_ROLE_ARN"] || got.ContainerURI != set["AWS_CONTAINER_CREDENTIALS_FULL_URI"] {
		t.Errorf("the variables were not read: %+v", got)
	}
	for name, value := range keys {
		if strings.Contains(fmt.Sprintf("%+v", got), value) {
			t.Errorf("%s was taken", name)
		}
	}
}
