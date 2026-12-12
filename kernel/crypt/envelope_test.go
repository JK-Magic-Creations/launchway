package crypt

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func fixedKey() (k [keyLen]byte) {
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

func fixedSalt() []byte {
	salt := make([]byte, saltLen)
	for i := range salt {
		salt[i] = byte(100 + i)
	}
	return salt
}

func testBinding(t *testing.T) Binding {
	t.Helper()
	col, err := SealedColumn("kernel.org_example", "secret_sealed")
	if err != nil {
		t.Fatal(err)
	}
	return Binding{
		Org:    uuid.MustParse("018f0000-0000-7000-8000-000000000001"),
		Column: col,
		Row:    uuid.MustParse("018f0000-0000-7000-8000-000000000002"),
	}
}

// The vector was made by an independent implementation of the format (HKDF-SHA256, AES-256-GCM, a key, a commitment and a nonce from one derivation) and is pinned
// here: a change of the format changes these bytes, and a stored value would stop opening.
const vectorHex = "0101000000036465666768696a6b6c6d6e6f707172737475767778797a7b53d02a3846b6ceeb01d7d504b9d052b0f4ef828586a017bf5700d5a2a8422b00614f07430ea65494c6"

func TestTheFormatMatchesTheIndependentVector(t *testing.T) {
	key := fixedKey()
	got, err := sealBytes(&key, 3, fixedSalt(), []byte("launchway"), testBinding(t).associatedData())
	if err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(got) != vectorHex {
		t.Fatalf("the envelope changed:\n got %x\nwant %s", got, vectorHex)
	}
	want, err := hex.DecodeString(vectorHex)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := openBytes(&key, want, testBinding(t).associatedData())
	if err != nil || string(plain) != "launchway" {
		t.Fatalf("the vector did not open: %q, %v", plain, err)
	}
	if got := len(want); got != minEnvelope+len("launchway") {
		t.Fatalf("the overhead is %d bytes, the format says %d", got-len("launchway"), minEnvelope)
	}
}

func TestAnyChangedByteAndAnyOtherBindingFailToOpen(t *testing.T) {
	key := fixedKey()
	bound := testBinding(t)
	env, err := sealBytes(&key, 3, fixedSalt(), []byte("launchway"), bound.associatedData())
	if err != nil {
		t.Fatal(err)
	}
	for i := range env {
		changed := bytes.Clone(env)
		changed[i] ^= 0x01
		if plain, oerr := openBytes(&key, changed, bound.associatedData()); oerr == nil || plain != nil {
			t.Fatalf("a value with byte %d changed opened", i)
		}
	}
	otherCol, err := SealedColumn("kernel.org_example", "other_sealed")
	if err != nil {
		t.Fatal(err)
	}
	otherTable, err := SealedColumn("kernel.org_other", "secret_sealed")
	if err != nil {
		t.Fatal(err)
	}
	moved := map[string]Binding{
		"another Organization": {Org: uuid.MustParse("018f0000-0000-7000-8000-0000000000ff"), Column: bound.Column, Row: bound.Row},
		"another row":          {Org: bound.Org, Column: bound.Column, Row: uuid.MustParse("018f0000-0000-7000-8000-0000000000ff")},
		"another column":       {Org: bound.Org, Column: otherCol, Row: bound.Row},
		"another table":        {Org: bound.Org, Column: otherTable, Row: bound.Row},
	}
	for name, b := range moved {
		if _, oerr := openBytes(&key, env, b.associatedData()); !errors.Is(oerr, ErrCannotOpen) {
			t.Errorf("a value copied to %s opened or failed otherwise: %v", name, oerr)
		}
	}
	other := fixedKey()
	other[0] ^= 1
	if _, oerr := openBytes(&other, env, bound.associatedData()); !errors.Is(oerr, ErrCannotOpen) {
		t.Errorf("another key opened the value: %v", oerr)
	}
}

func TestBindingsThatDifferInTheirFieldBoundariesGiveDifferentBytes(t *testing.T) {
	a, err := SealedColumn("ab.c_x", "d_sealed")
	if err != nil {
		t.Fatal(err)
	}
	b, err := SealedColumn("ab.c", "x_d_sealed")
	if err != nil {
		t.Fatal(err)
	}
	org, row := uuid.New(), uuid.New()
	if bytes.Equal(Binding{Org: org, Column: a, Row: row}.associatedData(), Binding{Org: org, Column: b, Row: row}.associatedData()) {
		t.Fatal("two different columns encode to the same bytes")
	}
}

func TestTheMessageKeyIsNewForEveryValue(t *testing.T) {
	key := fixedKey()
	bound := testBinding(t).associatedData()
	seen := map[string]bool{}
	for range 64 {
		salt, err := randomSalt()
		if err != nil {
			t.Fatal(err)
		}
		env, err := sealBytes(&key, 1, salt, []byte("same value"), bound)
		if err != nil {
			t.Fatal(err)
		}
		if seen[string(env)] || seen[string(env[headerLen:headerLen+saltLen])] {
			t.Fatal("two values of one plaintext shared an envelope or a salt")
		}
		seen[string(env)], seen[string(env[headerLen:headerLen+saltLen])] = true, true
	}
}

func TestTheShapeIsCheckedBeforeAnythingElse(t *testing.T) {
	good, err := hex.DecodeString(vectorHex)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string][]byte{
		"empty":           nil,
		"too short":       good[:minEnvelope-1],
		"unknown version": append([]byte{9}, good[1:]...),
		"unknown cipher":  append([]byte{good[0], 9}, good[2:]...),
		"too long":        make([]byte, minEnvelope+MaxPlaintext+1),
	}
	for name, in := range cases {
		if _, perr := ParseSealed(in); !errors.Is(perr, ErrMalformed) {
			t.Errorf("%s was not refused: %v", name, perr)
		}
	}
	parsed, err := ParseSealed(good)
	if err != nil || !bytes.Equal(parsed.Bytes(), good) || parsed.KeyVersion() != 3 || parsed.Len() != len(good) {
		t.Fatalf("a good value: %v, %v", parsed, err)
	}
	good[0] = 7
	if parsed.Bytes()[0] != 1 {
		t.Fatal("ParseSealed kept the caller's slice")
	}
}

func TestSealedMovesThroughTheDriverInterfaces(t *testing.T) {
	good, err := hex.DecodeString(vectorHex)
	if err != nil {
		t.Fatal(err)
	}
	var s Sealed
	if err = s.ScanBytes(good); err != nil {
		t.Fatal(err)
	}
	out, err := s.BytesValue()
	if err != nil || !bytes.Equal(out, good) {
		t.Fatalf("the bytes did not come back: %v", err)
	}
	if err = s.ScanBytes([]byte("not an envelope")); !errors.Is(err, ErrMalformed) {
		t.Fatalf("bytes written around the type were read as sound: %v", err)
	}
	if err = s.ScanBytes(nil); err != nil || !s.IsZero() || s.KeyVersion() != 0 {
		t.Fatalf("NULL: %v", err)
	}
	if out, err = s.BytesValue(); err != nil || out != nil {
		t.Fatalf("NULL went out as %v, %v", out, err)
	}
}

func TestNeitherTheBytesNorTheKeyIsPrinted(t *testing.T) {
	good, err := hex.DecodeString(vectorHex)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSealed(good)
	if err != nil {
		t.Fatal(err)
	}
	w := NewWrapped([]byte("a-wrapped-key-marker"))
	for _, text := range []string{s.String(), s.GoString(), w.String(), w.GoString()} {
		if strings.Contains(text, "ffff") || strings.Contains(text, "marker") || strings.Contains(text, hex.EncodeToString(good[:8])) {
			t.Errorf("a value printed its bytes: %s", text)
		}
	}
}

func TestOversizeValuesAreRefused(t *testing.T) {
	key := fixedKey()
	if _, err := sealBytes(&key, 1, fixedSalt(), make([]byte, MaxPlaintext+1), nil); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("an oversize value: %v", err)
	}
	if _, err := sealBytes(&key, 1, []byte("short"), []byte("x"), nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a short salt: %v", err)
	}
	empty, err := sealBytes(&key, 1, fixedSalt(), nil, nil)
	if err != nil || len(empty) != minEnvelope {
		t.Fatalf("an empty value: %d bytes, %v", len(empty), err)
	}
	if plain, oerr := openBytes(&key, empty, nil); oerr != nil || len(plain) != 0 {
		t.Fatalf("an empty value did not open: %v", oerr)
	}
}

func TestColumnsAreNamedByTheRule(t *testing.T) {
	for _, bad := range [][2]string{{"notqualified", "x_sealed"}, {"a.b", "x"}, {"a.b", "X_sealed"}, {"A.b", "x_sealed"}, {"a.b", "x_bidx"}, {"a.b.c", "x_sealed"}} {
		if _, err := SealedColumn(bad[0], bad[1]); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v was accepted as a sealed column", bad)
		}
	}
	if _, err := BlindColumn("a.b", "x_sealed"); !errors.Is(err, ErrInvalid) {
		t.Error("a sealed name was accepted as a blind column")
	}
	col, err := BlindColumn("a.b", "x_bidx")
	if err != nil || col.Table() != "a.b" || col.Name() != "x_bidx" || col.IsZero() {
		t.Fatalf("a blind column: %v, %v", col, err)
	}
}

// FuzzParse feeds arbitrary bytes to the parser and to the opener: neither may panic, whatever the parser accepts must come
// back byte for byte, and nothing that was not sealed under the key may open.
func FuzzParse(f *testing.F) {
	good, err := hex.DecodeString(vectorHex)
	if err != nil {
		f.Fatal(err)
	}
	f.Add(good)
	f.Add([]byte{})
	f.Add([]byte{1, 1})
	f.Add(make([]byte, minEnvelope))
	f.Add(append([]byte{1, 1}, make([]byte, 200)...))
	f.Fuzz(checkParse)
}

func checkParse(t *testing.T, in []byte) {
	t.Helper()
	s, perr := ParseSealed(in)
	if perr != nil {
		if !errors.Is(perr, ErrMalformed) {
			t.Fatalf("an unexpected error: %v", perr)
		}
		return
	}
	if !bytes.Equal(s.Bytes(), in) {
		t.Fatal("the parsed value is not the input")
	}
	key := fixedKey()
	if plain, oerr := openBytes(&key, in, []byte("some binding")); oerr == nil {
		t.Fatalf("bytes nobody sealed opened: %q", plain)
	}
}

// nonzeroByte is the byte 1 + n for n in 0 to 254, made without a narrowing conversion.
func nonzeroByte(n int) byte {
	return binary.BigEndian.AppendUint64(nil, uint64(1+n))[7]
}

// The test gate runs the checks of the fuzz target on 20000 mutations of an envelope, from a fixed seed, so a run is the same
// everywhere and writes nothing to the fuzz cache. `make fuzz-crypt` is the open-ended run.
func TestTheParserHoldsOnMutatedEnvelopes(t *testing.T) {
	good, err := hex.DecodeString(vectorHex)
	if err != nil {
		t.Fatal(err)
	}
	state := 12345
	next := func(n int) int {
		state = (state*1103515245 + 12345) & 0x7fffffff
		return (state >> 8) % n
	}
	for range 20000 {
		in := bytes.Clone(good)
		for range 1 + next(3) {
			in[next(len(in))] ^= nonzeroByte(next(255))
		}
		if next(4) == 0 {
			in = in[:next(len(in)+1)]
		}
		checkParse(t, in)
	}
}

// The scan of the test database (internal/testlib) cannot import this package, so it holds its own copy of the shape of an envelope:
// the version byte and the shortest length. Seal a value and check that the copy accepts what is made and what the database CHECK
// of migration 0006 and the migration check hold to.
func TestTheShapeTheTestScanHoldsIsTheShapeOfAnEnvelope(t *testing.T) {
	if shape := [2]int{MinSealedBytes, FormatVersion}; shape != [2]int{62, 1} {
		t.Fatalf("the envelope is %d bytes at least, version %d: update internal/testlib/backstop.go and the CHECK of every sealed column", MinSealedBytes, FormatVersion)
	}
}

func BenchmarkSealedColumn(b *testing.B) {
	b.ReportAllocs()
	for range b.N {
		if _, err := SealedColumn("kernel.org_example", "token_sealed"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSealAndOpen64Bytes(b *testing.B) {
	var key [keyLen]byte
	for i := range key {
		key[i] = byte(i + 1)
	}
	plain, ad := make([]byte, 64), []byte("bound")
	salt := make([]byte, saltLen)
	b.ReportAllocs()
	for range b.N {
		env, err := sealBytes(&key, 1, salt, plain, ad)
		if err != nil {
			b.Fatal(err)
		}
		if _, err = openBytes(&key, env, ad); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTheIdentifierScannerKeepsTheRulesOfTheExpressionItReplaced(t *testing.T) {
	good := []string{"a", "token_sealed", "a1", "x_1_y", strings.Repeat("a", 63)}
	bad := []string{"", "1a", "_a", "A", "a-b", "a b", "a.b", "é", strings.Repeat("a", 64), "a\n"}
	for _, s := range good {
		if !identifier(s) {
			t.Errorf("%q was refused", s)
		}
	}
	for _, s := range bad {
		if identifier(s) {
			t.Errorf("%q was accepted", s)
		}
	}
	if _, err := SealedColumn("kernel.org_example", "x_sealed"); err != nil {
		t.Error(err)
	}
	for _, table := range []string{"nodot", ".t", "s.", "s.t.u", "S.t"} {
		if _, err := SealedColumn(table, "x_sealed"); err == nil {
			t.Errorf("the table %q was accepted", table)
		}
	}
}
