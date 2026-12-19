package torrent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/go-quicktest/qt"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/internal/testutil"
)

type stoppedAnnounceEvent struct {
	event    string
	uploaded int64
}

type stoppedAnnounceResponse struct {
	Interval int64  `bencode:"interval"`
	Peers    string `bencode:"peers"`
}

// newStoppedAnnounceTracker serves regular HTTP announces. Blocked stopped
// announces wait for the client to cancel instead of answering, which lets a
// test prove that AnnounceStopped honors the caller's context.
func newStoppedAnnounceTracker(t *testing.T, blockStopped bool) (url string, events <-chan stoppedAnnounceEvent) {
	t.Helper()
	ch := make(chan stoppedAnnounceEvent, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		event := query.Get("event")
		uploaded, _ := strconv.ParseInt(query.Get("uploaded"), 10, 64)
		ch <- stoppedAnnounceEvent{event: event, uploaded: uploaded}
		if event == "stopped" && blockStopped {
			<-r.Context().Done()
			return
		}
		body, err := bencode.Marshal(stoppedAnnounceResponse{Interval: 3600})
		if err != nil {
			http.Error(w, "encode response", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/announce", ch
}

func addTrackerTestTorrent(t *testing.T, cfg *ClientConfig, trackerURL string) *Torrent {
	t.Helper()
	dir, mi := testutil.GreetingTestTorrent()
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	mi.AnnounceList = [][]string{{trackerURL}}
	cl, err := NewClient(cfg)
	qt.Assert(t, qt.IsNil(err))
	t.Cleanup(func() { _ = cl.Close() })
	to, err := cl.AddTorrent(mi)
	qt.Assert(t, qt.IsNil(err))
	return to
}

func nextStoppedAnnounceEvent(t *testing.T, events <-chan stoppedAnnounceEvent, want string) stoppedAnnounceEvent {
	t.Helper()
	timeout := time.NewTimer(10 * time.Second)
	defer timeout.Stop()
	for {
		select {
		case event := <-events:
			if event.event == want {
				return event
			}
		case <-timeout.C:
			t.Fatalf("tracker did not see a %q announce", want)
		}
	}
}

// A deletion must be able to report the torrent's final cumulative upload
// before the torrent is dropped, because a stopped announce is otherwise left
// to an asynchronous dispatcher that may run after the torrent is gone.
func TestTorrentAnnounceStoppedFlushesFinalUpload(t *testing.T) {
	trackerURL, events := newStoppedAnnounceTracker(t, false)
	cfg := TestingConfig(t)
	cfg.DisableTrackers = false
	to := addTrackerTestTorrent(t, cfg, trackerURL)
	nextStoppedAnnounceEvent(t, events, "started")

	// The announce request reads the cumulative payload counter. Make it
	// nonzero so the test proves the stopped announce reports it.
	const uploaded = int64(424242)
	to.connStats.BytesWrittenData.Add(uploaded)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	qt.Assert(t, qt.IsNil(to.AnnounceStopped(ctx)))

	stopped := nextStoppedAnnounceEvent(t, events, "stopped")
	qt.Assert(t, qt.Equals(stopped.uploaded, uploaded))

	// The flushed event is terminal: dropping the torrent afterwards must not
	// enqueue a second stopped announce for the dispatcher to send.
	to.Drop()
	select {
	case event := <-events:
		qt.Assert(t, qt.Not(qt.Equals(event.event, "stopped")), qt.Commentf("duplicate stopped announce after a flush"))
	case <-time.After(300 * time.Millisecond):
	}
}

func TestTorrentAnnounceStoppedHonorsContextDeadline(t *testing.T) {
	trackerURL, events := newStoppedAnnounceTracker(t, true)
	cfg := TestingConfig(t)
	cfg.DisableTrackers = false
	to := addTrackerTestTorrent(t, cfg, trackerURL)
	nextStoppedAnnounceEvent(t, events, "started")

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := to.AnnounceStopped(ctx)
	elapsed := time.Since(start)
	qt.Assert(t, qt.ErrorIs(err, context.DeadlineExceeded))
	qt.Assert(t, qt.IsTrue(elapsed < 2*time.Second))
	to.Drop()
}

func TestTorrentAnnounceStoppedAfterDropIsRefused(t *testing.T) {
	trackerURL, events := newStoppedAnnounceTracker(t, false)
	cfg := TestingConfig(t)
	cfg.DisableTrackers = false
	to := addTrackerTestTorrent(t, cfg, trackerURL)
	nextStoppedAnnounceEvent(t, events, "started")
	to.Drop()

	err := to.AnnounceStopped(context.Background())
	qt.Assert(t, qt.ErrorIs(err, errTorrentClosed))
}
