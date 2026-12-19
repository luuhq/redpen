package events

import (
	"testing"
	"time"
)

func TestBrokerDeliversToAllSubscribers(t *testing.T) {
	broker := NewBroker()
	ch1, unsub1 := broker.Subscribe()
	defer unsub1()
	ch2, unsub2 := broker.Subscribe()
	defer unsub2()

	want := Event{Type: "thread_created", RepoID: "repo-1", ThreadID: "thread-1", ChangeID: "change-1"}
	broker.Publish(want)

	for i, ch := range []chan Event{ch1, ch2} {
		select {
		case got := <-ch:
			if got != want {
				t.Fatalf("subscriber %d got %+v, want %+v", i, got, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("subscriber %d did not receive event", i)
		}
	}
}

func TestBrokerUnsubscribeStopsDeliveryAndIsIdempotent(t *testing.T) {
	broker := NewBroker()
	ch, unsubscribe := broker.Subscribe()
	unsubscribe()
	unsubscribe()

	broker.Publish(Event{Type: "repo_updated", RepoID: "repo-1"})

	if _, ok := <-ch; ok {
		t.Fatal("expected channel to be closed after unsubscribe")
	}
}

func TestBrokerPublishDoesNotBlockOnSlowSubscriber(t *testing.T) {
	broker := NewBroker()
	_, unsubscribe := broker.Subscribe()
	defer unsubscribe()

	done := make(chan struct{})
	go func() {
		for i := 0; i < subscriberBuffer*4; i++ {
			broker.Publish(Event{Type: "comment_added", ThreadID: "t"})
		}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Publish blocked on a slow subscriber")
	}
}

func TestBrokerConcurrentPublishAndSubscribe(t *testing.T) {
	broker := NewBroker()
	done := make(chan struct{})

	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			broker.Publish(Event{Type: "thread_updated", ThreadID: "t"})
		}
	}()

	for i := 0; i < 50; i++ {
		_, unsub := broker.Subscribe()
		unsub()
	}
	<-done
}
