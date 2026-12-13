package toolchain

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// The ways the judge refuses a toolchain.
var (
	ErrNoRelease = errors.New("go.mod of the base names no exact Go release (go X.Y.Z)")
	ErrNoPin     = errors.New("tools/toolchain.pins of the base has no line for this release and platform")
	ErrPlatform  = errors.New("no Go toolchain is pinned for this platform")
	ErrArchive   = errors.New("the Go archive does not have the hash the base pins")
	ErrTree      = errors.New("the Go toolchain does not have the tree hash the base pins")
	ErrNone      = errors.New("the host's Go is not the pinned release and the judge's cache holds no archive of it: " +
		"the pipeline image must contain the pinned Go release, or the cache the official archive")
)

func goLine() *regexp.Regexp { return regexp.MustCompile(`^go[ \t]+(\d+\.\d+\.\d+)[ \t]*$`) }

// Release is the release the go line of go.mod names, as go1.27.5.
func Release(gomod []byte) (string, error) {
	for _, l := range strings.Split(string(gomod), "\n") {
		if m := goLine().FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			return "go" + m[1], nil
		}
	}
	return "", ErrNoRelease
}

// Platform is the platform of the judge in the form of tools/toolchain.pins.
func Platform() (string, error) {
	p := runtime.GOOS + "/" + runtime.GOARCH
	if !slices.Contains([]string{"linux/amd64", "linux/arm64", "darwin/arm64", "darwin/amd64"}, p) {
		return "", fmt.Errorf("%w: %s", ErrPlatform, p)
	}
	return p, nil
}

// Pin is one line of tools/toolchain.pins.
type Pin struct {
	Release, Platform, Archive, Tree string
}

// ArchiveName is the name of the official archive of the pinned release.
func (p Pin) ArchiveName() string {
	return p.Release + "." + strings.ReplaceAll(p.Platform, "/", "-") + ".tar.gz"
}

// FindPin reads the line of the release and platform from tools/toolchain.pins.
func FindPin(pins []byte, release, platform string) (Pin, error) {
	for _, l := range strings.Split(string(pins), "\n") {
		f := strings.Fields(l)
		if len(f) == 4 && f[0] == release && f[1] == platform {
			return Pin{Release: f[0], Platform: f[1], Archive: f[2], Tree: f[3]}, nil
		}
	}
	return Pin{}, fmt.Errorf("%w: %s %s", ErrNoPin, release, platform)
}

// escape writes a name as sha256sum does: a name with a backslash or a newline has them escaped and the line starts
// with a backslash.
func escape(name string) (string, bool) {
	if !strings.ContainsAny(name, "\\\n") {
		return name, false
	}
	return strings.NewReplacer("\\", "\\\\", "\n", "\\n").Replace(name), true
}

// TreeHash is the SHA-256 of the sorted lines "hash  ./path" for every file and "./path -> target" for every link
// under dir: the hash tools/toolchain.pins records.
func TreeHash(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	var lines []string
	walkErr := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel := "./" + p
		if d.Type()&fs.ModeSymlink != 0 {
			target, linkErr := root.Readlink(p)
			lines = append(lines, rel+" -> "+target)
			return linkErr
		}
		if !d.Type().IsRegular() {
			return nil
		}
		sum, hashErr := fileHash(root, p)
		name, escaped := escape(rel)
		line := sum + "  " + name
		if escaped {
			line = "\\" + line
		}
		lines = append(lines, line)
		return hashErr
	})
	if err := errors.Join(walkErr, root.Close()); err != nil {
		return "", err
	}
	slices.Sort(lines)
	var text strings.Builder
	for _, l := range lines {
		text.WriteString(l + "\n")
	}
	sum := sha256.Sum256([]byte(text.String()))
	return hex.EncodeToString(sum[:]), nil
}

func fileHash(root *os.Root, name string) (string, error) {
	f, err := root.Open(name)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(h, bufio.NewReader(f))
	if err := errors.Join(copyErr, f.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Prepare makes dest (which must not exist) the pinned toolchain: a copy of host when host has the pinned tree hash,
// and otherwise the release unpacked from archive (the official archive in the judge's cache) when it has the pinned
// archive hash. The copy is hashed, and then made read-only.
func Prepare(pin Pin, dest, host, archive string) error {
	if host != "" {
		if err := CopyTree(host, dest); err == nil {
			if sum, err := TreeHash(dest); err == nil && sum == pin.Tree {
				return ReadOnly(dest)
			}
		}
		if err := RemoveAll(dest); err != nil {
			return err
		}
	}
	data, err := readFile(archive)
	if errors.Is(err, fs.ErrNotExist) {
		return ErrNone
	}
	if err != nil {
		return err
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != pin.Archive {
		return fmt.Errorf("%w: %s", ErrArchive, archive)
	}
	if unpackErr := unpack(data, dest); unpackErr != nil {
		return errors.Join(unpackErr, RemoveAll(dest))
	}
	sum, err := TreeHash(dest)
	if err != nil || sum != pin.Tree {
		return errors.Join(ErrTree, err, RemoveAll(dest))
	}
	return ReadOnly(dest)
}

// Check says whether a prepared toolchain still has the pinned tree hash.
func Check(dir string, pin Pin) error {
	sum, err := TreeHash(dir)
	if err != nil {
		return err
	}
	if sum != pin.Tree {
		return ErrTree
	}
	return nil
}

// unpack writes the go/ directory of the archive into dest, refusing any entry that would land outside it.
func unpack(data []byte, dest string) error {
	if err := os.Mkdir(dest, 0o700); err != nil {
		return err
	}
	root, err := os.OpenRoot(dest)
	if err != nil {
		return err
	}
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return errors.Join(err, root.Close())
	}
	return errors.Join(unpackAll(tar.NewReader(zr), root), root.Close())
}

func unpackAll(tr *tar.Reader, root *os.Root) error {
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name, ok := strings.CutPrefix(path.Clean(h.Name), "go/")
		if !ok || !filepath.IsLocal(name) {
			continue
		}
		if err := unpackOne(tr, root, h, name); err != nil {
			return err
		}
	}
}

func unpackOne(tr *tar.Reader, root *os.Root, h *tar.Header, name string) error {
	if dir := path.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	switch h.Typeflag {
	case tar.TypeDir:
		return root.MkdirAll(name, 0o700)
	case tar.TypeSymlink:
		return root.Symlink(h.Linkname, name)
	case tar.TypeReg:
		mode := fs.FileMode(0o600)
		if h.Mode&0o100 != 0 {
			mode |= 0o100
		}
		f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(f, tr)
		return errors.Join(copyErr, f.Close())
	}
	return nil
}

// CopyTree copies the files, links and modes of src into dest, which must not exist.
func CopyTree(src, dest string) error {
	from, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	if mkErr := os.Mkdir(dest, 0o700); mkErr != nil {
		return errors.Join(mkErr, from.Close())
	}
	to, err := os.OpenRoot(dest)
	if err != nil {
		return errors.Join(err, from.Close())
	}
	walkErr := fs.WalkDir(from.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return err
		}
		return copyOne(from, to, p, d)
	})
	return errors.Join(walkErr, from.Close(), to.Close())
}

func copyOne(from, to *os.Root, p string, d fs.DirEntry) error {
	switch {
	case d.IsDir():
		return to.Mkdir(p, 0o700)
	case d.Type()&fs.ModeSymlink != 0:
		target, err := from.Readlink(p)
		if err != nil {
			return err
		}
		return to.Symlink(target, p)
	case d.Type().IsRegular():
		info, err := d.Info()
		if err != nil {
			return err
		}
		in, err := from.Open(p)
		if err != nil {
			return err
		}
		out, err := to.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, info.Mode().Perm()|0o200)
		if err != nil {
			return errors.Join(err, in.Close())
		}
		_, copyErr := io.Copy(out, in)
		return errors.Join(copyErr, in.Close(), out.Close())
	}
	return nil
}

// ReadOnly removes every write bit under dir.
func ReadOnly(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	var dirs []string
	walkErr := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return err
		}
		if d.IsDir() {
			dirs = append(dirs, p) // a directory is made read-only after what is in it
			return nil
		}
		return dropWrite(root, p, d)
	})
	for _, p := range slices.Backward(dirs) {
		info, err := root.Lstat(p)
		if err == nil {
			err = root.Chmod(p, info.Mode().Perm()&^0o222)
		}
		walkErr = errors.Join(walkErr, err)
	}
	return errors.Join(walkErr, root.Close())
}

func dropWrite(root *os.Root, p string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return err
	}
	return root.Chmod(p, info.Mode().Perm()&^0o222)
}

// RemoveAll removes a toolchain copy, read-only or not.
func RemoveAll(dir string) error {
	root, err := os.OpenRoot(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	walkErr := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		info, infoErr := d.Info()
		if infoErr != nil {
			return infoErr
		}
		return root.Chmod(p, info.Mode().Perm()|0o700)
	})
	return errors.Join(walkErr, root.Close(), os.RemoveAll(dir))
}

// readFile reads a file through a root opened on its directory.
func readFile(file string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Dir(file))
	if err != nil {
		return nil, err
	}
	data, err := root.ReadFile(filepath.Base(file))
	return data, errors.Join(err, root.Close())
}
