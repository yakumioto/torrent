package torrent

import (
	"testing"
	"time"

	"github.com/go-quicktest/qt"
)

// A tracker response interval is clamped to a floor so a tracker cannot make
// the client reannounce in a tight loop. The floor defaults to one minute and
// can be lowered explicitly.
func TestMinAnnounceInterval(t *testing.T) {
	var cfg ClientTrackerConfig
	qt.Check(t, qt.Equals(cfg.minAnnounceInterval(), time.Minute))
	cfg.MinAnnounceInterval = 200 * time.Millisecond
	qt.Check(t, qt.Equals(cfg.minAnnounceInterval(), 200*time.Millisecond))
}
