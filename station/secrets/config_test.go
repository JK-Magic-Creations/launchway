package secrets

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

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

func TestAStoreFileWritableByOthersIsRefused(t *testing.T) {
	const body = `{"stores":[{"name":"inline","kind":"inline","values":{"deploy":"test-only-not-a-secret"}}]}`
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		if _, err := LoadStores(writeConfig(t, mode, body)); !errors.Is(err, ErrConfig) {
			t.Errorf("mode %o: a file others can write is refused, got %v", mode, err)
		}
	}
	stores, err := LoadStores(writeConfig(t, 0o600, body))
	if err != nil {
		t.Fatal(err)
	}
	if v, err := stores["inline"].Read(t.Context(), "deploy", ""); err != nil || v != "test-only-not-a-secret" {
		t.Fatalf("a private file is read: %q, %v", v, err)
	}
}

func TestACeilingFileWritableByOthersIsRefused(t *testing.T) {
	const body = `{"rules":[{"stores":["*"],"keys":["*"],"uses":["env"]}]}`
	for _, mode := range []os.FileMode{0o620, 0o602, 0o666} {
		if _, err := LoadCeiling(writeConfig(t, mode, body)); !errors.Is(err, ErrConfig) {
			t.Fatalf("mode %o: a ceiling others can write is refused, got %v", mode, err)
		}
	}
	if _, err := LoadCeiling(writeConfig(t, 0o644, body)); err != nil {
		t.Fatalf("a file only the owner can write is read: %v", err)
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
		if _, err := LoadStores(writeConfig(t, 0o600, body)); !errors.Is(err, ErrConfig) {
			t.Errorf("%s: expected ErrConfig, got %v", name, err)
		}
	}
	if _, err := LoadStores(filepath.Join(dir, "missing.json")); !errors.Is(err, ErrConfig) {
		t.Errorf("a missing file is ErrConfig, got %v", err)
	}
	if _, err := LoadStores(dir); !errors.Is(err, ErrConfig) {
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
	stores, err := LoadStores(writeConfig(t, 0o600, `{"stores":[{"name":"files","kind":"file","dir":`+quote(dir)+`}]}`))
	if err != nil {
		t.Fatal(err)
	}
	g, err := NewLayer(stores, AllowAll()).Resolve(t.Context(), Request{Ref: keys.SecretRef{Store: "files", Key: "token"}, Use: UseEnv})
	if err != nil || g.Value != "test-only-not-a-secret" {
		t.Fatalf("the file store reads the file through the layer: %v", err)
	}
}

func quote(s string) string { return `"` + s + `"` }
