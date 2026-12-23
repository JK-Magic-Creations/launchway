package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// A version of golang.org/x/text with a known vulnerability in ParseAcceptLanguage.
const vulnerableModule = goMod + "\nrequire golang.org/x/text v0.3.0\n"

const usesText = `// Package fx is a fixture.
package fx

import "golang.org/x/text/language"

// F parses a header.
func F(header string) error {
	_, _, err := language.ParseAcceptLanguage(header)
	return err
}
`

// moduleWithText makes a fixture module that uses golang.org/x/text and resolves its checksums.
func moduleWithText(t *testing.T, requirement string) string {
	t.Helper()
	dir := testlib.WriteTree(t, map[string]string{"go.mod": requirement, "a.go": usesText})
	runIn(t, dir, "go", "mod", "tidy", "-go=1.27.4")
	return dir
}

func TestVulnerabilityGateRefusesAKnownVulnerability(t *testing.T) {
	t.Parallel()
	needTools(t, "govulncheck")
	bad := testlib.WriteTree(t, map[string]string{"go.mod": vulnerableModule, "a.go": usesText})
	runIn(t, bad, "go", "mod", "download", "golang.org/x/text")
	runIn(t, bad, "go", "get", "golang.org/x/text@v0.3.0")
	refuses(t, runScript(t, bad, nil, "scripts/security/vulncheck.sh", bad), "GO-")
	good := moduleWithText(t, goMod)
	accepts(t, runScript(t, good, nil, "scripts/security/vulncheck.sh", good))
}

// licenceScriptWith copies the licence script into a tree whose rules file permits only the given licences,
// and returns the path of the copy. The script reads the list from the rules file next to it.
func licenceScriptWith(t *testing.T, permitted string) string {
	t.Helper()
	tree := testlib.WriteTree(t, map[string]string{
		"scripts/security/licenses.sh": repoFile(t, "scripts/security/licenses.sh"),
		"quality/rules.json":           "{\n  \"licenses\": [" + permitted + "],\n  \"bans\": []\n}\n",
	})
	return filepath.Join(tree, "scripts", "security", "licenses.sh")
}

func TestLicenceGateRefusesAForbiddenLicence(t *testing.T) {
	t.Parallel()
	needTools(t, "go-licenses")
	dir := moduleWithText(t, goMod)
	accepts(t, runScript(t, dir, nil, "scripts/security/licenses.sh", dir))
	// The list is in the rules file: with only MIT permitted, the BSD-licensed dependency is refused.
	refuses(t, command(t, dir, nil, "sh", licenceScriptWith(t, `"MIT"`), dir), "golang.org/x/text")
	accepts(t, command(t, dir, nil, "sh", licenceScriptWith(t, `"MIT", "BSD-3-Clause"`), dir))
}

func TestLicenceGateHasNoEnvironmentOverride(t *testing.T) {
	t.Parallel()
	needTools(t, "go-licenses")
	dir := moduleWithText(t, goMod)
	refuses(t, command(t, dir, []string{"ALLOWED_LICENSES=MIT,BSD-3-Clause"}, "sh", licenceScriptWith(t, `"MIT"`), dir), "golang.org/x/text")
}

func TestLicenceGateRefusesAnEmptyList(t *testing.T) {
	t.Parallel()
	needTools(t, "go-licenses")
	dir := moduleWithText(t, goMod)
	refuses(t, command(t, dir, nil, "sh", licenceScriptWith(t, ""), dir), "no permitted licences")
}

const fakeToken = "ghp_" + "kT4mZ9qLx2VbN7rWc3YdE8fHj5sA1uP6oQ0i"

func TestSecretGateRefusesASecretInHistory(t *testing.T) {
	t.Parallel()
	needTools(t, "gitleaks")
	clean := gitRepo(t, map[string]string{"a.txt": "nothing here\n"})
	accepts(t, runScript(t, clean, nil, "scripts/security/secrets.sh", clean))

	leaked := gitRepo(t, map[string]string{"config.txt": "token = " + fakeToken + "\n"})
	refuses(t, runScript(t, leaked, nil, "scripts/security/secrets.sh", leaked), "leaks found")

	// Deleting the file in a later commit does not help: the history still holds it.
	runIn(t, leaked, "git", "rm", "-q", "config.txt")
	runIn(t, leaked, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "remove")
	refuses(t, runScript(t, leaked, nil, "scripts/security/secrets.sh", leaked), "leaks found")
}

// Nothing in the scanned repository can switch the scan off: not a configuration file, not an ignore file, not a comment.
func TestSecretGateIgnoresEverythingTheRepositoryMightSayAboutItself(t *testing.T) {
	t.Parallel()
	needTools(t, "gitleaks")
	leaked := "token = " + fakeToken + "\n"
	cases := map[string]map[string]string{
		"a configuration file": {"config.txt": leaked, ".gitleaks.toml": "[allowlist]\npaths = ['''config.txt''']\n"},
		"an allow comment":     {"config.txt": "token = " + fakeToken + " # gitleaks:allow\n"},
	}
	for name, files := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := gitRepo(t, files)
			refuses(t, runScript(t, repo, nil, "scripts/security/secrets.sh", repo), "")
		})
	}
	t.Run("an ignore file", func(t *testing.T) {
		t.Parallel()
		repo := gitRepo(t, map[string]string{"config.txt": leaked})
		commit := strings.TrimSpace(command(t, repo, nil, "git", "rev-parse", "HEAD").output)
		fingerprint := commit + ":config.txt:github-pat:1"
		if err := os.WriteFile(filepath.Join(repo, ".gitleaksignore"), []byte(fingerprint+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		refuses(t, runScript(t, repo, nil, "scripts/security/secrets.sh", repo), "could silence the scan")
	})
}

// A secret that only exists on another branch is still in the history: the scan covers every ref, not just
// the checked-out one.
func TestSecretGateScansEveryBranch(t *testing.T) {
	t.Parallel()
	needTools(t, "gitleaks")
	repo := gitRepo(t, map[string]string{"a.txt": "nothing here\n"})
	runIn(t, repo, "git", "checkout", "-q", "-b", "side")
	if err := os.WriteFile(filepath.Join(repo, "config.txt"), []byte("token = "+fakeToken+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runIn(t, repo, "git", "add", "-A")
	runIn(t, repo, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "side")
	runIn(t, repo, "git", "checkout", "-q", "main")
	refuses(t, runScript(t, repo, nil, "scripts/security/secrets.sh", repo), "leaks found")
}

func TestSecretGateRefusesAShallowCheckout(t *testing.T) {
	t.Parallel()
	needTools(t, "gitleaks")
	full := gitRepo(t, map[string]string{"a.txt": "one\n"})
	runIn(t, full, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "--allow-empty", "-m", "two")
	shallow := t.TempDir() + "/clone"
	runIn(t, t.TempDir(), "git", "clone", "-q", "--depth", "1", "file://"+full, shallow)
	refuses(t, runScript(t, shallow, nil, "scripts/security/secrets.sh", shallow), "shallow")
}

// gitRepo makes a repository with one commit holding the files.
func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := testlib.WriteTree(t, files)
	runIn(t, dir, "git", "init", "-q", "-b", "main")
	runIn(t, dir, "git", "add", "-A")
	runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.invalid", "commit", "-q", "-m", "one")
	return dir
}

// A repository path is not a credential value, and nothing else changes: the generic rule read the path of a query directory as a key
// when it followed a word like api on the same line, whatever order the directories were listed in.
func TestSecretGateDoesNotTakeARepositoryPathForACredential(t *testing.T) {
	t.Parallel()
	needTools(t, "gitleaks")
	const first, second = `"kernel/api/queries", "kernel/api/internal/apidb"`, `"billing/orders/invoices/refunds"`
	lines := map[string]string{
		"a path after the api directories": `"dirs": [` + first + `, ` + second + "]\n",
		"a path before them":               `"dirs": [` + second + `, ` + first + "]\n",
		"a path after a key word":          `api = ` + second + "\n",
	}
	for name, line := range lines {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The default rules alone do flag the line (so the test proves the allowance, not an absent finding), the repository's do not.
			if name != "a path before them" {
				plain := filepath.Join(t.TempDir(), "plain.toml")
				write(t, filepath.Dir(plain), filepath.Base(plain), "[extend]\nuseDefault = true\n")
				repo := gitRepo(t, map[string]string{"rules.txt": line})
				refuses(t, command(t, repo, nil, "gitleaks", "git", repo, "--config", plain, "--no-banner", "--redact", "--exit-code", "1"), "leaks found")
			}
			repo := gitRepo(t, map[string]string{"rules.txt": line})
			accepts(t, runScript(t, repo, nil, "scripts/security/secrets.sh", repo))
		})
	}
}

// The allowance is a value shape, not a place: a real-looking key on the same kind of line, and a path with a random segment, are caught.
func TestSecretGateStillCatchesWhatLooksLikeACredential(t *testing.T) {
	t.Parallel()
	needTools(t, "gitleaks")
	// The random parts are put together here, so that no line of this file holds one whole.
	key := strings.Join([]string{"kJ8dLq2Zx9", "PvB3nM7rTa", "Wc5Y"}, "")
	segment := strings.Join([]string{"q9Fx2LmZ", "8vTbKw3r"}, "")
	for name, line := range map[string]string{
		"a key after api":                "api_key = \"" + key + "\"\n",
		"a key on a line of paths":       `"dirs": ["kernel/api/queries", "kernel/api/internal/apidb"], "api_key": "` + key + "\"\n",
		"a path with a random segment":   "api = \"billing/orders/" + segment + "\"\n",
		"a path with a long random part": "api = \"billing/orders/" + key + "\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := gitRepo(t, map[string]string{"rules.txt": line})
			refuses(t, runScript(t, repo, nil, "scripts/security/secrets.sh", repo), "leaks found")
		})
	}
}
