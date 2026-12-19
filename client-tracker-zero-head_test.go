package torrent

import (
	"testing"
	"time"

	g "github.com/anacrolix/generics"
	"github.com/anacrolix/torrent/internal/indexed"
)

// A completed stopped announce remains in announceData with a zero When.
// It must not hide a live torrent's next regular announce on the same tracker.
func TestTrackerNextAnnounceSkipsZeroWhen(t *testing.T) {
	var d regularTrackerAnnounceDispatcher
	d.announceData.Init(torrentTrackerAnnouncerKey.Compare)
	d.announceData.SetMinRecord(torrentTrackerAnnouncerKey{})
	d.announceIndex = indexed.NewFullMappedIndex(
		&d.announceData,
		announceIndexCompare,
		nextAnnounceRecordFromPair,
		nextAnnounceMinRecord(),
	)
	const url trackerAnnouncerKey = "http://tracker.invalid/announce"
	stopped := torrentTrackerAnnouncerKey{url: url}
	stopped.ShortInfohash[0] = 1
	live := torrentTrackerAnnouncerKey{url: url}
	live.ShortInfohash[0] = 2
	d.announceData.Create(stopped, nextAnnounceInput{})
	d.announceData.Create(live, nextAnnounceInput{
		torrent: g.Some(nextAnnounceTorrentInput{}),
		nextAnnounceStateInput: nextAnnounceStateInput{
			When: time.Unix(123, 0),
		},
	})
	next := d.getTrackerNextAnnounce(url)
	if !next.Ok || next.Value.torrentTrackerAnnouncerKey != live {
		t.Fatalf("stopped zero-When record hides live announce: got %+v, want key %+v", next, live)
	}
	// With only inactive records left, the tracker must have no pending head.
	d.announceData.Delete(live)
	if next := d.getTrackerNextAnnounce(url); next.Ok {
		t.Fatalf("zero-When record selected as pending announce: %+v", next.Value)
	}
}
