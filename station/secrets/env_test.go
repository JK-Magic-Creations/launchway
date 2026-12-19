package secrets

import (
	"context"
	"errors"
	"testing"
)

func env(vars map[string]string) Lookup {
	return func(name string) (string, bool) { v, ok := vars[name]; return v, ok }
}

func TestAnEnvStoreReadsTheNamedVariableAfterItsPrefix(t *testing.T) {
	r := EnvReader{Prefix: "CI_", Lookup: env(map[string]string{"CI_HARBOR": "test-only-not-a-secret", "HARBOR": "other"})}
	if v, err := r.Read(t.Context(), "HARBOR", ""); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("with a prefix: %q, %v", v, err)
	}
	for _, c := range [][2]string{{"MISSING", ""}, {"HARBOR", "field"}, {"bad name", ""}, {"1BAD", ""}, {"", ""}, {"A=B", ""}} {
		if _, err := r.Read(t.Context(), c[0], c[1]); !errors.Is(err, ErrReaderNotFound) {
			t.Errorf("%v: %v", c, err)
		}
	}
}

// The Station's own names are refused whatever the ceiling says, and the answer is the one for a variable that is not set.
func TestAnEnvStoreNeverReadsTheStationsOwnVariables(t *testing.T) {
	all := map[string]string{}
	names := []string{"LAUNCHWAY_SERVER", "launchway_token", "STATION_KEY", "Station_State_Dir", "MY_JOIN_CODE", "JOINCODE", "STATION_STATE_DIR", "SERVER_PRIVATE_KEY"}
	for _, n := range names {
		all[n] = "test-only-not-a-secret"
	}
	r := EnvReader{Prefix: "X_", Lookup: env(all)}
	for _, n := range names {
		if _, err := r.Read(t.Context(), n, ""); !errors.Is(err, ErrReaderNotFound) {
			t.Errorf("%s was read: %v", n, err)
		}
	}
	prefixed := EnvReader{Prefix: "LAUNCHWAY_", Lookup: env(all)}
	if _, err := prefixed.Read(t.Context(), "SERVER", ""); !errors.Is(err, ErrReaderNotFound) {
		t.Errorf("a prefix does not make a reserved name readable: %v", err)
	}
	ok := EnvReader{Prefix: "CI_", Lookup: env(map[string]string{"CI_HARBOR_PASSWORD": "test-only-not-a-secret"})}
	if _, err := ok.Read(t.Context(), "HARBOR_PASSWORD", ""); err != nil {
		t.Errorf("an ordinary name is read: %v", err)
	}
}

func TestAnEnvStoreWithNoEnvironmentAndACanceledReadSayWhatTheyAre(t *testing.T) {
	if _, err := (EnvReader{Prefix: "CI_"}).Read(t.Context(), "X", ""); !errors.Is(err, ErrReaderNotFound) {
		t.Fatalf("no lookup: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (EnvReader{Prefix: "CI_", Lookup: env(map[string]string{"CI_X": "test-only-not-a-secret"})}).Read(ctx, "X", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("a canceled read: %v", err)
	}
}

// Without a prefix a store would reach every variable: PATH, a cloud credential, the token of a Vault store. It reaches none.
func TestAnEnvStoreWithNoPrefixReadsNothing(t *testing.T) {
	r := EnvReader{Lookup: env(map[string]string{"HARBOR_PASSWORD": "test-only-not-a-secret", "PATH": "/bin"})}
	for _, k := range []string{"HARBOR_PASSWORD", "PATH"} {
		if _, err := r.Read(t.Context(), k, ""); !errors.Is(err, ErrReaderNotFound) {
			t.Errorf("%s: %v", k, err)
		}
	}
}

// A prefix reaches only what starts with it; and a name that a Vault store logs in with is never read, even under a prefix that would.
func TestAnEnvStoreNeverReadsTheVariableAVaultStoreLogsInWith(t *testing.T) {
	vars := map[string]string{"CI_TOKEN": "test-only-not-a-secret", "PATH": "/bin", "CI_OTHER": "test-only-not-a-secret"}
	r := EnvReader{Prefix: "CI_", Lookup: env(vars), Reserved: []string{"ci_token"}}
	if _, err := r.Read(t.Context(), "TOKEN", ""); !errors.Is(err, ErrReaderNotFound) {
		t.Errorf("a reserved name: %v", err)
	}
	if _, err := r.Read(t.Context(), "OTHER", ""); err != nil {
		t.Errorf("a name that is not reserved: %v", err)
	}
	if _, err := r.Read(t.Context(), "../PATH", ""); !errors.Is(err, ErrReaderNotFound) {
		t.Errorf("the prefix cannot be left: %v", err)
	}
}
