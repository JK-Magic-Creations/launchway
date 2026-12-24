package main

import (
	"bytes"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/awsauth"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// testClock is a clock that stands still, for what only needs to be handed one.
func testClock() clock.Clock { return clock.NewFake(time.Unix(1_800_000_000, 0)) }

// The two commands a container of the Station's own image runs answer what the user map of the process says, and refuse a use that
// names no user.
func TestTheSandboxCommandsRefuseWhatTheyCannotVouchFor(t *testing.T) {
	text, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		t.Fatal(err)
	}
	vouched := sandbox.CheckUIDMap(string(text), os.Getuid()) == nil
	var said bytes.Buffer
	code := run([]string{"sandbox-map", strconv.Itoa(os.Getuid())}, strings.NewReader(""), io.Discard, &said, testClock())
	if (code == exitOK) != vouched || !vouched && !strings.Contains(said.String(), "launchway-sandbox") {
		t.Errorf("sandbox-map ended with %d, said %q", code, said.String())
	}
	for name, args := range map[string][]string{
		"no user":          {"sandbox-map"},
		"two users":        {"sandbox-map", "1", "2"},
		"no number":        {"sandbox-map", "me"},
		"own, no user":     {"sandbox-own"},
		"own, no number":   {"sandbox-own", "me"},
		"a map of nobody":  {"sandbox-map", "-1"},
		"own of the world": {"sandbox-own", "-1"},
	} {
		said.Reset()
		if code := run(args, strings.NewReader(""), io.Discard, &said, testClock()); code == exitOK || said.Len() == 0 {
			t.Errorf("%s: ended with %d, said %q", name, code, said.String())
		}
	}
}

// Where the map check holds, the workspace is given to the container's root; a program that may not do that says so and does not
// report success.
func TestAWorkspaceIsGivenBackWhereTheMapCheckHolds(t *testing.T) {
	userMap := filepath.Join(t.TempDir(), "uid_map")
	if err := os.WriteFile(userMap, []byte("         0       1000          1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	var said bytes.Buffer
	code := sandboxOwn([]string{"1000"}, &said, userMap, dir)
	// Whether this process may give a file to root is the machine's to say: success is held to the owner the directory then has.
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	switch {
	case !ok:
		t.Fatal("no owner of the directory can be read")
	case code == exitOK && (st.Uid != 0 || said.Len() != 0):
		t.Errorf("success, with the directory owned by %d, said %q", st.Uid, said.String())
	case code != exitOK && (code != exitFailed || said.Len() == 0):
		t.Errorf("ended with %d, said %q", code, said.String())
	}
}

// The role a Station runs as is taken from what AWS hands its pod; with nothing handed there is no role, and no credentials.
func TestTheRoleOfAStationComesFromWhatAWSHandsIt(t *testing.T) {
	for _, name := range []string{"AWS_WEB_IDENTITY_TOKEN_FILE", "AWS_ROLE_ARN", "AWS_CONTAINER_CREDENTIALS_FULL_URI",
		"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE", "AWS_CONTAINER_AUTHORIZATION_TOKEN"} {
		t.Setenv(name, "")
	}
	var log bytes.Buffer
	role := awsRole(t.Context(), slog.New(slog.NewTextHandler(&log, nil)), testClock())
	if credentials, err := role(false); !errors.Is(err, awsauth.ErrConfig) || credentials != nil {
		t.Errorf("with nothing from AWS: %v", err)
	}
	t.Setenv("AWS_CONTAINER_CREDENTIALS_FULL_URI", "http://127.0.0.1:1/credentials")
	if credentials, err := role(false); err != nil || credentials == nil || !strings.Contains(log.String(), "identity="+strconv.Quote(awsauth.PodIdentity)) {
		t.Errorf("as a pod's role: %v, logged %q", err, log.String())
	}
}

// Mirror pushes are turned on only with a git program that runs and a directory to work in.
func TestMirrorPushesNeedAGitThatRuns(t *testing.T) {
	server, err := client.New(client.Config{Server: "https://launchway.example.test", Organization: "acme", Clock: testClock()})
	if err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Config{Server: server, Clock: testClock(), Slots: 1})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	absent := mirrorFlags{gitProgram: filepath.Join(t.TempDir(), "git"), workDir: t.TempDir()}
	if err := registerMirror(a, absent, nil, log); err == nil {
		t.Error("a git program that is not there was taken")
	}
	there := mirrorFlags{gitProgram: testGit, workDir: t.TempDir()}
	if err := registerMirror(a, there, nil, log); err != nil {
		t.Errorf("with git: %v", err)
	}
}

// A certificate authority the operator names is the one both Git clients are given.
func TestAGitCAFileThatIsGoodReachesBothGitClients(t *testing.T) {
	ts := httptest.NewTLSServer(nil)
	defer ts.Close()
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: ts.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	var ff flightFlags
	var mf mirrorFlags
	if err := (common{stateDir: t.TempDir()}).gitTrust(file, &ff, &mf); err != nil || ff.caFile == "" || ff.caFile != mf.caFile {
		t.Errorf("%v, the clients were given %q and %q", err, ff.caFile, mf.caFile)
	}
}

// What a failed step is told and what a refused flag says name the flag that changes it.
func TestARefusalNamesItsFlag(t *testing.T) {
	if why := (flightFlags{strictSteps: true}).strictWhy(); !strings.Contains(why, "--strict-steps") {
		t.Errorf("a strict Station: %q", why)
	}
	if why := (flightFlags{}).strictWhy(); why != "" {
		t.Errorf("a Station that allows installs: %q", why)
	}
	_, err := flightFlags{executor: "container", memoryMiB: 1}.executorFor("station", slog.New(slog.DiscardHandler), testClock())
	var refused flagError
	if !errors.As(err, &refused) || refused.flag != "--step-memory-mib" || !strings.Contains(logged(err), "--step-memory-mib is at least 6") {
		t.Errorf("a step too small: %v", err)
	}
}
