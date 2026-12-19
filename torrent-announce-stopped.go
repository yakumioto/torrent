package torrent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	analog "github.com/anacrolix/log"

	"github.com/anacrolix/torrent/tracker"
)

// AnnounceStopped synchronously tells every regular tracker that this torrent
// is stopping and waits for the responses. It must be called before Drop: once
// the torrent is dropped it is no longer registered, and the final announce is
// left to the asynchronous dispatcher. A failed flush does not prevent the
// remaining trackers from being told; every failure is joined into the result.
func (t *Torrent) AnnounceStopped(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	cl := t.cl
	cl.lock()
	defer cl.unlock()
	if t.isDropped() {
		return errTorrentClosed
	}
	return cl.regularTrackerAnnounceDispatcher.announceStopped(ctx, t)
}

type stoppedAnnounceTarget struct {
	key    torrentTrackerAnnouncerKey
	req    tracker.AnnounceRequest
	client tracker.Client
	logger *slog.Logger
}

func (me *regularTrackerAnnounceDispatcher) announceStopped(ctx context.Context, t *Torrent) error {
	// Snapshot the targets while the lock is held. The lock is released around
	// each network announce, and the torrent's announce state may change in the
	// meantime.
	var targets []stoppedAnnounceTarget
	for key := range t.regularTrackerAnnounceState {
		tc, ok := me.trackerClients[key.url]
		if !ok {
			continue
		}
		if !me.announceData.ContainsKey(key) {
			// The key was forgotten as dormant: there is nothing to announce to.
			continue
		}
		targets = append(targets, stoppedAnnounceTarget{
			key:    key,
			req:    t.announceRequest(tracker.Stopped, key.ShortInfohash),
			client: tc.client,
			logger: me.logger.With("short infohash", key.ShortInfohash, "url", key.url).With(t.slogGroup()),
		})
	}
	var errs []error
	for _, target := range targets {
		key := target.key
		me.torrentClient.unlock()
		target.logger.Debug("announcing", "req", target.req)
		resp, err := target.client.Announce(ctx, target.req, me.getAnnounceOpts())
		completed := time.Now()
		me.torrentClient.lock()
		level := slog.LevelDebug
		if err != nil {
			level = analog.SlogErrorLevel(err).UnwrapOr(level)
		}
		target.logger.Log(context.Background(), level, "announced", "resp", resp, "err", err)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key.url, err))
		}
		if _, ok := me.announceStates[key]; !ok {
			// The key was forgotten while the announce was in flight.
			continue
		}
		me.updateAnnounceState(key, func(state *announceState) {
			state.Err = err
			state.lastAttemptCompleted = completed
			state.reannounce = false
			if err != nil {
				state.consecutiveFailures++
				return
			}
			state.consecutiveFailures = 0
			state.lastOk = lastAnnounceOk{
				AnnouncedEvent: target.req.Event,
				// The tracker controls this. Don't let it make us reannounce in a tight loop.
				Interval:  max(time.Duration(resp.Interval)*time.Second, me.torrentClient.config.minAnnounceInterval()),
				NumPeers:  len(resp.Peers),
				Completed: completed,
			}
			// A flushed stopped announce is terminal for this tracker: the
			// dispatcher must not follow it with a fresh Started announce while
			// the torrent is still registered.
			state.flushedStopped = true
		})
		if err == nil {
			t.addPeers(peerInfos(nil).AppendFromTracker(resp.Peers))
		}
	}
	me.updateTimer()
	return errors.Join(errs...)
}
