package events

import (
	"sync"
	"testing"
)

func TestFanOutLimitAndDrop(t *testing.T) {
	h := NewHub(2)
	a, cancelA, ok := h.Subscribe()
	if !ok {
		t.Fatal("first subscribe refused")
	}
	b, cancelB, _ := h.Subscribe()
	if _, _, ok := h.Subscribe(); ok {
		t.Fatal("limit not enforced")
	}
	if err := h.Publish("metrics", map[string]int{"x": 1}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []<-chan Event{a, b} {
		ev := <-c
		if ev.Type != "metrics" || string(ev.Data) != `{"x":1}` {
			t.Fatalf("event %+v", ev)
		}
	}
	// A slow subscriber loses events instead of blocking the publisher.
	for i := 0; i < BufferSize+5; i++ {
		_ = h.Publish("metrics", i)
	}
	if h.Dropped() != 2*5 {
		t.Fatalf("dropped = %d", h.Dropped())
	}
	cancelA()
	cancelA() // idempotent
	if _, open := <-a; open {
		// drain buffered events until closed
		for range a {
		}
	}
	if h.Subscribers() != 1 {
		t.Fatalf("subscribers = %d", h.Subscribers())
	}
	if _, _, ok := h.Subscribe(); !ok {
		t.Fatal("slot not released")
	}
	cancelB()
}

func TestConcurrentPublishAndCancel(t *testing.T) {
	h := NewHub(64)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, cancel, ok := h.Subscribe()
			if !ok {
				return
			}
			go func() {
				for range c {
				}
			}()
			for j := 0; j < 50; j++ {
				_ = h.Publish("x", j)
			}
			cancel()
		}()
	}
	wg.Wait()
	if h.Subscribers() != 0 {
		t.Fatalf("leaked subscribers: %d", h.Subscribers())
	}
}

func TestCloseEndsSubscriptions(t *testing.T) {
	h := NewHub(4)
	c, cancel, _ := h.Subscribe()
	h.Close()
	if _, open := <-c; open {
		t.Fatal("channel not closed")
	}
	cancel() // after Close: must not panic (double close)
	if _, _, ok := h.Subscribe(); ok {
		t.Fatal("subscribe after Close accepted")
	}
	if err := h.Publish("x", 1); err != nil {
		t.Fatal(err)
	}
}
