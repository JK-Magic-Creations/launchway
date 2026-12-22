package archtest

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/internal/report"
)

// maxTrackedBytes is the size above which a tracked file must be named in allowedLarge.
const maxTrackedBytes = 1 << 20

// allowedLarge names the tracked files that may be larger than maxTrackedBytes or begin like a program, each with its reason.
// A built program, an object, an archive or a module of bytecode is never source: it hides what it does and cannot be reviewed.
var allowedLarge = map[string]string{
	"api/openapi.yaml": "the whole contract as text: the server writes it from the fragments of the modules, and a test holds it to them",
}

// binaryMagics are the bytes, and where they are, of the formats that are built output or packed data, not source.
var binaryMagics = []struct {
	name   string
	offset int
	magic  []byte
}{
	{"ELF program or object", 0, []byte("\x7fELF")},
	{"Mach-O program (64 bit)", 0, []byte("\xcf\xfa\xed\xfe")},
	{"Mach-O program (32 bit)", 0, []byte("\xce\xfa\xed\xfe")},
	{"Mach-O program (reversed)", 0, []byte("\xfe\xed\xfa\xce")},
	{"Mach-O program (64 bit, reversed)", 0, []byte("\xfe\xed\xfa\xcf")},
	{"Java class file or Mach-O universal binary", 0, []byte("\xca\xfe\xba\xbe")},
	{"Windows program", 0, []byte("MZ")},
	{"archive of objects (ar)", 0, []byte("!<arch>\n")},
	{"zip or jar archive", 0, []byte("PK\x03\x04")},
	{"empty zip archive", 0, []byte("PK\x05\x06")},
	{"WebAssembly module", 0, []byte("\x00asm")},
	{"gzip archive", 0, []byte("\x1f\x8b")},
	{"xz archive", 0, []byte("\xfd7zXZ\x00")},
	{"zstd archive", 0, []byte("\x28\xb5\x2f\xfd")},
	{"bzip2 archive", 0, []byte("BZh")},
	{"7z archive", 0, []byte("7z\xbc\xaf\x27\x1c")},
	{"tar archive", 257, []byte("ustar")},
}

// imageMagics are the first bytes of the image formats. An image is allowed, but not above the size limit (a picture belongs
// where pictures are kept, not in the history of the source).
var imageMagics = []struct {
	name  string
	magic []byte
}{
	{"PNG image", []byte("\x89PNG")},
	{"JPEG image", []byte("\xff\xd8\xff")},
	{"GIF image", []byte("GIF8")},
	{"WebP image", []byte("RIFF")},
}

// isPythonBytecode says whether a file is a module of Python bytecode: by its name, or by its first bytes (a two byte version
// number that is not text, then a carriage return and a line feed).
func isPythonBytecode(rel string, head []byte) bool {
	switch filepath.Ext(rel) {
	case ".pyc", ".pyo":
		return true
	}
	return len(head) >= 4 && head[2] == '\r' && head[3] == '\n' && (head[1] < 0x20 || head[1] > 0x7e)
}

// fileFindings says what is wrong with one tracked file, from its first bytes and its size.
func fileFindings(rel string, head []byte, size int64) (out []string) {
	for _, m := range binaryMagics {
		if len(head) >= m.offset+len(m.magic) && bytes.Equal(head[m.offset:m.offset+len(m.magic)], m.magic) {
			out = append(out, fmt.Sprintf("%s: a %s is tracked; build output belongs under bin/ and is never committed", rel, m.name))
			break
		}
	}
	if isPythonBytecode(rel, head) {
		out = append(out, rel+": a module of Python bytecode is tracked; build output is never committed")
	}
	for _, m := range imageMagics {
		if bytes.HasPrefix(head, m.magic) && size > maxTrackedBytes {
			out = append(out, fmt.Sprintf("%s: a %s of %d bytes is over %d; keep pictures out of Git or name it in allowedLarge with a reason", rel, m.name, size, maxTrackedBytes))
		}
	}
	if size > maxTrackedBytes {
		out = append(out, fmt.Sprintf("%s: %d bytes is over %d; name it in allowedLarge with a reason or keep it out of Git", rel, size, maxTrackedBytes))
	}
	return out
}

// binaryFindings names every tracked file that is built output or too large, unless allowedLarge names it with a reason.
func binaryFindings(root string, files []string, allowed map[string]string) (out []string) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return []string{"opening the repository: " + report.Text(err)}
	}
	defer func() {
		if cerr := r.Close(); cerr != nil {
			out = append(out, "closing the repository: "+report.Text(cerr))
		}
	}()
	for _, rel := range files {
		if _, ok := allowed[rel]; ok {
			continue
		}
		info, err := r.Lstat(filepath.FromSlash(rel))
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		head, err := readHead(r, filepath.FromSlash(rel))
		if err != nil {
			out = append(out, rel+": unreadable: "+report.Text(err))
			continue
		}
		out = append(out, fileFindings(rel, head, info.Size())...)
	}
	return out
}

// readHead returns the first bytes of a file, enough to tell what it is.
func readHead(r *os.Root, name string) (head []byte, err error) {
	f, err := r.Open(name)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close %s: %w", name, cerr)
		}
	}()
	buf := make([]byte, 512)
	n, rerr := io.ReadFull(f, buf)
	if rerr != nil && n == 0 {
		return nil, nil
	}
	return buf[:n], nil
}

func TestNoBuiltOutputIsTracked(t *testing.T) {
	root := testlib.Root(t)
	files, err := trackedFiles(root)
	if err != nil {
		t.Fatalf("listing tracked files: %v", err)
	}
	for _, f := range binaryFindings(root, files, allowedLarge) {
		t.Error(f)
	}
}

func TestBuiltOutputIsFoundByItsFirstBytes(t *testing.T) {
	tar := make([]byte, 512)
	copy(tar[257:], "ustar")
	cases := map[string]string{
		"server":      "\x7fELF\x02\x01",
		"tool.exe":    "MZ\x90\x00",
		"lib.a":       "!<arch>\nrest",
		"x.jar":       "PK\x03\x04rest",
		"m.wasm":      "\x00asm\x01\x00",
		"mac":         "\xcf\xfa\xed\xfe\x07",
		"universal":   "\xca\xfe\xba\xbe\x00",
		"a.tar.gz":    "\x1f\x8b\x08\x00",
		"a.xz":        "\xfd7zXZ\x00rest",
		"a.zst":       "\x28\xb5\x2f\xfdrest",
		"a.bz2":       "BZh91AY",
		"a.7z":        "7z\xbc\xaf\x27\x1crest",
		"a.tar":       string(tar),
		"mod.pyc":     "anything",
		"cached":      "\xa7\x0d\r\n\x00\x00",
		"Main.class":  "\xca\xfe\xba\xbe\x00\x00\x00\x41",
		"notes.txt":   "plain text",
		"crlf.txt":    "ab\r\nmore",
		"empty.file":  "",
		"small.png":   "\x89PNG\r\n\x1a\n",
		"tarlike.txt": "ustar is a word in this text",
	}
	files := map[string]string{}
	var names []string
	for name, body := range cases {
		files[name] = body
		names = append(names, name)
	}
	root := writeTree(t, files)
	got := binaryFindings(root, names, nil)
	if len(got) != 16 {
		t.Fatalf("want 16 findings (the programs, archives and bytecode), got %d: %v", len(got), got)
	}
}

// An image is not built output, but it is not kept in Git above the size limit either.
func TestAnImageAboveTheSizeLimitIsFoundAndASmallOneIsNot(t *testing.T) {
	big := "\x89PNG\r\n\x1a\n" + string(bytes.Repeat([]byte("p"), maxTrackedBytes))
	root := writeTree(t, map[string]string{"big.png": big, "small.png": "\x89PNG\r\n\x1a\n", "big.jpg": "\xff\xd8\xff" + string(bytes.Repeat([]byte("j"), maxTrackedBytes))})
	got := binaryFindings(root, []string{"big.png", "small.png", "big.jpg"}, nil)
	var images int
	for _, f := range got {
		if strings.Contains(f, "image") {
			images++
		}
	}
	if images != 2 {
		t.Fatalf("want the two large images found, got %v", got)
	}
}

func TestALargeFileIsFoundUnlessNamed(t *testing.T) {
	root := writeTree(t, map[string]string{"big.txt": string(bytes.Repeat([]byte("a"), maxTrackedBytes+1)), "ok.txt": "a"})
	names := []string{"big.txt", "ok.txt"}
	if got := binaryFindings(root, names, nil); len(got) != 1 {
		t.Fatalf("want one finding, got %v", got)
	}
	if got := binaryFindings(root, names, map[string]string{"big.txt": "a fixture"}); len(got) != 0 {
		t.Fatalf("a named file must pass, got %v", got)
	}
}
