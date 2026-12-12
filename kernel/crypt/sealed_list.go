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

// IsWarm says the Organization's keys are in memory and fresh, so that sealing and opening for it will not read the store or call the
// key service. A caller that is about to open a transaction checks it, and calls Warm first when it is false.
func (s *Service) IsWarm(org uuid.UUID) bool {
	if s.cache.isDead(org) {
		return true // nothing will be read for it: the call will fail at once
	}
	e, fresh := s.cache.get(org)
	if e == nil || !fresh {
		return false
	}
	e.unwrapping.Lock()
	defer e.unwrapping.Unlock()
	for id, rec := range e.records {
		if rec.State == StateDestroyed {
			continue
		}
		if _, ok := s.cache.keyOf(e, id); !ok {
			return false
		}
	}
	return true
}
