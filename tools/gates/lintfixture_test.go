package gates

import (
	"fmt"
	"strings"
)

// lintSource is a Go file that breaks one rule of each linter the configuration turns on.
// It is built from parts so that the long functions and the repeated blocks need no long literal.
func lintSource() string {
	var b strings.Builder
	b.WriteString(lintHeader)
	b.WriteString(lintViolations)
	b.WriteString(longFunction("tooLong", 80, "n++"))
	b.WriteString(branchyFunction(20))
	b.WriteString(longFunction("twinOne", 30, "n = n + 3"))
	b.WriteString(longFunction("twinTwo", 30, "n = n + 3"))
	return b.String()
}

const lintHeader = `// Package fx is a lint fixture.
package fx

import (
	"context"
	"crypto/md5"
	"database/sql"
	"errors"
	"io"
	"net/http"
	"os"
)

`

// lintViolations holds one violation for each of the linters that need only a few lines.
// The word in the first comment is spelled wrong on purpose.
const lintViolations = `// It is easy to %s a letter.
func Misspelled() {}

func UncheckedError() { os.Remove("x") }

func ErrorCompared(err error) bool { return err == io.EOF }

func WeakHash(b []byte) [16]byte { return md5.Sum(b) }

func NoComment() {}

func unusedFunction() {}

func SameOperands(a int) bool { return a == a }

func NoContext() (*http.Response, error) { return http.Get("http://localhost") }

func BodyNotClosed() error {
	resp, err := http.DefaultClient.Do(&http.Request{})
	if err != nil {
		return err
	}
	_ = resp.StatusCode
	return nil
}

func RowsNotClosed(db *sql.DB) error {
	rows, err := db.Query("select 1")
	if err != nil {
		return err
	}
	for rows.Next() {
	}
	return nil
}

func ErrorDropped(err error) error {
	if err != nil {
		return nil
	}
	return errors.New("x")
}

func Useless(n int) int { return int(n) }

func Overwritten() int {
	n := 1
	n = 2
	return n
}

func takesContext(ctx context.Context) error { return ctx.Err() }

func LosesContext(ctx context.Context) error {
	_ = ctx
	return takesContext(context.Background())
}

func Shadowed() error {
	err := errors.New("a")
	if err != nil {
		err := errors.New("b")
		_ = err
	}
	return err
}

`

func longFunction(name string, statements int, statement string) string {
	return fmt.Sprintf("func %s() int {\n\tn := 0\n%s\treturn n\n}\n\n", name, strings.Repeat("\t"+statement+"\n", statements))
}

func branchyFunction(branches int) string {
	return fmt.Sprintf("func branchy(n int) int {\n%s\treturn n\n}\n\n", strings.Repeat("\tif n > 0 {\n\t\tn--\n\t}\n", branches))
}
