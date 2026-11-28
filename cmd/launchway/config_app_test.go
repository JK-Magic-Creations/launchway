package main

import (
	"bytes"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/api"
	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/source"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The command line defines a setting, refuses a value outside its rules, sets one, shows a change that waits in a
// protected environment and who approves it, takes a value back without asking for approval, compares two
// environments, plans an import and renders a file.
func TestCLIConfigApp(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	no := false
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), Logger: quiet, AllowSelfApproval: &no, Environments: []engine.Environment{{Name: "production", Target: "x", Projects: []string{"shop"}, Protected: true}, {Name: "dev", Target: "x", Projects: []string{"shop"}}}})
	if err != nil {
		t.Fatal(err)
	}
	mgr, err := source.NewManager(eng, filepath.Join(t.TempDir(), "data"), []source.Project{{Name: "shop", URL: t.TempDir(), DefaultBranch: "main"}}, quiet)
	if err != nil {
		t.Fatal(err)
	}
	pol, _ := auth.NewPolicy([]auth.Binding{{Group: "ops", Role: auth.Operator}, {Group: "root", Role: auth.Admin}})
	s := &api.Server{Engine: eng, Projects: mgr, Log: quiet, RunnerToken: "r", Auth: &api.Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}}
	s.Toggles = newToggles(eng, nil)
	s.Config = newConfig(eng, s.Toggles)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(func() { srv.Close(); eng.Close() })
	now := time.Now().UnixMilli()
	clientFor := func(user, group string, out *bytes.Buffer) *client {
		if err := eng.SignIn(user, []string{group}, engine.Profile{}, "session-"+user, now, now+3600_000, 0); err != nil {
			t.Fatal(err)
		}
		tok := "lw_" + "clicfg" + user + strings.Repeat("0", 20)
		if err := eng.CreateToken(engine.APIToken{ID: "tok_" + user, Name: user, User: user, CreatedAt: now, ExpiresAt: now + 86400_000}, auth.Hash(tok)); err != nil {
			t.Fatal(err)
		}
		return newClient(credentials{Server: srv.URL, Token: tok}, out)
	}
	var oo, ao bytes.Buffer
	otto, ada := clientFor("otto", "ops", &oo), clientFor("ada", "root", &ao)

	if err := otto.configApp([]string{"define", "shop", "cart", "pool", "--type", "number", "--min", "1", "--max", "100", "--safe", "10", "--reason", "new"}); err != nil {
		t.Fatal(err)
	}
	if err := otto.configApp([]string{"set", "shop", "cart", "pool", "--env", "dev", "--value", "500", "--reason", "too many"}); err == nil || !strings.Contains(err.Error(), "above the maximum") {
		t.Fatalf("a value above the maximum: %v", err)
	}
	if err := otto.configApp([]string{"set", "shop", "cart", "pool", "--env", "dev", "--value", "20"}); err == nil || !strings.Contains(err.Error(), "why") {
		t.Fatalf("a change with no reason: %v", err)
	}
	if err := otto.configApp([]string{"set", "shop", "cart", "pool", "--env", "dev", "--value", "20", "--reason", "start"}); err != nil {
		t.Fatal(err)
	}
	// Production is protected: the change waits and the message says how to approve it.
	oo.Reset()
	if err := otto.configApp([]string{"set", "shop", "cart", "pool", "--env", "production", "--value", "40", "--reason", "launch"}); err != nil {
		t.Fatal(err)
	}
	if got := oo.String(); !strings.Contains(got, "Waiting: change") || !strings.Contains(got, "launchway config app approve shop") {
		t.Fatalf("%s", got)
	}
	oo.Reset()
	if err := otto.configApp([]string{"waiting", "shop"}); err != nil {
		t.Fatal(err)
	}
	id := strings.Fields(oo.String())[0]
	if err := otto.configApp([]string{"approve", "shop", id}); err == nil {
		t.Fatal("the person who asked approved their own change")
	}
	if err := ada.configApp([]string{"approve", "shop", id}); err != nil {
		t.Fatal(err)
	}
	// A retreat is never held, in production either.
	if err := otto.configApp([]string{"set", "shop", "cart", "pool", "--env", "production", "--value", "60", "--reason", "more"}); err != nil {
		t.Fatal(err)
	}
	oo.Reset()
	_ = otto.configApp([]string{"waiting", "shop"})
	if err := ada.configApp([]string{"approve", "shop", strings.Fields(oo.String())[0]}); err != nil {
		t.Fatal(err)
	}
	oo.Reset()
	if err := otto.configApp([]string{"retreat", "shop", "cart", "pool", "--env", "production"}); err != nil || !strings.Contains(oo.String(), "never held") {
		t.Fatalf("%v %s", err, oo.String())
	}
	oo.Reset()
	if err := otto.configApp([]string{"explain", "shop", "cart", "pool", "--env", "production"}); err != nil || !strings.Contains(oo.String(), "pool = 10") {
		t.Fatalf("%v %s", err, oo.String())
	}
	oo.Reset()
	if err := otto.configApp([]string{"compare", "shop", "cart", "--from", "dev", "--to", "production"}); err != nil || !strings.Contains(oo.String(), "20 -> 10") {
		t.Fatalf("%v %s", err, oo.String())
	}
	oo.Reset()
	if err := otto.configApp([]string{"history", "shop", "cart", "--setting", "pool", "--env", "production"}); err != nil || !strings.Contains(oo.String(), "retreat") {
		t.Fatalf("%v %s", err, oo.String())
	}
	// An import is planned unless it is applied, and a secret-looking name is not carried.
	envFile := filepath.Join(t.TempDir(), "app.env")
	if err := os.WriteFile(envFile, []byte("LOG_LEVEL=info\nAPI_TOKEN=abc123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oo.Reset()
	if err := otto.configApp([]string{"import", "shop", "cart", "--env", "dev", "--format", "env", "-f", envFile}); err != nil {
		t.Fatal(err)
	}
	if got := oo.String(); !strings.Contains(got, "planned") || !strings.Contains(got, "skipped") || strings.Contains(got, "abc123") || !strings.Contains(got, "Planned only") {
		t.Fatalf("%s", got)
	}
	oo.Reset()
	if err := otto.configApp([]string{"render", "shop", "cart", "--env", "dev", "--format", "env"}); err != nil || !strings.Contains(oo.String(), "POOL=20") {
		t.Fatalf("%v %s", err, oo.String())
	}
	oo.Reset()
	if err := otto.configApp([]string{"render", "shop", "cart", "--env", "dev", "--step"}); err != nil || !strings.Contains(oo.String(), "launchway config app render") {
		t.Fatalf("%v %s", err, oo.String())
	}
	// A key is shown once, and the list never shows the secret.
	oo.Reset()
	if err := otto.configApp([]string{"keys", "create", "shop", "cart", "--env", "dev", "--name", "pods"}); err != nil || !strings.HasPrefix(oo.String(), "lwc_") {
		t.Fatalf("%v %s", err, oo.String())
	}
	key := strings.Fields(oo.String())[0]
	oo.Reset()
	if err := otto.configApp([]string{"keys", "list", "shop", "cart"}); err != nil || strings.Contains(oo.String(), key) || !strings.Contains(oo.String(), "pods") {
		t.Fatalf("%v %s", err, oo.String())
	}
	if err := otto.configApp(nil); err == nil {
		t.Fatal("no subcommand was accepted")
	}
}
