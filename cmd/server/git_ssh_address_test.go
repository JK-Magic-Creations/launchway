package main

import "testing"

func TestThePublicSSHAddressIsOfferedOnlyWhenThereIsASSHDoor(t *testing.T) {
	said := sshArgs{publicAddress: "git.example.com:2222"}
	open := said
	open.listen = ":2222"
	for _, c := range []struct {
		name string
		ssh  sshArgs
		git  gitArgs
		want string
	}{
		{"a server that serves only the API takes the word it was given", said, gitArgs{}, "git.example.com:2222"},
		{"a server that serves Git and SSH", open, gitArgs{listen: ":8081"}, "git.example.com:2222"},
		{"a server that serves Git with SSH off", said, gitArgs{listen: ":8081"}, ""},
		{"nothing said", sshArgs{listen: ":2222"}, gitArgs{listen: ":8081"}, ""},
	} {
		if got := c.ssh.offered(c.git); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
	}
	if err := (sshArgs{publicAddress: "ssh://git.example.com"}).validate(gitArgs{}); err == nil {
		t.Error("a public address with a scheme is accepted")
	}
}
