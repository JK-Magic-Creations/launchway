package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Open reads an object through the control plane: length bytes from offset (a negative length reads to the end). What is
// returned depends on how the object is sealed:
//
//   - a hosted-sealed object is opened here: the reader gives the plaintext, every chunk authenticated; a read of the whole
//     object also checks the object's digest at the end, and a read of a range checks the chunks it touches.
//   - an object sealed by its uploader, or an object of a kind that is not encrypted, is given as stored: for an unencrypted
//     object that is the content, for a client-sealed one the sealed stream, which only its uploader can open. Offset and length
//     then count stored bytes. A read of the whole object checks its digest at the end; a range is not checked (nothing in the
//     stored bytes can say, and the digest covers the whole).
//
// An error in the digest or in a tag is ErrIntegrity, and arrives from Read, at the point the bytes cannot be trusted.
func (s *Service) Open(ctx context.Context, scope tenancy.Scope, id uuid.UUID, offset, length int64) (io.ReadCloser, error) {
	if offset < 0 {
		return nil, fmt.Errorf("%w: a negative offset", ErrInvalid)
	}
	o, err := s.Get(ctx, scope, id)
	if err != nil {
		return nil, err
	}
	s.noteUse(scope, o) // a read writes no row: the use is written with the others by the next sweep
	spec, ok := s.cfg.Stores.get(o.Store)
	if !ok {
		return nil, fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, o.Store)
	}
	if !spec.carries() {
		return nil, fmt.Errorf("%w: %q", ErrNeedsDirect, spec.ID)
	}
	if o.SealMode == sealHosted {
		return s.openHosted(ctx, scope, spec, o, offset, length)
	}
	return s.openStored(ctx, spec, o, offset, length)
}

func (o Object) layout() (layout, error) {
	return newLayout(o.PlainSize, o.PartSize, 1, o.SealMode != sealNone)
}

// openStored gives the stored bytes, verified when the whole object is read.
func (s *Service) openStored(ctx context.Context, spec StoreSpec, o Object, offset, length int64) (io.ReadCloser, error) {
	whole := offset == 0 && (length < 0 || length >= o.Size)
	if offset >= o.Size {
		return io.NopCloser(bytes.NewReader(nil)), nil
	}
	src, err := s.openAtStore(ctx, spec, o.storeKey, offset, length)
	if err != nil {
		return nil, err
	}
	if !whole {
		return src, nil
	}
	return s.verified(src, o)
}

// verified wraps a read of the whole stored object so that its end checks the digest.
func (*Service) verified(src io.ReadCloser, o Object) (io.ReadCloser, error) {
	lay, err := o.layout()
	if err != nil {
		return nil, errCloseWith(src, err)
	}
	v := &digestReader{src: src, want: o.Checksum, alg: o.ChecksumAlg, lay: lay, size: o.Size, cur: sha256.New()}
	return v, nil
}

func errCloseWith(c io.Closer, err error) error {
	if cerr := c.Close(); cerr != nil {
		return fmt.Errorf("%w (and closing: %w)", err, cerr)
	}
	return err
}

// digestReader hashes what passes through it, a part at a time for an object written in parts, and compares the result with the
// object's digest at the end of the stream.
type digestReader struct {
	src     io.ReadCloser
	want    []byte
	alg     string
	lay     layout
	size    int64
	cur     hash.Hash
	digests [][]byte
	read    int64
	part    int // parts whose digest is complete
	err     error
}

func (d *digestReader) Read(p []byte) (int, error) {
	if d.err != nil {
		return 0, d.err
	}
	n, err := d.src.Read(p)
	d.feed(p[:n])
	if err == io.EOF {
		if verr := d.finish(); verr != nil {
			d.err = verr
			return n, verr
		}
	}
	return n, err
}

// feed hashes bytes, closing a part's hash at each boundary of the layout.
func (d *digestReader) feed(b []byte) {
	for len(b) > 0 {
		left := d.lay.partStored(d.part+1) - (d.read - d.partStart())
		if d.alg == AlgSHA256 || d.part+1 >= d.lay.parts() {
			left = int64(len(b))
		}
		take := min(int64(len(b)), left)
		d.cur.Write(b[:take])
		b = b[take:]
		d.read += take
		if d.alg == AlgSHA256Parts && d.part+1 < d.lay.parts() && d.read == d.partStart()+d.lay.partStored(d.part+1) {
			d.digests, d.cur = append(d.digests, d.cur.Sum(nil)), sha256.New()
			d.part++
		}
	}
}

func (d *digestReader) partStart() int64 {
	var at int64
	for n := 1; n <= d.part; n++ {
		at += d.lay.partStored(n)
	}
	return at
}

func (d *digestReader) finish() error {
	if d.read != d.size {
		return fmt.Errorf("%w: the object has %d bytes, not %d", ErrIntegrity, d.read, d.size)
	}
	sum := d.cur.Sum(nil)
	if d.alg == AlgSHA256Parts {
		sum = PartsRoot(d.lay.partSize, append(d.digests, sum))
	}
	if !bytes.Equal(sum, d.want) {
		return fmt.Errorf("%w: the object does not have the digest it was committed with", ErrIntegrity)
	}
	return nil
}

func (d *digestReader) Close() error { return d.src.Close() }

// openHosted opens a hosted-sealed object: the plaintext of a range.
func (s *Service) openHosted(ctx context.Context, scope tenancy.Scope, spec StoreSpec, o Object, offset, length int64) (io.ReadCloser, error) {
	lay, err := o.layout()
	if err != nil {
		return nil, err
	}
	sl, err := s.openSealer(ctx, scope, o.Kind, o.ID, o.keyVersion, lay)
	if err != nil {
		return nil, err
	}
	end := o.PlainSize
	if length >= 0 {
		end = min(end, offset+length)
	}
	if (offset >= o.PlainSize && (o.PlainSize != 0 || offset != 0)) || (end <= offset && o.PlainSize != 0) {
		return io.NopCloser(bytes.NewReader(nil)), nil
	}
	whole := offset == 0 && end == o.PlainSize
	if whole {
		return s.openHostedWhole(ctx, spec, o, sl)
	}
	first, last := offset/ChunkSize, (end-1)/ChunkSize
	at := HeaderSize + first*(ChunkSize+TagSize)
	src, err := s.openAtStore(ctx, spec, o.storeKey, at, (last-first+1)*(ChunkSize+TagSize))
	if err != nil {
		return nil, err
	}
	return &openReader{src: src, s: sl, next: first, skip: offset - first*ChunkSize, remain: end - offset}, nil
}

// openHostedWhole reads the whole sealed stream, checking its digest and its header, and gives the plaintext.
func (s *Service) openHostedWhole(ctx context.Context, spec StoreSpec, o Object, sl *sealer) (io.ReadCloser, error) {
	raw, err := s.openAtStore(ctx, spec, o.storeKey, 0, -1)
	if err != nil {
		return nil, err
	}
	checked, err := s.verified(raw, o)
	if err != nil {
		return nil, err
	}
	var hdr [HeaderSize]byte
	if _, err = io.ReadFull(checked, hdr[:]); err != nil {
		return nil, errCloseWith(checked, readFailed(err, "reading the header"))
	}
	if err = sl.checkHeader(hdr[:]); err != nil {
		return nil, errCloseWith(checked, err)
	}
	return &openReader{src: checked, s: sl, remain: -1, whole: true, wantPlain: o.PlainSize}, nil
}

// openAtStore opens a read at the store. The read as a whole is bounded by the time a part may take to move; the bound ends when
// the reader is closed, not when this function returns, since the bytes are still to come.
func (s *Service) openAtStore(ctx context.Context, spec StoreSpec, key string, offset, length int64) (io.ReadCloser, error) {
	rctx, cancel := context.WithTimeout(ctx, s.cfg.PartTimeout)
	r, err := spec.Store.Open(rctx, key, offset, length)
	if err != nil {
		cancel()
		if errors.Is(err, store.ErrNotFound) {
			err = &missingAt{key: key, error: fmt.Errorf("%w: %w", errContentMissing, err)}
		}
		return nil, fmt.Errorf("opening the object at the store: %w", err)
	}
	return &cancelCloser{ReadCloser: storeReader{r}, cancel: cancel}, nil
}

// cancelCloser ends the deadline of a read when the read is closed.
type cancelCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}
