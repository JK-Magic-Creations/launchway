package mask

// Hide is err as it may be written to a log: its text has the values masked. It unwraps to err, so what looks into the chain sees the
// same errors.
func (m *Masker) Hide(err error) error { return hidden{err: err, m: m} }

type hidden struct {
	err error
	m   *Masker
}

func (h hidden) Error() string { return h.m.Mask(h.err.Error()) }

func (h hidden) Unwrap() error { return h.err }
