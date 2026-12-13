// Package events fans out server events (metrics, storage status) to live
// subscribers such as the Server-Sent Events stream (ADR-0013).
//
// Delivery is best effort: a subscriber that cannot keep up loses events
// rather than slowing down the publisher or growing memory. Every event type
// is either periodic (metrics) or a hint to re-read state (storage), so a
// lost event is repaired by the next one or by the client's own refresh.
package events

import (
	"encoding/json"
	"sync"
)

// Event is one message; Data is JSON.
type Event struct {
	Type string
	Data []byte
}

// BufferSize is the per-subscriber queue length.
const BufferSize = 8

// Hub distributes events. The zero value is not usable; call NewHub.
type Hub struct {
	mu      sync.Mutex
	subs    map[chan Event]struct{}
	max     int
	dropped uint64
	closed  bool
}

// NewHub returns a hub that accepts at most max concurrent subscribers, so a
// misbehaving client cannot pin unbounded goroutines and buffers.
func NewHub(max int) *Hub { return &Hub{subs: map[chan Event]struct{}{}, max: max} }

// Subscribe registers a subscriber. ok is false when the limit is reached.
// cancel must be called exactly once; it closes the channel.
func (h *Hub) Subscribe() (ch <-chan Event, cancel func(), ok bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed || len(h.subs) >= h.max {
		return nil, nil, false
	}
	c := make(chan Event, BufferSize)
	h.subs[c] = struct{}{}
	var once sync.Once
	return c, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if _, live := h.subs[c]; live { // Close may have closed it already
				delete(h.subs, c)
				close(c)
			}
		})
	}, true
}

// Subscribers returns the current number of subscribers (to skip building
// payloads nobody will read).
func (h *Hub) Subscribers() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Dropped returns how many deliveries were skipped because a queue was full.
func (h *Hub) Dropped() uint64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.dropped
}

// Publish marshals v once and delivers it to every subscriber without blocking.
func (h *Hub) Publish(typ string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	ev := Event{Type: typ, Data: data}
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.subs {
		select {
		case c <- ev:
		default:
			h.dropped++
		}
	}
	return nil
}

// Close ends every subscription (their channels close, so stream handlers
// return) and refuses new ones. Called before HTTP shutdown, which would
// otherwise wait for long-lived streams until its timeout.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for c := range h.subs {
		delete(h.subs, c)
		close(c)
	}
}
