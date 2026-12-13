package judging

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrNoProgram is a program the judge needs on the host that is not in the system's directories.
var ErrNoProgram = errors.New("a program the judge needs is not in the system's directories")

// systemDirs are the only directories the judge takes the programs it starts on the host from: never the caller's
// PATH, in front of which `make` puts the checkout's own bin/tools/bin, which a change can fill.
func systemDirs() []string {
	return []string{"/usr/local/sbin", "/usr/local/bin", "/usr/sbin", "/usr/bin", "/sbin", "/bin"}
}

// systemProgram is the absolute path of a program of the system's directories: a name is looked up there, a path is
// taken as given.
func systemProgram(name string) (string, error) {
	if filepath.IsAbs(name) {
		return name, nil
	}
	for _, d := range systemDirs() {
		p := filepath.Join(d, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%w: %s (looked for in %v)", ErrNoProgram, name, systemDirs())
}
