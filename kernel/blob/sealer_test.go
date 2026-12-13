package blob_test

import (
	"context"
	"crypto/rand"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
)

// testSealer is a blob.Sealer for tests: a random key for each Organization, made the first time it is asked for, with an id; and
// destruction that is final.
type testSealer struct {
	mu        sync.Mutex
	keys      map[uuid.UUID][]byte
	destroyed map[uuid.UUID]bool
	made      int
	opened    int
	destroys  int
	// Err, when set, is returned by every method: a key service that is down.
	Err error
	// FailDestroy, when set, is returned by DestroyOrganizationKeys without destroying anything: a call that failed.
	FailDestroy error
	// OnDestroy, when set, is called when keys are about to be destroyed: a test looks at what is still there.
	OnDestroy func()
}

// newTestSealer makes a testSealer.
func newTestSealer() *testSealer {
	return &testSealer{keys: map[uuid.UUID][]byte{}, destroyed: map[uuid.UUID]bool{}}
}

// Calls is how many keys were made and how many were asked for again.
func (s *testSealer) Calls() (made, opened int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.made, s.opened
}

// Destroys is how many times a destruction was done.
func (s *testSealer) Destroys() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.destroys
}

// Key returns a copy of the key of the Organization, as OrganizationKey does, for a test that looks at it.
func (s *testSealer) Key(org uuid.UUID) []byte {
	key, _, err := s.OrganizationKey(context.Background(), org, "")
	if err != nil {
		return nil
	}
	return key
}

// OrganizationKey implements blob.Sealer.
func (s *testSealer) OrganizationKey(_ context.Context, org uuid.UUID, keyID string) ([]byte, string, error) {
	if s.Err != nil {
		return nil, "", s.Err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.destroyed[org] {
		return nil, "", blob.ErrKeysDestroyed
	}
	if keyID != "" && keyID != "k1" {
		return nil, "", fmt.Errorf("blobtest: there is no key %q", keyID)
	}
	k, ok := s.keys[org]
	if !ok {
		if keyID != "" {
			return nil, "", fmt.Errorf("blobtest: the Organization has no key")
		}
		k = make([]byte, blob.KeySize)
		if _, err := rand.Read(k); err != nil {
			return nil, "", fmt.Errorf("reading random bytes: %w", err)
		}
		s.keys[org] = k
		s.made++
	} else {
		s.opened++
	}
	return append([]byte(nil), k...), "k1", nil
}

// DestroyOrganizationKeys implements blob.Sealer.
func (s *testSealer) DestroyOrganizationKeys(_ context.Context, org uuid.UUID) error {
	if s.Err != nil {
		return s.Err
	}
	if s.FailDestroy != nil {
		return s.FailDestroy
	}
	if s.OnDestroy != nil {
		s.OnDestroy()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.keys[org])
	delete(s.keys, org)
	s.destroyed[org] = true
	s.destroys++
	return nil
}
