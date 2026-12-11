package gates

import (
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
	needTools(t, "govulncheck")
	bad := testlib.WriteTree(t, map[string]string{"go.mod": vulnerableModule, "a.go": usesText})
	runIn(t, bad, "go", "mod", "download", "golang.org/x/text")
	runIn(t, bad, "go", "get", "golang.org/x/text@v0.3.0")
	refuses(t, runScript(t, bad, nil, "scripts/security/vulncheck.sh", bad), "GO-")
	good := moduleWithText(t, goMod)
	accepts(t, runScript(t, good, nil, "scripts/security/vulncheck.sh", good))
}

func TestLicenceGateRefusesAForbiddenLicence(t *testing.T) {
	needTools(t, "go-licenses")
	dir := moduleWithText(t, goMod)
	accepts(t, runScript(t, dir, nil, "scripts/security/licenses.sh", dir))
	refuses(t, runScript(t, dir, []string{"ALLOWED_LICENSES=MIT"}, "scripts/security/licenses.sh", dir), "golang.org/x/text")
}

const fakeToken = "ghp_" + "kT4mZ9qLx2VbN7rWc3YdE8fHj5sA1uP6oQ0i"

func TestSecretGateRefusesASecretInHistory(t *testing.T) {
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

func TestSecretGateRefusesAShallowCheckout(t *testing.T) {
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
