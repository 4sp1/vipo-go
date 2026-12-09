package app

import (
	"testing"
	"time"

	domtimer "github.com/4sp1/vipo-go/internal/domain/timer"
)

func TestTimerHubFanOut(t *testing.T) {
	hub := newTimerHub()
	defer hub.close()

	ch1, cancel1 := hub.subscribe()
	defer cancel1()
	ch2, cancel2 := hub.subscribe()
	defer cancel2()

	want := domtimer.Facts{Status: domtimer.StatusRunning}
	hub.publish(want)

	select {
	case got := <-ch1:
		if got.Status != domtimer.StatusRunning {
			t.Fatalf("sub1 got status %d", got.Status)
		}
	case <-time.After(time.Second):
		t.Fatal("sub1 got no event")
	}
	select {
	case got := <-ch2:
		_ = got
	case <-time.After(time.Second):
		t.Fatal("sub2 got no event")
	}
}

func TestTimerHubCancelStopsDelivery(t *testing.T) {
	hub := newTimerHub()
	defer hub.close()

	ch, cancel := hub.subscribe()
	cancel()
	// give the hub a beat to observe the cancellation
	time.Sleep(10 * time.Millisecond)
	hub.publish(domtimer.Facts{Status: domtimer.StatusPaused})

	select {
	case got := <-ch:
		t.Fatalf("cancelled subscriber received %+v", got)
	default:
	}
}

func TestTimerHubSlowSubscriberKeepsOrdering(t *testing.T) {
	hub := newTimerHub()
	defer hub.close()

	ch, cancel := hub.subscribe()
	defer cancel()

	first := domtimer.Facts{Status: domtimer.StatusRunning}
	second := domtimer.Facts{Status: domtimer.StatusPaused, Duration: 2}
	hub.publish(first)
	hub.publish(second)

	select {
	case got := <-ch:
		if got.Status != domtimer.StatusRunning {
			t.Fatalf("first fact not delivered in order: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no first event")
	}
	select {
	case got := <-ch:
		if got.Status != domtimer.StatusPaused {
			t.Fatalf("second fact missing: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("no second event")
	}
}
