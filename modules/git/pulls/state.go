package pulls

// Event is something that happens to a pull request's state.
type Event string

// The events, one for each edge of the diagram in review.md.
const (
	EventReady  Event = "ready_for_review"
	EventDraft  Event = "back_to_draft"
	EventClose  Event = "close"
	EventReopen Event = "reopen"
)

// move is the rule of one event: the state and draft mark after it, or the refusal.
type move func(state State, draft bool) (State, bool, error)

// moves holds the rule of each event.
//
//	draft:   ready -> open
//	open:    draft -> draft; close -> closed
//	queued:  nothing yet (the queue is not built; a queued pull request cannot be closed)
//	closed:  reopen -> open (the draft mark is kept)
//	merged:  nothing
func moveOf(ev Event) (move, bool) {
	m, ok := map[Event]move{
		EventReady: func(state State, draft bool) (State, bool, error) {
			if state != Open || !draft {
				return state, draft, conflict("only a draft that is open can be marked ready for review (it is %s)", describe(state, draft))
			}
			return Open, false, nil
		},
		EventDraft: func(state State, draft bool) (State, bool, error) {
			if state != Open || draft {
				return state, draft, conflict("only an open pull request that is ready can go back to draft (it is %s)", describe(state, draft))
			}
			return Open, true, nil
		},
		EventClose: func(state State, draft bool) (State, bool, error) {
			switch state {
			case Closed:
				return state, draft, conflict("the pull request is already closed")
			case Queued:
				return state, draft, conflict("take the pull request out of the merge queue before closing it")
			}
			return Closed, draft, nil
		},
		EventReopen: func(state State, draft bool) (State, bool, error) {
			if state != Closed {
				return state, draft, conflict("only a closed pull request can be reopened (it is %s)", state)
			}
			return Open, draft, nil
		},
	}[ev]
	return m, ok
}

// Next is the state and the draft mark a pull request has after an event, or the refusal in plain words. It judges only the shape of
// the life of a pull request: whether the merge gate holds is judged elsewhere, for the exact head commit (GIT-21).
func Next(state State, draft bool, ev Event) (State, bool, error) {
	if !state.Valid() {
		return state, draft, invalid("%q is not a state of a pull request", state)
	}
	if state == Merged {
		return state, draft, conflict("the pull request is already merged; open a new one or revert it")
	}
	rule, ok := moveOf(ev)
	if !ok {
		return state, draft, invalid("%q is not something that happens to a pull request", ev)
	}
	return rule(state, draft)
}

func describe(state State, draft bool) string {
	if state == Open && draft {
		return "a draft"
	}
	return string(state)
}
