package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
)

func writeConfig(t *testing.T, mode os.FileMode, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "cfg.json")
	if err := os.WriteFile(p, []byte(body), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil { // a umask can clear bits at creation
		t.Fatal(err)
	}
	return p
}

const storeBody = `{"stores":[{"name":"inline","kind":"inline","values":{"deploy":"test-only-not-a-secret"}}]}`

func TestAStoreFileOthersCanReadOrWriteIsRefused(t *testing.T) {
	for _, mode := range []os.FileMode{0o640, 0o604, 0o644, 0o620, 0o602, 0o666, 0o660} {
		if _, err := LoadStores(writeConfig(t, mode, storeBody), StoreOptions{}); !errors.Is(err, ErrConfig) {
			t.Errorf("mode %o: a store file anyone but its owner can read or write is refused, got %v", mode, err)
		}
	}
	for _, mode := range []os.FileMode{0o600, 0o400} {
		stores, err := LoadStores(writeConfig(t, mode, storeBody), StoreOptions{})
		if err != nil {
			t.Fatalf("mode %o: %v", mode, err)
		}
		if v, err := stores["inline"].Read(t.Context(), "deploy", ""); err != nil || v != "test-only-not-a-secret" {
			t.Fatalf("a private file is read: %q, %v", v, err)
		}
	}
}

func TestACeilingFileOthersCanWriteIsRefusedButOthersMayReadIt(t *testing.T) {
	const body = `{"rules":[{"stores":["*"],"keys":["*"],"uses":["env"]}]}`
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		if _, err := LoadCeiling(writeConfig(t, mode, body)); !errors.Is(err, ErrConfig) {
			t.Fatalf("mode %o: a ceiling others can write is refused, got %v", mode, err)
		}
	}
	for _, mode := range []os.FileMode{0o600, 0o640, 0o644} {
		if _, err := LoadCeiling(writeConfig(t, mode, body)); err != nil {
			t.Fatalf("mode %o: a ceiling that others may read is read: %v", mode, err)
		}
	}
}

func TestAConfigFileOfAnotherUserIsRefusedUnlessRootOwnsIt(t *testing.T) {
	p := writeConfig(t, 0o600, storeBody)
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	owner, known := ownerOf(info)
	if !known {
		t.Fatal("this system tells who owns a file")
	}
	if _, ownErr := loadStores(p, int(owner), StoreOptions{}); ownErr != nil {
		t.Fatalf("a file of the Station's own user is read: %v", ownErr)
	}
	// Another user id makes the file's owner a stranger, unless the owner is root, whose files are always accepted.
	_, err = loadStores(p, int(owner)+1, StoreOptions{})
	if owner == 0 {
		if err != nil {
			t.Fatalf("a file of root is read: %v", err)
		}
		return
	}
	if !errors.Is(err, ErrConfig) {
		t.Fatalf("a file of another user is refused, got %v", err)
	}
	if _, err := loadCeiling(writeConfig(t, 0o600, `{"rules":[]}`), int(owner)+1); !errors.Is(err, ErrConfig) {
		t.Fatalf("a ceiling of another user is refused too, got %v", err)
	}
}

func TestAConfigFileInADirectoryOthersCanWriteIsRefused(t *testing.T) {
	for _, tc := range []struct {
		mode os.FileMode
		ok   bool
	}{{0o700, true}, {0o750, true}, {0o755, true}, {0o770, false}, {0o775, false}, {0o757, false}, {0o777, false}} {
		p := writeConfig(t, 0o600, storeBody)
		if err := os.Chmod(filepath.Dir(p), tc.mode); err != nil {
			t.Fatal(err)
		}
		_, err := LoadStores(p, StoreOptions{})
		if (err == nil) != tc.ok {
			t.Errorf("directory %o: expected ok=%v, got %v", tc.mode, tc.ok, err)
		}
	}
}

func TestAStoreFileThatIsNotWhatItSaysIsRefused(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"not json":            `stores:`,
		"an unknown field":    `{"stores":[],"extra":1}`,
		"text after":          `{"stores":[]} {}`,
		"a bad name":          `{"stores":[{"name":"Files","kind":"file","dir":"/x"}]}`,
		"a name with a colon": `{"stores":[{"name":"a:b","kind":"file","dir":"/x"}]}`,
		"a store twice":       `{"stores":[{"name":"a","kind":"file","dir":"/x"},{"name":"a","kind":"file","dir":"/y"}]}`,
		"a kind not built":    `{"stores":[{"name":"a","kind":"hashicorp-vault"}]}`,
		"file without dir":    `{"stores":[{"name":"a","kind":"file"}]}`,
		"file with values":    `{"stores":[{"name":"a","kind":"file","dir":"/x","values":{"k":"v"}}]}`,
		"inline with a dir":   `{"stores":[{"name":"a","kind":"inline","dir":"/x","values":{"k":"v"}}]}`,
		"inline without any":  `{"stores":[{"name":"a","kind":"inline"}]}`,
	} {
		if _, err := LoadStores(writeConfig(t, 0o600, body), StoreOptions{}); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: expected ErrConfig, got %v", name, err)
		}
	}
	if _, err := LoadStores(filepath.Join(dir, "missing.json"), StoreOptions{}); !errors.Is(err, ErrConfig) {
		t.Errorf("a missing file is ErrConfig, got %v", err)
	}
	if _, err := LoadStores(dir, StoreOptions{}); !errors.Is(err, ErrConfig) {
		t.Errorf("a directory is ErrConfig, got %v", err)
	}
}

func TestACeilingFileIsReadIntoRules(t *testing.T) {
	c, err := LoadCeiling(writeConfig(t, 0o600, `{"rules":[{"stores":["files"],"keys":["deploy-*"],"uses":["git"],"hosts":["git.example.invalid/acme"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	layer := NewLayer(map[string]Reader{"files": &spyReader{}}, c)
	ok := gitRequest("files", "deploy-a", "git.example.invalid", "/acme/x", "git.example.invalid")
	if _, err := layer.Resolve(t.Context(), ok); err != nil {
		t.Fatalf("the rule allows it: %v", err)
	}
	ok.Path = "/other"
	if _, err := layer.Resolve(t.Context(), ok); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("outside the rule's prefix is refused: %v", err)
	}
	for name, body := range map[string]string{
		"a rule that is incomplete": `{"rules":[{"stores":["*"],"keys":["*"],"uses":["git"]}]}`,
		"an unknown field":          `{"rules":[{"stores":["*"],"keys":["*"],"uses":["env"],"x":1}]}`,
	} {
		if _, err := LoadCeiling(writeConfig(t, 0o600, body)); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: expected ErrConfig, got %v", name, err)
		}
	}
}

func TestAFileStoreFromAFileIsReadThroughTheLayer(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("test-only-not-a-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stores, err := LoadStores(writeConfig(t, 0o600, `{"stores":[{"name":"files","kind":"file","dir":`+quote(dir)+`}]}`), StoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewLayer(stores, wideCeiling(t)).Resolve(t.Context(), Request{Ref: keys.SecretRef{Store: "files", Key: "token"}, Use: UseEnv})
	if err != nil || g.Value != "test-only-not-a-secret" {
		t.Fatalf("the file store reads the file through the layer: %v", err)
	}
}

func quote(s string) string { return `"` + s + `"` }

func TestAnEnvStoreIsOpenedOnlyWhereTheProgramGaveAnEnvironment(t *testing.T) {
	body := `{"stores":[{"name":"vars","kind":"env","prefix":"CI_"}]}`
	if _, err := LoadStores(writeConfig(t, 0o600, body), StoreOptions{}); !errors.Is(err, ErrConfig) {
		t.Fatalf("no environment: %v", err)
	}
	stores, err := LoadStores(writeConfig(t, 0o600, body), StoreOptions{Lookup: env(map[string]string{"CI_TOKEN": "test-only-not-a-secret"})})
	if err != nil {
		t.Fatal(err)
	}
	if v, err := stores["vars"].Read(t.Context(), "TOKEN", ""); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("%q, %v", v, err)
	}
}

func TestAFieldThatAStoresKindDoesNotTakeIsRefused(t *testing.T) {
	for name, body := range map[string]string{
		"a prefix on a file store":      `{"stores":[{"name":"a","kind":"file","dir":"/x","prefix":"P"}]}`,
		"an address on an env store":    `{"stores":[{"name":"a","kind":"env","address":"https://v"}]}`,
		"values on a vault store":       `{"stores":[{"name":"a","kind":"vault","address":"https://v","role":"ci","values":{"k":"v"}}]}`,
		"a role on an inline store":     `{"stores":[{"name":"a","kind":"inline","values":{"k":"v"},"role":"ci"}]}`,
		"a vault with no way to log in": `{"stores":[{"name":"a","kind":"vault","address":"https://v"}]}`,
		"a vault with a bad network":    `{"stores":[{"name":"a","kind":"vault","address":"https://v","role":"ci","allow_networks":["not-a-net"]}]}`,
		"a vault with a missing CA":     `{"stores":[{"name":"a","kind":"vault","address":"https://v","role":"ci","ca_file":"/no/such/ca.pem"}]}`,
	} {
		if _, err := LoadStores(writeConfig(t, 0o600, body), StoreOptions{Lookup: env(nil), Clock: clock.NewFake(time.Now())}); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestACeilingFileCarriesTheLimitsOfItsRules(t *testing.T) {
	body := `{"rules":[{"stores":["vault"],"keys":["apps/*"],"uses":["env"],"repositories":["acme/*"],"branches":["main"],"events":["push"]}]}`
	c, err := LoadCeiling(writeConfig(t, 0o600, body))
	if err != nil {
		t.Fatal(err)
	}
	l := NewLayer(map[string]Reader{"vault": &spyReader{}}, c)
	ref := keys.SecretRef{Store: "vault", Key: "apps/harbor", Field: "password"}
	if _, err = l.Resolve(t.Context(), Request{Ref: ref, Use: UseEnv, Repository: "acme/api", Branch: "main", Event: "push"}); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Resolve(t.Context(), Request{Ref: ref, Use: UseEnv, Repository: "acme/api", Branch: "dev", Event: "push"}); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("another branch: %v", err)
	}
	if _, err = LoadCeiling(writeConfig(t, 0o600, `{"rules":[{"stores":["a"],"keys":["*"],"uses":["env"],"branches":["main"]}]}`)); !errors.Is(err, ErrConfig) {
		t.Fatalf("a branch limit with no event is refused: %v", err)
	}
}

func TestAnEnvStoreNeedsAPrefixAndNeverReadsAVaultsTokenVariable(t *testing.T) {
	opts := StoreOptions{Lookup: env(map[string]string{"CI_VAULT_TOKEN": "test-only-not-a-secret", "CI_OK": "test-only-not-a-secret"}), Clock: clock.NewFake(time.Now())}
	for name, body := range map[string]string{
		"no prefix":                   `{"stores":[{"name":"vars","kind":"env"}]}`,
		"an empty prefix":             `{"stores":[{"name":"vars","kind":"env","prefix":""}]}`,
		"a prefix that is not a name": `{"stores":[{"name":"vars","kind":"env","prefix":"a b"}]}`,
	} {
		if _, err := LoadStores(writeConfig(t, 0o600, body), opts); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: %v", name, err)
		}
	}
	body := `{"stores":[{"name":"vars","kind":"env","prefix":"CI_"},
		{"name":"vault","kind":"vault","address":"https://v.example.invalid","token_env":"CI_VAULT_TOKEN"}]}`
	stores, err := LoadStores(writeConfig(t, 0o600, body), opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = stores["vars"].Read(t.Context(), "VAULT_TOKEN", ""); !errors.Is(err, ErrReaderNotFound) {
		t.Fatalf("the Vault store's token variable was read: %v", err)
	}
	if _, err = stores["vars"].Read(t.Context(), "OK", ""); err != nil {
		t.Fatalf("another variable under the prefix: %v", err)
	}
}
