package api

import "sync"

// slots counts the requests of a protocol door that are being served, by credential, by Organization and for the whole door, so that a
// door sheds what it cannot serve at once (the busy answer, with Retry-After) and one credential or Organization cannot take every
// goroutine and every connection of the server from the rest. Nothing waits: a request that finds no slot is answered, not queued.
type slots struct {
	mu                       sync.Mutex
	total                    int
	byKey                    map[string]int
	maxTotal, maxKey, maxOrg int
}

func newSlots(total, perCredential, perOrganization int) *slots {
	return &slots{byKey: map[string]int{}, maxTotal: total, maxKey: perCredential, maxOrg: perOrganization}
}

// take counts a request against the door, its credential (the key) and its Organization (empty for a route that names none). The release
// function undoes exactly what was counted, once; none is returned when a cap is reached, and nothing is counted.
func (s *slots) take(credential, org string) (release func(), ok bool) {
	credentialKey, orgKey := "c\x00"+credential, "o\x00"+org
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.total >= s.maxTotal, s.byKey[credentialKey] >= s.maxKey, org != "" && s.byKey[orgKey] >= s.maxOrg:
		return nil, false
	}
	s.total++
	s.byKey[credentialKey]++
	if org != "" {
		s.byKey[orgKey]++
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.total--
			s.drop(credentialKey)
			if org != "" {
				s.drop(orgKey)
			}
		})
	}, true
}

func (s *slots) drop(key string) {
	if s.byKey[key]--; s.byKey[key] <= 0 {
		delete(s.byKey, key)
	}
}
