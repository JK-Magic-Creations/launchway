package main

import (
	"net"
	"testing"
)

func TestTheSSHReadinessCheckPassesOnlyForAnSSHServer(t *testing.T) {
	serve := func(banner string) string {
		var lc net.ListenConfig
		ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := ln.Close(); err != nil {
				t.Log(err)
			}
		})
		go func() {
			for {
				c, err := ln.Accept()
				if err != nil {
					return
				}
				if _, err = c.Write([]byte(banner)); err != nil {
					t.Log(err)
				}
				if err = c.Close(); err != nil {
					t.Log(err)
				}
			}
		}()
		return ln.Addr().String()
	}
	if err := sshReadyCheck(serve("SSH-2.0-test\r\n")).Check(t.Context()); err != nil {
		t.Errorf("a port that says it is an SSH server: %v", err)
	}
	if err := sshReadyCheck(serve("HTTP/1.1 400\r\n")).Check(t.Context()); err == nil {
		t.Error("a port that is not an SSH server is ready")
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gone := ln.Addr().String()
	if err = ln.Close(); err != nil {
		t.Fatal(err)
	}
	if err := sshReadyCheck(gone).Check(t.Context()); err == nil {
		t.Error("a port nobody listens on is ready")
	}
}

func TestAnUnspecifiedListenAddressIsCheckedOnTheLoopback(t *testing.T) {
	for in, want := range map[string]string{":2222": "127.0.0.1:2222", "0.0.0.0:22": "127.0.0.1:22", "[::]:22": "127.0.0.1:22", "10.0.0.5:22": "10.0.0.5:22"} {
		if got := localAddress(in); got != want {
			t.Errorf("%s is checked at %s, want %s", in, got, want)
		}
	}
}
