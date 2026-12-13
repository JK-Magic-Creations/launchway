package blob

import (
	"bytes"
	"crypto/cipher"
	"errors"
	"io"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

func openAll(key []byte, b Binding, size int64, stream []byte) ([]byte, error) {
	r, err := OpenSealed(key, b, size, bytes.NewReader(stream))
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func TestTheEdgesOfTheChunkLayoutRoundTripInOnePartAndInMany(t *testing.T) {
	b := Binding{Org: uuid.New(), Object: uuid.New(), Kind: KindSource}
	for _, size := range []int{0, 1, ChunkSize - 1, ChunkSize, ChunkSize + 1, 2 * ChunkSize, 2*ChunkSize + 1, 3*ChunkSize - 1} {
		plain := bytesOf(size)
		for _, part := range []int64{ChunkSize, 2 * ChunkSize, 8 * ChunkSize} {
			key, parts := clientSealed(t, plain, part, b)
			whole := bytes.Join(parts, nil)
			if want := sealedSize(int64(size)); int64(len(whole)) != want {
				t.Fatalf("%d bytes in parts of %d: stored %d, want %d", size, part, len(whole), want)
			}
			got, err := openAll(key, b, int64(size), whole)
			if err != nil || !bytes.Equal(got, plain) {
				t.Errorf("%d bytes in parts of %d: %d bytes back, %v", size, part, len(got), err)
			}
		}
	}
}

func TestAnEmptyObjectIsOneSealedEmptyChunkAndCannotBeTakenForAnother(t *testing.T) {
	b := Binding{Org: uuid.New(), Object: uuid.New(), Kind: KindSource}
	key, parts := clientSealed(t, nil, ChunkSize, b)
	whole := bytes.Join(parts, nil)
	if len(whole) != HeaderSize+TagSize {
		t.Fatalf("an empty object is %d bytes", len(whole))
	}
	if got, err := openAll(key, b, 0, whole); err != nil || len(got) != 0 {
		t.Errorf("opened: %d bytes, %v", len(got), err)
	}
	if _, err := openAll(key, b, 0, whole[:HeaderSize]); !errors.Is(err, ErrIntegrity) {
		t.Errorf("an empty object with its chunk cut off: %v", err)
	}
	if _, err := openAll(key, b, 1, whole); !errors.Is(err, ErrIntegrity) {
		t.Errorf("an empty object read as a one-byte one: %v", err)
	}
}

func TestChunksCannotBeTruncatedReorderedDuplicatedOrAppended(t *testing.T) {
	b := Binding{Org: uuid.New(), Object: uuid.New(), Kind: KindSource}
	plain := bytesOf(3*ChunkSize + 10)
	key, parts := clientSealed(t, plain, 8*ChunkSize, b)
	whole := parts[0]
	chunk := ChunkSize + TagSize
	at := func(i int) []byte { return whole[HeaderSize+i*chunk : min(len(whole), HeaderSize+(i+1)*chunk)] }
	join := func(cs ...[]byte) []byte { return append(bytes.Clone(whole[:HeaderSize]), bytes.Join(cs, nil)...) }
	for name, stream := range map[string][]byte{
		"the last chunk cut in the middle": whole[:len(whole)-5],
		"the last chunk gone":              whole[:HeaderSize+3*chunk],
		"two chunks gone":                  whole[:HeaderSize+2*chunk],
		"chunks one and two swapped":       join(at(0), at(2), at(1), at(3)),
		"the first chunk twice":            join(at(0), at(0), at(1), at(2)),
		"a chunk duplicated in the middle": join(at(0), at(1), at(1), at(3)),
		"the last chunk twice":             join(at(0), at(1), at(2), at(3), at(3)),
		"the last chunk in the middle":     join(at(0), at(3), at(2), at(1)),
		"bytes added after the end":        append(bytes.Clone(whole), 0),
	} {
		if got, err := openAll(key, b, int64(len(plain)), stream); !errors.Is(err, ErrIntegrity) {
			t.Errorf("%s: %d bytes back, %v", name, len(got), err)
		}
	}
}

func TestAnObjectOpensOnlyWithTheKeyThatSealedIt(t *testing.T) {
	b := Binding{Org: uuid.New(), Object: uuid.New(), Kind: KindSource}
	plain := bytesOf(ChunkSize + 5)
	key, parts := clientSealed(t, plain, 2*ChunkSize, b)
	whole := parts[0]
	_, err := openAll(testKey(77), b, int64(len(plain)), whole)
	if !errors.Is(err, ErrIntegrity) {
		t.Errorf("another Organization's key: %v", err)
	}
	for i := 16; i < HeaderSize; i += 9 {
		bad := bytes.Clone(whole)
		bad[i] ^= 1
		if _, err = openAll(key, b, int64(len(plain)), bad); !errors.Is(err, ErrIntegrity) {
			t.Errorf("a changed commitment (byte %d): %v", i, err)
		}
	}
	other := b
	other.Object = uuid.New()
	if _, err = openAll(key, other, int64(len(plain)), whole); !errors.Is(err, ErrIntegrity) {
		t.Errorf("another object's id: %v", err)
	}
}

func TestEveryObjectHasAKeyAndACommitmentOfItsOwn(t *testing.T) {
	org := testKey(5)
	b := Binding{Org: uuid.New(), Object: uuid.New(), Kind: KindSource}
	_, c1, err := objectKeys(org, b)
	if err != nil {
		t.Fatal(err)
	}
	_, again := mustKeys(t, org, b)
	if c1 != again {
		t.Error("the derivation is not a function of its inputs")
	}
	seen := map[[commitSize]byte]string{c1: "first"}
	for name, mod := range map[string]func(*Binding){
		"another object":       func(x *Binding) { x.Object = uuid.New() },
		"another kind":         func(x *Binding) { x.Kind = KindLog },
		"another Organization": func(x *Binding) { x.Org = uuid.New() },
	} {
		x := b
		mod(&x)
		_, c, derr := objectKeys(org, x)
		if derr != nil {
			t.Fatal(derr)
		}
		if prev, dup := seen[c]; dup {
			t.Errorf("%s has the commitment of %s", name, prev)
		}
		seen[c] = name
	}
	if _, c := mustKeys(t, testKey(6), b); seen[c] != "" {
		t.Error("another key of the Organization gives the same commitment")
	}
	a1, _ := mustKeys(t, org, b)
	x := b
	x.Object = uuid.New()
	a2, _ := mustKeys(t, org, x)
	n := make([]byte, nonceSize)
	if bytes.Equal(a1.Seal(nil, n, []byte("same"), nil), a2.Seal(nil, n, []byte("same"), nil)) {
		t.Error("two objects seal the same bytes the same way under the same nonce: they share a key")
	}
}

// objectKeys is the cipher and the commitment of an object sealed under a root key, as the key service derives them for the
// binding this part gives it.
func objectKeys(root []byte, b Binding) (cipher.AEAD, [commitSize]byte, error) {
	k, err := crypt.DeriveObjectKey(root, b.AAD())
	if err != nil {
		return nil, [commitSize]byte{}, err
	}
	return k.AEAD(), k.Commitment(), nil
}

func mustKeys(t *testing.T, orgKey []byte, b Binding) (cipher.AEAD, [commitSize]byte) {
	t.Helper()
	aead, commit, err := objectKeys(orgKey, b)
	if err != nil {
		t.Fatal(err)
	}
	return aead, commit
}
