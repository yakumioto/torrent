package torrent

import (
	"testing"

	"github.com/go-quicktest/qt"

	"github.com/anacrolix/torrent/bencode"
	"github.com/anacrolix/torrent/metainfo"
)

// newPieceOrderTestTorrent adds a torrent whose info has numPieces pieces, all
// incomplete according to storage and at priority none, so nothing asks for any
// of them yet. storageClient comes from request-strategy-impls_test.go and
// reports completion as known, which is what lets a piece enter the request
// order at all.
func newPieceOrderTestTorrent(t *testing.T, numPieces int) *Torrent {
	t.Helper()
	info := metainfo.Info{
		PieceLength: 1 << 16,
		Pieces:      make([]byte, numPieces*20),
		Files:       []metainfo.FileInfo{{Path: []string{"data"}, Length: int64(numPieces) << 16}},
	}
	infoBytes, err := bencode.Marshal(info)
	qt.Assert(t, qt.IsNil(err))
	cl, err := NewClient(TestingConfig(t))
	qt.Assert(t, qt.IsNil(err))
	t.Cleanup(func() { cl.Close() })
	tt, _ := cl.AddTorrentOpt(AddTorrentOpts{
		InfoBytes: infoBytes,
		InfoHash:  metainfo.HashBytes(infoBytes),
		Storage:   &storageClient{},
	})
	qt.Assert(t, qt.IsNotNil(tt.Info()), qt.Commentf("info should be set synchronously"))
	t.Cleanup(tt.Drop)
	return tt
}

func TestPieceRequestOrderSkipsPiecesNobodyAskedFor(t *testing.T) {
	const numPieces = 64
	tt := newPieceOrderTestTorrent(t, numPieces)

	order := tt.getPieceRequestOrder()
	qt.Assert(t, qt.IsNotNil(order))
	if got := order.Len(); got != 0 {
		t.Fatalf("request order has %d entries for pieces at priority none, want 0", got)
	}

	// Asking for a range inserts only those pieces.
	tt.DownloadPieces(3, 7)
	if got := order.Len(); got != 4 {
		t.Fatalf("request order has %d entries after DownloadPieces(3, 7), want 4", got)
	}
	for _, index := range []int{2, 3, 4, 5, 6, 7, 8} {
		present := order.Get(tt.pieceRequestOrderKey(index)).Ok
		if want := index >= 3 && index < 7; present != want {
			t.Errorf("piece %d in request order = %v, want %v", index, present, want)
		}
	}

	// Cancelling drops them again, without touching pieces that still have a
	// reason to be there.
	tt.DownloadPieces(10, 12)
	tt.CancelPieces(3, 5)
	if got := order.Len(); got != 4 {
		t.Fatalf("request order has %d entries after cancel and a new range, want 4", got)
	}
	if order.Get(tt.pieceRequestOrderKey(3)).Ok {
		t.Error("cancelled piece 3 is still in the request order")
	}
	if !order.Get(tt.pieceRequestOrderKey(10)).Ok {
		t.Error("piece 10 was not added to the request order")
	}
}

func TestPieceRequestOrderFollowsPiecePriority(t *testing.T) {
	tt := newPieceOrderTestTorrent(t, 8)
	order := tt.getPieceRequestOrder()

	// Setting a piece's priority makes it requestable, so it must be in the
	// order; dropping it again must remove it.
	tt.Piece(2).SetPriority(PiecePriorityNormal)
	if !order.Get(tt.pieceRequestOrderKey(2)).Ok {
		t.Error("piece 2 with normal priority is not in the request order")
	}
	for _, index := range []int{0, 1, 3} {
		if order.Get(tt.pieceRequestOrderKey(index)).Ok {
			t.Errorf("piece %d is in the request order without being asked for", index)
		}
	}
	tt.Piece(2).SetPriority(PiecePriorityNone)
	if order.Get(tt.pieceRequestOrderKey(2)).Ok {
		t.Error("piece 2 after being cancelled is still in the request order")
	}
}

// pieces that storage already reports complete are not requestable either;
// they must not hold an order entry of their own.
func TestPieceRequestOrderSkipsCompletedPieces(t *testing.T) {
	info := metainfo.Info{
		PieceLength: 1 << 16,
		Pieces:      make([]byte, 16*20),
		Files:       []metainfo.FileInfo{{Path: []string{"data"}, Length: 16 << 16}},
	}
	infoBytes, err := bencode.Marshal(info)
	qt.Assert(t, qt.IsNil(err))
	cl, err := NewClient(TestingConfig(t))
	qt.Assert(t, qt.IsNil(err))
	t.Cleanup(func() { cl.Close() })
	tt, _ := cl.AddTorrentOpt(AddTorrentOpts{
		InfoBytes: infoBytes,
		InfoHash:  metainfo.HashBytes(infoBytes),
		Storage:   &storageClient{completed: 16},
	})
	qt.Assert(t, qt.IsNotNil(tt.Info()))
	t.Cleanup(tt.Drop)

	if got := tt.getPieceRequestOrder().Len(); got != 0 {
		t.Fatalf("request order has %d entries for a fully complete torrent, want 0", got)
	}
}
