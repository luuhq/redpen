// Package events provides a lightweight in-memory pub/sub broker used to
// broadcast Server-Sent Events (SSE) to connected browsers.
package events

import "sync"

// Event describes a mutation that should be pushed to connected clients.
type Event struct {
	Type           string `json:"type"`
	RepoID         string `json:"repo_id"`
	SharedRepoPath string `json:"shared_repo_path,omitempty"`
	ThreadID       string `json:"thread_id"`
	ChangeID       string `json:"change_id"`
}

// subscriberBuffer is the number of events buffered per subscriber. Events are
// dropped for slow subscribers rather than blocking publishers.
const subscriberBuffer = 64

// Broker is a thread-safe in-memory broadcast hub.
type Broker struct {
	mu          sync.RWMutex
	subscribers map[chan Event]struct{}
}

// NewBroker constructs an empty Broker.
func NewBroker() *Broker {
	return &Broker{subscribers: make(map[chan Event]struct{})}
}

// Subscribe registers a new subscriber and returns its buffered event channel
// together with an idempotent unsubscribe function that removes and closes the
// channel.
func (b *Broker) Subscribe() (chan Event, func()) {
	ch := make(chan Event, subscriberBuffer)
	b.mu.Lock()
	if b.subscribers == nil {
		b.subscribers = make(map[chan Event]struct{})
	}
	b.subscribers[ch] = struct{}{}
	b.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			b.mu.Lock()
			if _, ok := b.subscribers[ch]; ok {
				delete(b.subscribers, ch)
				close(ch)
			}
			b.mu.Unlock()
		})
	}
	return ch, unsubscribe
}

// Publish delivers evt to every current subscriber without blocking. If a
// subscriber's buffer is full the event is dropped for that subscriber.
func (b *Broker) Publish(evt Event) {
	b.mu.RLock()
	for ch := range b.subscribers {
		select {
		case ch <- evt:
		default:
		}
	}
	b.mu.RUnlock()
}
