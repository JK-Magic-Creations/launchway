package api

import "sync"

// slots counts the requests of a protocol door that are being served, by credential, by Organization, of those with no credential
// together, and for the whole door, so that a door sheds what it cannot serve at once (the busy answer, with Retry-After) and one credential or Organization cannot take every
// goroutine and every connection of the server from the rest, nor anonymous traffic from many addresses the slots of those who
// authenticated. Nothing waits: a request that finds no slot is answered, not queued.
type slots struct {
	mu                       sync.Mutex
	total, anonymous         int
	byKey                    map[string]int
	maxTotal, maxKey, maxOrg int
	maxAnonymous             int
}

func newSlots(total, perCredential, perOrganization, anonymous int) *slots {
	return &slots{byKey: map[string]int{}, maxTotal: total, maxKey: perCredential, maxOrg: perOrganization, maxAnonymous: anonymous}
}

// What take found: room, the door full, or the share of the credential or the Organization taken.
type slotsFull int

const (
	slotsFree slotsFull = iota
	slotsDoorFull
	slotsShareTaken
)

// take counts a request against the door, its credential (the key; the address of a request with none, which anonymous says) and its
// Organization (empty for a route that names none). The release
// function undoes exactly what was counted, once; none is returned when a cap is reached, and nothing is counted.
func (s *slots) take(credential, org string, anonymous bool) (release func(), full slotsFull) {
	credentialKey, orgKey := "c\x00"+credential, "o\x00"+org
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.total >= s.maxTotal, anonymous && s.anonymous >= s.maxAnonymous:
		return nil, slotsDoorFull
	case s.byKey[credentialKey] >= s.maxKey, org != "" && s.byKey[orgKey] >= s.maxOrg:
		return nil, slotsShareTaken
	}
	if anonymous {
		s.anonymous++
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
			if anonymous {
				s.anonymous--
			}
			s.drop(credentialKey)
			if org != "" {
				s.drop(orgKey)
			}
		})
	}, slotsFree
}

func (s *slots) drop(key string) {
	if s.byKey[key]--; s.byKey[key] <= 0 {
		delete(s.byKey, key)
	}
}
