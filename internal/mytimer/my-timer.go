package mytimer

import (
	"math"
	"time"

	"github.com/anacrolix/missinggo/v2/panicif"
	"github.com/anacrolix/sync"
)

// Very common pattern I have in my code, a timer that coordinates resets from the callback
// function, externally, and tracks when it's due. Only one instance of the timer callback can be
// running at a time, and that callback is responsible for also returning the next delay.
type Timer struct {
	mu     sync.RWMutex
	when   TimeValue
	f      Func
	t      *time.Timer
	inited bool
	// pendingWhen is the time requested by an update that arrived while the
	// timer callback was running. The callback computes its own result from
	// state that predates such an update, so the update has to be applied when
	// the callback returns. Dropping it would lose the wakeup: the callback
	// could return the zero time, which leaves the timer disarmed with no run
	// pending. The zero time is never recorded, since a request for no run must
	// not cancel a run that is still due.
	pendingWhen TimeValue
}

func (me *Timer) Init(first TimeValue, f Func) {
	panicif.True(me.inited)
	me.inited = true
	me.f = f
	me.when = first
	d := time.Until(first.Time)
	if first.IsZero() {
		d = math.MaxInt64
	}
	// Should we Stop the timer if there's no initial delay set? We can't update the timer
	// externally unless we know if the timer is scheduled.
	me.t = time.AfterFunc(d, me.innerCallback)
}

func (me *Timer) update(when TimeValue) {
	me.mu.Lock()
	defer me.mu.Unlock()
	// Avoid hammering the scheduler with changes. I think it's cheaper to hit the Timer mutex than
	// it is to reset the timer unnecessarily. Once the timer has fired, me.when is in the past, so
	// this only elides the update while the timer is still armed for that time. An update for the
	// time that has just elapsed still has to be applied.
	if me.when.After(time.Now()) && when.Equal(me.when.Time) {
		return
	}
	if !me.t.Stop() {
		// Timer callback might be active.
		if !me.when.IsZero() {
			// The timer already fired and its callback resets the timer when it
			// returns. Remember the request instead of dropping it, so that it
			// is applied then. Otherwise the timer could be left disarmed while
			// a run is still due. Keep the earliest requested run: a request to
			// run earlier must not be lost. The zero time is not recorded, since
			// a request for no run must not cancel a run that is still due.
			if !when.IsZero() && (me.pendingWhen.IsZero() || when.Before(me.pendingWhen.Time)) {
				me.pendingWhen = when
			}
			return
		}
	}
	// The timer is disarmed or was armed for a different time, so this update
	// takes over the schedule and no pending request is left to apply.
	me.pendingWhen = TimeValue{}
	me.reset(when)
}

func (me *Timer) reset(when TimeValue) {
	me.when = when
	if !me.when.IsZero() {
		panicif.True(me.t.Reset(time.Until(me.when.Time)))
	}
}
func (me *Timer) When() TimeValue {
	me.mu.RLock()
	defer me.mu.RUnlock()
	return me.when
}

func (me *Timer) innerCallback() {
	panicif.True(me.when.IsZero())
	panicif.True(me.when.After(time.Now()))
	// Nobody else can set it while we're running (when is non-zero and the timer has fired
	// already).
	when := me.f()
	me.mu.Lock()
	if !me.pendingWhen.IsZero() {
		pending := me.pendingWhen
		me.pendingWhen = TimeValue{}
		// The request was made while the callback was running. Both it and the
		// callback's own result are schedules for the next run, so keep the
		// earlier one: a request to run earlier must not be lost, and a request
		// for no run must not displace a scheduled run.
		if when.IsZero() || pending.Before(when.Time) {
			when = pending
		}
	}
	me.reset(when)
	me.mu.Unlock()
}

// Resets if the timer func hasn't fired.
func (me *Timer) Update(when TimeValue) {
	me.update(when)
}
