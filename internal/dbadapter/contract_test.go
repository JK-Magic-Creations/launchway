package dbadapter

import (
	"net/url"
	"strings"
	"testing"
)

func TestErrorKindsMapToExitCodes(t *testing.T) {
	want := map[ErrorKind]int{
		ErrLockTimeout:      1,
		ErrFailed:           1,
		ErrChecksumMismatch: 2,
		ErrMultipleHeads:    2,
		ErrUnknownRevision:  2,
		ErrBusy:             2,
		ErrUnsafeRole:       2,
		ErrInvalidInput:     2,
		ErrUnavailable:      2,
		ErrNotSupported:     3,
	}
	if len(want) != len(ErrorKinds()) {
		t.Fatalf("table has %d kinds, contract has %d", len(want), len(ErrorKinds()))
	}
	for _, k := range ErrorKinds() {
		if !k.Valid() {
			t.Errorf("%s not valid", k)
		}
		if got := k.ExitCode(); got != want[k] {
			t.Errorf("%s: exit %d, want %d", k, got, want[k])
		}
	}
	if ErrorKind("bogus").Valid() || ErrorKind("bogus").ExitCode() != ExitEngineFailed {
		t.Error("an unknown kind must be invalid and map to exit 1")
	}
}

func TestResultExitCode(t *testing.T) {
	if (Result{OK: true}).ExitCode() != 0 {
		t.Error("ok is exit 0")
	}
	if (Result{Error: &Error{Kind: ErrNotSupported}}).ExitCode() != 3 {
		t.Error("not_supported is exit 3")
	}
	if (Result{}).ExitCode() != 1 {
		t.Error("not ok without an error is exit 1")
	}
}

func TestVerbs(t *testing.T) {
	if len(Verbs()) != 8 || !VerbApply.Valid() || Verb("x").Valid() {
		t.Fatal("verb table")
	}
}

func TestScrubHidesSecretsInEveryTextField(t *testing.T) {
	url := "postgresql://app:s3cret@db.example:5432/shop"
	r := sampleResult()
	r.OK = false
	r.Error = &Error{Kind: ErrFailed, Message: "could not connect to " + url}
	r.EngineMessages = []string{"connecting " + url, "password s3cret"}
	r.Changes[0].File = url
	r.Target = url
	r.SQLFile = url
	out := ScrubResult(r, "s3cret", url, "")
	b, err := Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "s3cret") || strings.Contains(string(b), "db.example") {
		t.Fatalf("secret survived: %s", b)
	}
	if !strings.Contains(r.Error.Message, "s3cret") {
		t.Fatal("ScrubResult changed its input")
	}
	// the longer secret is hidden whole even when a shorter one is given first
	if got := Scrub("x"+url+"y", "s3cret", url); got != "x"+Redacted+"y" {
		t.Fatalf("got %q", got)
	}
}

func TestPreviewErrorIsValidatedAndScrubbed(t *testing.T) {
	r := sampleResult()
	r.PreviewError = &Error{Kind: ErrNotSupported, Message: "offline mode needs s3cret"}
	if _, err := Marshal(r); err != nil {
		t.Fatal(err)
	}
	if got := ScrubResult(r, "s3cret").PreviewError.Message; strings.Contains(got, "s3cret") {
		t.Fatalf("preview message not scrubbed: %q", got)
	}
	r.PreviewError.Kind = "bogus"
	if _, err := Marshal(r); err == nil {
		t.Fatal("a preview error of an unknown kind was written")
	}
}

func has(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func TestURLSecretsListsEveryFormOfThePassword(t *testing.T) {
	// passwords Go's parser does not split the way SQLAlchemy does, and ones with escapes
	for _, pw := range []string{"p/ss#w rd9", "bad%zzesc99", "p@ss:w/rd!", "plain-password", "sp ace&amp=1+x"} {
		for _, tail := range []string{"?sslmode=require", ""} {
			raw := "postgresql+asyncpg://app:" + pw + "@db.example:5432/shop" + tail
			got := URLSecrets(raw)
			forms := []string{pw, url.QueryEscape(pw), url.PathEscape(pw), pyQuote(pw), lowerHex(pyQuote(pw)), upperHex(url.QueryEscape(pw))}
			for _, f := range forms {
				if !has(got, f) {
					t.Errorf("password %q: form %q is not listed", pw, f)
				}
			}
			if text := Scrub("x "+pw+" y "+pyQuote(pw)+" z "+url.QueryEscape(pw), got...); strings.Contains(text, pw) {
				t.Errorf("password %q survived Scrub: %q", pw, text)
			}
		}
	}
	if !has(URLSecrets("postgresql://app:s3cretpass@h/d?sslpassword=k3ykey99"), "k3ykey99") {
		t.Error("query password missing")
	}
	// a user name alone is not a secret and is not listed (it would redact every word that has it)
	for _, s := range URLSecrets("postgresql://app@h/d") {
		if s == "app" {
			t.Error("a user name with no password was listed")
		}
	}
	if URLSecrets("") != nil {
		t.Error("empty address has secrets")
	}
}

func TestCheckURL(t *testing.T) {
	ok := []string{"postgresql://app:longenough1@db.example/shop", "postgresql://app@db.example/shop", "postgresql://app:p/ss#w rd9@db.example/shop"}
	for _, u := range ok {
		if err := CheckURL(u); err != nil {
			t.Errorf("%q: %v", u, err)
		}
	}
	bad := map[string]string{
		"":                                       "empty",
		"db.example/shop":                        "scheme",
		"postgresql://app:short@db.example/shop": "fewer than",
		"postgresql://app:a@db.example/shop":     "fewer than",
		"postgresql://%zz:%zz/shop%":             "cannot be parsed",
	}
	for u, want := range bad {
		err := CheckURL(u)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", u, err, want)
			continue
		}
		if strings.Contains(err.Error(), "short") && strings.Contains(err.Error(), "@db") {
			t.Errorf("the error holds the address: %v", err)
		}
	}
}

func TestURLIdentityAndFamily(t *testing.T) {
	h, u := URLIdentity("postgresql+asyncpg://app:s3cretpass@db.example:5432/shop")
	if h != "db.example" || u != "app" {
		t.Errorf("%q %q", h, u)
	}
	h, u = URLIdentity("postgresql://app:p/ss#w rd9@db.internal:5432/shop")
	if h != "db.internal" || u != "app" {
		t.Errorf("unparseable address: %q %q", h, u)
	}
	for in, want := range map[string]string{
		"postgresql+asyncpg://h/d": "postgresql", "postgres://h/d": "postgresql", "mysql+pymysql://h/d": "mysql",
		"sqlite:///x.db": "sqlite", "weird://h": "unknown", "no scheme": "",
	} {
		if got := Family(in); got != want {
			t.Errorf("Family(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSQLAlchemyEncodingsOfThePasswordAreListed(t *testing.T) {
	pw := "ab#cd%ef/gh:ij k+l"
	got := URLSecrets("postgresql://app:" + url.QueryEscape(pw) + "@db.example/shop")
	for name, want := range map[string]string{
		"1.4 (only : @ / escaped)": "ab#cd%ef%2Fgh%3Aij k+l",
		"2.0 (safe space and +)":   "ab%23cd%25ef%2Fgh%3Aij k+l",
	} {
		if !has(got, want) {
			t.Errorf("%s: %q is not listed in %q", name, want, got)
		}
		if text := Scrub("url "+want+" end", got...); strings.Contains(text, "ij k") {
			t.Errorf("%s survived Scrub: %q", name, text)
		}
	}
}

func TestCheckURLHoldsQueryPasswordsToTheMinimum(t *testing.T) {
	for _, q := range []string{"password=abc", "sslpassword=abc", "passwd=abc", "token=abc"} {
		if err := CheckURL("postgresql://app@db.example/shop?" + q); err == nil || strings.Contains(err.Error(), "abc") {
			t.Errorf("%s: %v", q, err)
		}
	}
	if err := CheckURL("postgresql://app@db.example/shop?password=long-enough-1"); err != nil {
		t.Error(err)
	}
}
