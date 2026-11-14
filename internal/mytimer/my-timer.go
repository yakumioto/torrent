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
	when   time.Time
	f      Func
	t      *time.Timer
	inited bool
	// pending is set when an update is requested while the timer callback is
	// running. The callback computes its own result from state that predates
	// such an update, so the update has to be applied when the callback
	// returns. Dropping it would lose the wakeup: the callback could return
	// the zero time, which leaves the timer disarmed with no run pending.
	pending bool
	// pendingWhen is the time requested by the update that set pending.
	pendingWhen time.Time
}

func (me *Timer) Init(first TimeValue, f Func) {
	panicif.True(me.inited)
	me.inited = true
	me.f = f
	me.when = first
	d := time.Until(first)
	if first.IsZero() {
		d = math.MaxInt64
	}
	// Should we Stop the timer if there's no initial delay set? We can't update the timer
	// externally unless we know if the timer is scheduled.
	me.t = time.AfterFunc(d, me.innerCallback)
}

func (me *Timer) update(when time.Time) {
	me.mu.Lock()
	defer me.mu.Unlock()
	// Avoid hammering the scheduler with changes. I think this will work, and is probably cheaper
	// than avoiding our object's lock. Once the timer has fired, me.when is in the past, so this
	// only elides the update while the timer is still armed for that time. An update for the
	// time that has just elapsed still has to be applied.
	if me.when.After(time.Now()) && when.Equal(me.when) {
		return
	}
	if !me.t.Stop() {
		// Timer callback might be active.
		if !me.when.IsZero() {
			// The timer already fired, and its callback resets the timer when it
			// returns. Remember the update so that it is applied then, instead
			// of dropping it and possibly leaving the timer with no run pending.
			me.pending = true
			me.pendingWhen = when
			return
		}
	}
	// The timer is disarmed or was armed for a different time, so this update
	// takes over the schedule and no pending update is left to apply.
	me.pending = false
	me.reset(when)
}

func (me *Timer) reset(when time.Time) {
	me.when = when
	if !me.when.IsZero() {
		panicif.True(me.t.Reset(time.Until(me.when)))
	}
}
func (me *Timer) When() time.Time {
	me.mu.RLock()
	defer me.mu.RUnlock()
	return me.when
}

func (me *Timer) innerCallback() {
	panicif.True(me.when.IsZero())
	panicif.True(time.Now().Before(me.when))
	// Nobody else can set it while we're running (when is non-zero and the timer has fired
	// already).
	when := me.f()
	me.mu.Lock()
	if me.pending {
		pending := me.pendingWhen
		me.pending = false
		// The update was requested while the callback was running. It and the
		// callback's own result are both schedules computed from the same
		// state, so keep the earlier one: a request to run earlier must not be
		// lost, and a request for no run must not displace a scheduled run.
		if !pending.IsZero() && (when.IsZero() || pending.Before(when)) {
			when = pending
		}
	}
	me.reset(when)
	me.mu.Unlock()
}

// Resets if the timer func hasn't fired.
func (me *Timer) Update(when time.Time) {
	me.update(when)
}
