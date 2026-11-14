package mytimer

import (
	"sync/atomic"
	"testing"
	"time"
)

// The timer callback may be running when an update is requested. The update must not be lost,
// otherwise the timer can be left disarmed while a run is still due.

func TestUpdateDuringCallbackIsNotLost(t *testing.T) {
	var timer Timer
	firstEntered := make(chan struct{})
	release := make(chan struct{})
	fired := make(chan struct{}, 8)
	var calls atomic.Int32
	timer.Init(time.Now(), func() time.Time {
		if calls.Add(1) == 1 {
			close(firstEntered)
			<-release
			// The callback asks for no further run.
			return time.Time{}
		}
		fired <- struct{}{}
		return time.Now().Add(time.Hour)
	})
	<-firstEntered
	timer.Update(time.Now().Add(50 * time.Millisecond))
	close(release)
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("the update during the callback was lost")
	}
}

func TestUpdateDuringCallbackTakesPrecedence(t *testing.T) {
	var timer Timer
	firstEntered := make(chan struct{})
	release := make(chan struct{})
	fired := make(chan time.Time, 8)
	var calls atomic.Int32
	timer.Init(time.Now(), func() time.Time {
		if calls.Add(1) == 1 {
			close(firstEntered)
			<-release
			// The callback asks for a run far in the future.
			return time.Now().Add(time.Hour)
		}
		fired <- timer.When()
		return time.Now().Add(time.Hour)
	})
	<-firstEntered
	updateAt := time.Now().Add(50 * time.Millisecond)
	timer.Update(updateAt)
	close(release)
	select {
	case when := <-fired:
		if !when.Equal(updateAt) {
			t.Fatalf("the update during the callback was not applied: scheduled time = %v, want %v", when, updateAt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the update during the callback was lost")
	}
}

func TestZeroUpdateDuringCallbackDoesNotCancelRun(t *testing.T) {
	var timer Timer
	firstEntered := make(chan struct{})
	release := make(chan struct{})
	fired := make(chan struct{}, 8)
	var calls atomic.Int32
	timer.Init(time.Now(), func() time.Time {
		if calls.Add(1) == 1 {
			close(firstEntered)
			<-release
			// The callback asks for a run.
			return time.Now().Add(50 * time.Millisecond)
		}
		fired <- struct{}{}
		return time.Now().Add(time.Hour)
	})
	<-firstEntered
	// A request for no run must not cancel the run the callback scheduled.
	timer.Update(time.Time{})
	close(release)
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("the run scheduled by the callback was cancelled")
	}
}

func TestUpdateDuringCallbackDoesNotDelayEarlierRun(t *testing.T) {
	var timer Timer
	firstEntered := make(chan struct{})
	release := make(chan struct{})
	fired := make(chan struct{}, 8)
	var calls atomic.Int32
	timer.Init(time.Now(), func() time.Time {
		if calls.Add(1) == 1 {
			close(firstEntered)
			<-release
			// The callback asks for a run sooner than the update below.
			return time.Now().Add(50 * time.Millisecond)
		}
		fired <- struct{}{}
		return time.Now().Add(time.Hour)
	})
	<-firstEntered
	timer.Update(time.Now().Add(time.Hour))
	close(release)
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		t.Fatal("the run scheduled by the callback was delayed")
	}
}

func TestUpdateWhileArmedApplies(t *testing.T) {
	var timer Timer
	fired := make(chan time.Time, 8)
	timer.Init(time.Now().Add(time.Hour), func() time.Time {
		fired <- timer.When()
		return time.Now().Add(time.Hour)
	})
	updateAt := time.Now().Add(50 * time.Millisecond)
	timer.Update(updateAt)
	select {
	case when := <-fired:
		if !when.Equal(updateAt) {
			t.Fatalf("the update was not applied: scheduled time = %v, want %v", when, updateAt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the update was not applied")
	}
}
