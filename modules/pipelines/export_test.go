package pipelines

// ByteStore and ObjectRead are the module's view of the bytes of its steps, for the tests that stand a store of their own in place of the
// kernel's.
type (
	ByteStore  = byteStore
	ObjectRead = objectRead
)

// ModuleWith is the module with a store of its own for the bytes of its steps.
func ModuleWith(s ByteStore) Module { return Module{store: s} }

// UseByteStore gives the work on Flights a store of its own for the bytes of its steps.
func (f *Flights) UseByteStore(s ByteStore) *Flights {
	f.blobs = s
	return f
}
