package downloads

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/importer"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// An import the disk had no room for goes on by itself once there is room.
// While the disk stays full nothing is tried, so History and alerts stay quiet.
func TestImportGoesOnOnceThereIsRoom(t *testing.T) {
	w, m, _, id, root := unseenJob(t)
	ctx := context.Background()
	const name = "Dune.Part.Two.2024.1080p.WEB.H264-HOLYARRS.mkv"
	if err := os.WriteFile(filepath.Join(root, name), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}
	w.exec(t, `UPDATE downloads SET files_seen = json_array(json_object('name', ?, 'size', 2048)), save_path = ? WHERE id = ?`, name, root, id)
	keep := func(mb int) {
		if err := importer.SaveFileRules(ctx, w.s, importer.FileRules{HoldingDays: 7, MinFreeMB: mb}, domain.System); err != nil {
			t.Fatal(err)
		}
	}
	const most = 1 << 20 // the most a person can keep free: 1 TB
	if free := importer.FreeSpace(root); free < 0 || free>>20 > most {
		t.Skip("this disk has more free space than an import can be told to keep")
	}
	keep(most)
	w.exec(t, "UPDATE slots SET state = 'downloading', last_reason = NULL WHERE id = ?", w.slotID)
	m.OnFinished(ctx, id)
	if sl := w.slot(t); sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || !importer.NoRoom(*sl.LastReason) {
		t.Fatalf("slot %s reason %v", sl.State, sl.LastReason)
	}

	clock := time.Now().UTC()
	m.Now = func() time.Time { return clock }
	events := func() (n int) {
		if err := w.s.ReadEvents().QueryRow("SELECT count(*) FROM events").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	pass := func() {
		for end := time.Now().Add(10 * time.Second); m.Rereading(id) && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
		clock = clock.Add(retryWaits[0])
		m.retryWaitingImports(ctx)
	}
	before := events()
	for range 20 {
		pass()
	}
	if n := events(); n != before || m.retried[id].tries != 0 {
		t.Fatalf("a full disk: %d new events, %d tries", n-before, m.retried[id].tries)
	}

	keep(100)
	pass()
	if sl := w.slot(t); sl.State != mediafiles.SlotInLibrary {
		t.Fatalf("slot %s reason %v", sl.State, sl.LastReason)
	}
}
