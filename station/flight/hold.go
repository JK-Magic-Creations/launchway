package flight

import (
	"context"

	"github.com/google/uuid"
)

// A step and the sending of what was kept of an earlier one never touch the files of one item at the same time: the item is either live,
// run by Handle, or busy, sent by Deliver.

// begins marks an item as run here, once the sending of what was kept of it has ended.
func (h *StepHandler) begins(ctx context.Context, item uuid.UUID) error {
	for {
		h.mu.Lock()
		sent := h.busy[item.String()]
		if sent == nil {
			h.live[item.String()] = true
		}
		h.mu.Unlock()
		if sent == nil {
			return nil
		}
		select {
		case <-sent:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (h *StepHandler) ends(item uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.live, item.String())
}

func (h *StepHandler) isLive(item string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.live[item]
}

// sending marks an item as sent, until done is called. It is false for an item that is run here or sent already.
func (h *StepHandler) sending(item string) (done func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.live[item] || h.busy[item] != nil {
		return nil, false
	}
	sent := make(chan struct{})
	h.busy[item] = sent
	return func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.busy, item)
		close(sent)
	}, true
}
