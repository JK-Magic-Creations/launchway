package blob

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

func testKey(fill byte) []byte { return bytes.Repeat([]byte{fill}, crypt.RootKeyLen) }

func bytesOf(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/251)
	}
	return b
}

func TestTheLayoutFixesEverySizeFromThreeNumbers(t *testing.T) {
	for _, c := range []struct {
		plain, part int64
		parts       int
		stored      int64
	}{
		{0, 2 * ChunkSize, 1, HeaderSize + TagSize},
		{1, 2 * ChunkSize, 1, HeaderSize + 1 + TagSize},
		{ChunkSize, 2 * ChunkSize, 1, HeaderSize + ChunkSize + TagSize},
		{ChunkSize + 1, 2 * ChunkSize, 1, HeaderSize + ChunkSize + 1 + 2*TagSize},
		{2 * ChunkSize, 2 * ChunkSize, 1, HeaderSize + 2*ChunkSize + 2*TagSize},
		{2*ChunkSize + 1, 2 * ChunkSize, 2, HeaderSize + 2*ChunkSize + 1 + 3*TagSize},
		{5 * ChunkSize, 2 * ChunkSize, 3, HeaderSize + 5*ChunkSize + 5*TagSize},
	} {
		l, err := newLayout(c.plain, c.part, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		var sum int64
		for n := 1; n <= l.parts(); n++ {
			sum += l.partStored(n)
		}
		if l.parts() != c.parts || l.stored() != c.stored || sum != c.stored || sealedSize(c.plain) != c.stored {
			t.Errorf("%+v: %d parts, stored %d, parts add to %d, sealedSize %d", c, l.parts(), l.stored(), sum, sealedSize(c.plain))
		}
		plain, err := newLayout(c.plain, c.part, 1, false)
		if err != nil || plain.stored() != c.plain || plain.partStored(1) != min(c.plain, c.part) {
			t.Errorf("unsealed %+v: %v", c, err)
		}
	}
	for name, args := range map[string][4]int64{"negative": {-1, ChunkSize, 1, 1}, "no part size": {1, 0, 1, 1}, "not a chunk multiple": {1, ChunkSize + 1, 1, 1},
		"parts below the minimum": {3 * ChunkSize, ChunkSize, 5 << 20, 1}, "too many parts": {int64(10001) * ChunkSize, ChunkSize, 1, 1}} {
		if _, err := newLayout(args[0], args[1], args[2], args[3] == 1); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func clientSealed(t *testing.T, plain []byte, partSize int64, b Binding) ([]byte, [][]byte) {
	t.Helper()
	aead := testKey(3)
	cs, err := NewClientSealer(aead, b, int64(len(plain)), partSize)
	if err != nil {
		t.Fatal(err)
	}
	var parts [][]byte
	for n := 1; n <= cs.Parts(); n++ {
		lo := int64(n-1) * partSize
		sealed, serr := cs.SealPart(n, plain[lo:min(int64(len(plain)), lo+partSize)])
		if serr != nil || int64(len(sealed)) != cs.PartStoredSize(n) {
			t.Fatalf("part %d: %d bytes, %v", n, len(sealed), serr)
		}
		parts = append(parts, sealed)
	}
	return aead, parts
}

func TestSealedBytesOpenOnlyAsTheyWereSealed(t *testing.T) {
	b := Binding{Org: uuid.New(), Object: uuid.New(), Kind: KindSource}
	plain := bytesOf(5*ChunkSize + 99)
	aead, parts := clientSealed(t, plain, 2*ChunkSize, b)
	whole := bytes.Join(parts, nil)
	open := func(aead []byte, b Binding, size int64, stream []byte) error {
		r, err := OpenSealed(aead, b, size, bytes.NewReader(stream))
		if err != nil {
			return err
		}
		got, err := io.ReadAll(r)
		if err == nil && !bytes.Equal(got, plain) {
			return errors.New("opened to other bytes")
		}
		return err
	}
	if err := open(aead, b, int64(len(plain)), whole); err != nil {
		t.Fatalf("the sealed bytes as they were: %v", err)
	}
	flip := func(i int) []byte { c := bytes.Clone(whole); c[i] ^= 1; return c }
	swapped := bytes.Join([][]byte{parts[0], parts[2], parts[1]}, nil)
	other := b
	other.Object = uuid.New()
	otherKind := b
	otherKind.Kind = KindLog
	otherOrg := b
	otherOrg.Org = uuid.New()
	chunk := int64(ChunkSize + TagSize)
	for name, c := range map[string]struct {
		aead   []byte
		b      Binding
		size   int64
		stream []byte
	}{
		"a changed header":          {aead, b, int64(len(plain)), flip(0)},
		"a changed byte":            {aead, b, int64(len(plain)), flip(len(whole) / 2)},
		"a changed tag":             {aead, b, int64(len(plain)), flip(len(whole) - 1)},
		"cut at a chunk boundary":   {aead, b, int64(len(plain)), whole[:HeaderSize+3*chunk]},
		"cut in a chunk":            {aead, b, int64(len(plain)), whole[:len(whole)-5]},
		"only the header":           {aead, b, int64(len(plain)), whole[:HeaderSize]},
		"less than a header":        {aead, b, int64(len(plain)), whole[:5]},
		"parts in another order":    {aead, b, int64(len(plain)), swapped},
		"another key":               {testKey(4), b, int64(len(plain)), whole},
		"another object":            {aead, other, int64(len(plain)), whole},
		"another kind":              {aead, otherKind, int64(len(plain)), whole},
		"another Organization":      {aead, otherOrg, int64(len(plain)), whole},
		"a longer size than sealed": {aead, b, int64(len(plain)) + chunkSizeStep, whole},
	} {
		if err := open(c.aead, c.b, c.size, c.stream); !errors.Is(err, ErrIntegrity) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

const chunkSizeStep = 2 * ChunkSize

func TestAChunkIsSealedAsTheLastOnlyWhenItIs(t *testing.T) {
	var prefix [prefixSize]byte
	a, b, c := nonce(prefix, 3, false), nonce(prefix, 3, true), nonce(prefix, 4, false)
	if bytes.Equal(a, b) || bytes.Equal(a, c) || bytes.Equal(b, c) || len(a) != nonceSize {
		t.Errorf("nonces %x %x %x", a, b, c)
	}
}

func TestEveryObjectHasItsOwnPrefixAndTheHeaderRoundTrips(t *testing.T) {
	x, y := noncePrefix(uuid.New()), noncePrefix(uuid.New())
	if x == y {
		t.Error("two objects share a nonce prefix")
	}
	id := uuid.New()
	same := id
	first, second := noncePrefix(id), noncePrefix(same)
	if first != second {
		t.Error("the prefix of an object is not a function of the object")
	}
	var commit [commitSize]byte
	copy(commit[:], bytes.Repeat([]byte{0x5a}, commitSize))
	h := newHeader(x, commit)
	if got, c, err := parseHeader(h[:]); err != nil || got != x || c != commit {
		t.Errorf("header round trip: %v", err)
	}
	for i := range h {
		bad := h
		bad[i] ^= 0x80
		if i >= 6 && i < 6+prefixSize || i >= 16 {
			continue // a changed prefix or commitment is a valid header of another object or key; it fails to open instead
		}
		if _, _, err := parseHeader(bad[:]); !errors.Is(err, ErrIntegrity) {
			t.Errorf("byte %d changed: %v", i, err)
		}
	}
	if _, _, err := parseHeader(h[:HeaderSize-1]); !errors.Is(err, ErrIntegrity) {
		t.Errorf("a short header: %v", err)
	}
}

func TestThePartsRootDependsOnEveryPartTheirOrderAndTheCut(t *testing.T) {
	d := [][]byte{bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32), bytes.Repeat([]byte{3}, 32)}
	root := PartsRoot(ChunkSize, d)
	if len(root) != 32 || !bytes.Equal(root, PartsRoot(ChunkSize, d)) {
		t.Fatal("the root is not a stable 32 bytes")
	}
	for name, other := range map[string][]byte{
		"another cut":   PartsRoot(2*ChunkSize, d),
		"one part less": PartsRoot(ChunkSize, d[:2]),
		"reordered":     PartsRoot(ChunkSize, [][]byte{d[1], d[0], d[2]}),
		"a changed one": PartsRoot(ChunkSize, [][]byte{d[0], d[1], bytes.Repeat([]byte{4}, 32)}),
	} {
		if bytes.Equal(root, other) {
			t.Errorf("%s: the same root", name)
		}
	}
}

func TestAKeyThatIsNotTheRightSizeIsRefused(t *testing.T) {
	for _, k := range [][]byte{nil, bytesOf(crypt.RootKeyLen - 1), bytesOf(crypt.RootKeyLen + 1)} {
		if _, err := NewClientSealer(k, Binding{}, 1, 0); err == nil {
			t.Errorf("a key of %d bytes", len(k))
		}
		if _, err := OpenSealed(k, Binding{}, 1, bytes.NewReader(nil)); err == nil {
			t.Errorf("OpenSealed with a key of %d bytes", len(k))
		}
	}
	cs, err := NewClientSealer(testKey(1), Binding{Object: uuid.New()}, 10, ChunkSize)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{0, 2} {
		if _, err = cs.SealPart(n, bytesOf(10)); !errors.Is(err, ErrInvalid) {
			t.Errorf("part %d: %v", n, err)
		}
	}
	if _, err = cs.SealPart(1, bytesOf(9)); !errors.Is(err, ErrInvalid) {
		t.Errorf("a part of the wrong length: %v", err)
	}
}
