package crypt

import "github.com/google/uuid"

// SealedBytes is the bytes of each value, for the one statement that writes many sealed values at once from a list (the generated
// code cannot give such a parameter the type of the column). The database CHECK of the column still holds each value's shape.
func SealedBytes(values []Sealed) [][]byte {
	out := make([][]byte, len(values))
	for i, v := range values {
		out[i] = v.b
	}
	return out
}

// IsWarm says the Organization's keys are in memory with at least the life Warm leaves them (half a TTL), so that sealing and
// opening with its active keys will not read the store or call the key service for that long. A caller that is about to open a
// transaction checks it, and calls Warm first when it is false.
func (s *Service) IsWarm(org uuid.UUID) bool {
	if s.cache.isDead(org) {
		return true // nothing will be read for it: the call will fail at once
	}
	e, fresh := s.cache.get(org)
	if e == nil || !fresh {
		return false
	}
	return s.cache.lasts(e, s.cache.margin(), e.activeIDs())
}
