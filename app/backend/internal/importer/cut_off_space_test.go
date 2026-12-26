package importer

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// cutWorld is a finished download on a disk that has room for its files once,
// so half a copy beside them is already too much.
type cutWorld struct {
	name    string
	s       *database.Store
	dlID    int64
	dl, lib string
}

func cutWorlds(t *testing.T) []cutWorld {
	t.Helper()
	m := setup(t)
	sh := showSetup(t, []int{1, 2}, ep(1), ep(2))
	al := albumSetup(t, 1, "01 - Dawn.flac", "02 - Glass River.flac", "03 - Night Train.flac")
	return []cutWorld{{"movie", m.s, m.dlID, m.dl, m.lib}, {"show", sh.s, sh.dlID, sh.dl, sh.lib}, {"album", al.s, al.dlID, al.dl, al.lib}}
}

// parts lists the half copies under the Library folder.
func (w cutWorld) parts(t *testing.T) []string {
	t.Helper()
	var out []string
	if err := filepath.WalkDir(w.lib, func(p string, e fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".part") {
			out = append(out, p)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func noLink(string, string) error { return &os.LinkError{Op: "link", Err: syscall.EXDEV} }

// cut runs the import and stops it in the middle of its first copy, the way a
// killed app does: nothing after the copy runs, and the half copy stays.
func (w cutWorld) cut(t *testing.T) {
	t.Helper()
	defer func() {
		if r := recover(); r != "killed" {
			t.Fatalf("the import was not cut off: %v", r)
		}
	}()
	im := &Importer{Store: w.s, Ops: Ops{Link: noLink, Copy: func(_, dst string) error {
		write(t, filepath.Join(filepath.Dir(dst), ".holyarrs-123.part"), 1024)
		panic("killed")
	}}}
	imp, err := im.Import(context.Background(), w.dlID, false, domain.System)
	t.Fatalf("import ended: %+v %v", imp, err)
}

// tightDisk has room for every file of the download once and nothing else.
func (w cutWorld) tightDisk(t *testing.T) {
	size := func(root string) (n int64) {
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if fi, err := e.Info(); err == nil {
					n += fi.Size()
				}
			}
			return nil
		})
		return n
	}
	room := size(w.dl)
	freeSpaceOf = func(string) int64 { return MinFreeSpace + room - size(w.lib) }
	sameDiskOf = func(string, string) bool { return false }
	t.Cleanup(func() { freeSpaceOf, sameDiskOf = FreeSpace, sameDisk })
}

func TestRetryDropsItsHalfCopyBeforeCountingSpace(t *testing.T) {
	for _, w := range cutWorlds(t) {
		t.Run(w.name, func(t *testing.T) {
			w.cut(t)
			if len(w.parts(t)) != 1 {
				t.Fatalf("half copies after the cut: %v", w.parts(t))
			}
			w.tightDisk(t)
			ctx := context.Background()
			im := &Importer{Store: w.s, Ops: Ops{Link: noLink}}
			// A plugin check looks at the plan first: it must see the same room.
			dry, err := im.Import(ctx, w.dlID, true, domain.System)
			if err != nil || !hasMain(dry.Plan) {
				t.Fatalf("plan %+v %v", dry, err)
			}
			imp, err := im.Import(ctx, w.dlID, false, domain.System)
			if err != nil || imp.State != "done" {
				t.Fatalf("retry %+v %v", imp, err)
			}
			if left := w.parts(t); len(left) != 0 {
				t.Fatalf("half copies left: %v", left)
			}
		})
	}
}

// The person renamed the title's folder in HolyArrs' settings between the cut
// and the retry: the half copy lies where the first try went.
func TestRetryIntoAnotherFolderDropsTheOldHalfCopy(t *testing.T) {
	m := setup(t)
	w := cutWorld{"movie", m.s, m.dlID, m.dl, m.lib}
	w.cut(t)
	if err := execSQL(w.s, "UPDATE versions SET folder_name = 'Another folder'"); err != nil {
		t.Fatal(err)
	}
	w.tightDisk(t)
	imp, err := (&Importer{Store: w.s, Ops: Ops{Link: noLink}}).Import(context.Background(), w.dlID, false, domain.System)
	if err != nil || imp.State != "done" || !strings.Contains(imp.Plan[0].TargetPath, "Another folder") {
		t.Fatalf("retry %+v %v", imp, err)
	}
	if left := w.parts(t); len(left) != 0 {
		t.Fatalf("half copies left: %v", left)
	}
}

func TestByHandImportDropsAHalfCopyBeforeCountingSpace(t *testing.T) {
	m := setup(t)
	if err := execSQL(m.s, "UPDATE slots SET state = 'wanted'"); err != nil {
		t.Fatal(err)
	}
	w := cutWorld{"movie", m.s, m.dlID, t.TempDir(), m.lib}
	src := filepath.Join(w.dl, "Dune.Part.Two.2024.2160p.WEB-DL.mkv")
	write(t, src, 4096)
	write(t, filepath.Join(w.lib, "Dune - Part Two (2024)", ".holyarrs-5.part"), 1024)
	w.tightDisk(t)
	im := &Importer{Store: w.s, SavePath: w.dl, Ops: Ops{Link: noLink}}
	res, err := im.ImportByHand(context.Background(), []ByHandItem{{Path: src, SlotID: m.slotID}}, domain.System)
	if err != nil || len(res) != 1 || res[0].Outcome != "placed" {
		t.Fatalf("import %+v %v", res, err)
	}
	if left := w.parts(t); len(left) != 0 {
		t.Fatalf("half copies left: %v", left)
	}
}

// The download was removed after the cut, so no retry ever comes.
func TestStartSweepsHalfCopiesNoRetryComesFor(t *testing.T) {
	for _, w := range cutWorlds(t) {
		t.Run(w.name, func(t *testing.T) {
			ctx := context.Background()
			w.cut(t)
			half := w.parts(t)[0]
			if err := execSQL(w.s, "UPDATE downloads SET state = 'cleaned'"); err != nil {
				t.Fatal(err)
			}
			dir := filepath.Dir(half)
			others := []string{filepath.Join(dir, "poster.jpg"), filepath.Join(dir, "notes.part"), filepath.Join(w.lib, "Else", ".holyarrs-9.part")}
			for _, p := range others {
				write(t, p, 5)
			}
			live := filepath.Join(dir, ".holyarrs-77.part")
			write(t, live, 5)
			activeParts.Store(live, true)
			t.Cleanup(func() { activeParts.Delete(live) })
			im := &Importer{Store: w.s}

			// While another import copies, nothing is touched and nothing waits.
			unlock := w.s.LockFiles()
			if err := im.SweepCutOff(ctx); err != nil {
				t.Fatal(err)
			}
			unlock()
			if _, err := os.Stat(half); err != nil {
				t.Fatalf("swept while another import held the files: %v", err)
			}

			if err := im.SweepCutOff(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(half); err == nil {
				t.Fatal("the half copy stayed")
			}
			for _, p := range append(others, live) {
				if _, err := os.Stat(p); err != nil {
					t.Errorf("%s was removed", p)
				}
			}
			// Once per start: later passes read nothing any more.
			write(t, half, 5)
			if err := im.SweepCutOff(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(half); err != nil {
				t.Error("a later pass swept again")
			}
		})
	}
}

// A share that is away at the start is swept once it is back. One HolyArrs
// may only read is never touched.
func TestStartSweepWaitsForTheShareAndLeavesReadOnlyFolders(t *testing.T) {
	ctx := context.Background()
	m := setup(t)
	w := cutWorld{"movie", m.s, m.dlID, m.dl, m.lib}
	w.cut(t)
	im := &Importer{Store: w.s}
	if err := execSQL(w.s, "UPDATE library_folders SET look_only = 1"); err != nil {
		t.Fatal(err)
	}
	if err := (&Importer{Store: w.s}).SweepCutOff(ctx); err != nil || len(w.parts(t)) != 1 {
		t.Fatalf("a folder that is only read: %v %v", w.parts(t), err)
	}
	if err := execSQL(w.s, "UPDATE library_folders SET look_only = 0"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(w.lib, w.lib+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := im.SweepCutOff(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.lib); err == nil {
		t.Fatal("the missing Library folder was made")
	}
	if err := os.Rename(w.lib+"-away", w.lib); err != nil {
		t.Fatal(err)
	}
	if err := im.SweepCutOff(ctx); err != nil || len(w.parts(t)) != 0 {
		t.Fatalf("after the share came back: %v %v", w.parts(t), err)
	}
}

// A run cut off while it unpacked leaves half an unpack beside the download,
// and one cut off after it a whole one: neither may cost the retry its room.
func TestRetryAfterACutUnpackHasItsRoom(t *testing.T) {
	rars := map[string][]byte{"Rel/" + relName + ".rar": rar4(relName+".mkv", video, len(video), false, false, false, false)}
	for name, finished := range map[string]bool{"half": false, "whole": true} {
		t.Run(name, func(t *testing.T) {
			m := packedWorld(t, rars)
			tmp := filepath.Join(m.dl, fmt.Sprintf(".holyarrs-unpack-%d", m.dlID))
			file := filepath.Join(tmp, "set0", relName+".mkv")
			if finished {
				write(t, file, len(video))
				write(t, filepath.Join(tmp, unpackDone), 0)
			} else {
				write(t, file, 2000)
			}
			// Beside the download is room for one unpack, whether it is there already or not.
			freeSpaceOf = func(dir string) int64 {
				if dir == m.lib || under(m.lib, dir) {
					return 1 << 40
				}
				var used int64
				if _, err := os.Stat(tmp); err == nil {
					used = dirSize(tmp)
				}
				return MinFreeSpace + int64(len(video)) - used
			}
			t.Cleanup(func() { freeSpaceOf = FreeSpace })
			imp, err := (&Importer{Store: m.s}).Import(context.Background(), m.dlID, false, domain.System)
			if err != nil || imp.State != "done" {
				t.Fatalf("import %+v %v", imp, err)
			}
			noLeftovers(t, m.dl)
		})
	}
}

func TestRoomAgainCountsWhatTheNextTryFreesAndNeeds(t *testing.T) {
	ctx := context.Background()
	m := setup(t)
	if !RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("a download never refused has no room")
	}
	fakeDisk(t, MinFreeSpace+1000) // the file is 2048 bytes
	im := &Importer{Store: m.s}
	if imp, err := im.Import(ctx, m.dlID, false, domain.System); err != nil || imp.State != "failed" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if why := ptrText(slotOf(t, m).LastReason); !RetriesOnItsOwn(why) {
		t.Fatalf("not tried again: %q", why)
	}
	if RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("room on a disk that is still full")
	}
	// The refusal named the nearest folder that was there: the Library folder.
	elsewhere, inIt := filepath.Join(m.lib, "Dune - Part Two (2024)", ".holyarrs-8.part"), filepath.Join(m.lib, ".holyarrs-9.part")
	write(t, elsewhere, 1100)
	if RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("a half copy elsewhere counted")
	}
	write(t, inIt, 1100)
	if !RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("a half copy the next try removes did not count")
	}
	_ = os.Remove(inIt)
	freeSpaceOf = func(string) int64 { return MinFreeSpace + 2048 }
	if !RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("room came back and is not seen")
	}
}

// One track that does not fit refuses the whole album, so the album waits for
// room for the tracks before it as well.
func TestRoomAgainForAnAlbumWaitsForAllItsTracks(t *testing.T) {
	ctx := context.Background()
	al := albumSetup(t, 1, "01 - Dawn.flac", "02 - Glass River.flac", "03 - Night Train.flac")
	sameDiskOf = func(string, string) bool { return false }
	t.Cleanup(func() { sameDiskOf = sameDisk })
	fakeDisk(t, MinFreeSpace+2*2048+100)
	if imp, err := (&Importer{Store: al.s}).Import(ctx, al.dlID, false, domain.System); err != nil || imp.State != "failed" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if RoomAgain(ctx, al.s, al.dlID) {
		t.Fatal("room for one more track counted as room for the album")
	}
	freeSpaceOf = func(string) int64 { return MinFreeSpace + 3*2048 }
	if !RoomAgain(ctx, al.s, al.dlID) {
		t.Fatal("room for the album is not seen")
	}
}

// A finished mark with no files beside it is no unpack to reuse: the space is
// checked like for any other.
func TestUnpackMarkWithoutFilesStillChecksSpace(t *testing.T) {
	m := packedWorld(t, map[string][]byte{"Rel/" + relName + ".rar": rar4(relName+".mkv", video, len(video), false, false, false, false)})
	write(t, filepath.Join(m.dl, fmt.Sprintf(".holyarrs-unpack-%d", m.dlID), unpackDone), 0)
	fakeDisk(t, MinFreeSpace+10)
	imp, err := (&Importer{Store: m.s}).Import(context.Background(), m.dlID, false, domain.System)
	if err != nil || !strings.Contains(lastWhy(imp), whyNoSpace) {
		t.Fatalf("import %+v %v", imp, err)
	}
}

// A try needs the room for the unpack and for the copy: with room for one of
// them it would unpack, be refused and unpack again, for ever.
func TestRoomAgainCountsTheUnpackOfAPackedDownload(t *testing.T) {
	ctx := context.Background()
	m := packedWorld(t, map[string][]byte{"Rel/" + relName + ".rar": rar4(relName+".mkv", video, len(video), false, false, false, false)})
	total := int64(MinFreeSpace + 4500)
	tmp := filepath.Join(m.dl, fmt.Sprintf(".holyarrs-unpack-%d", m.dlID))
	freeSpaceOf = func(string) int64 {
		if _, err := os.Stat(tmp); err != nil {
			return total
		}
		return total - dirSize(tmp)
	}
	t.Cleanup(func() { freeSpaceOf = FreeSpace })
	im := &Importer{Store: m.s}
	if imp, err := im.Import(ctx, m.dlID, false, domain.System); err != nil || imp.State != "failed" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if why := ptrText(slotOf(t, m).LastReason); !NoRoom(why) {
		t.Fatalf("reason %q", why)
	}
	if RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("tried again with room for the unpack only")
	}
	total = MinFreeSpace + 6000
	if !RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("room for both is not seen")
	}
	// Unpacked on another disk, only the copy takes room in the Library.
	diskIDOf = func(p string) string { return strconv.FormatBool(under(m.lib, p) || p == m.lib) }
	t.Cleanup(func() { diskIDOf = diskID })
	for name, c := range map[string]struct{ lib, want int64 }{"another disk": {900 << 20, 0}, "another share of the same pool": {500<<20 + 4096, 3000}} {
		freeSpaceOf = func(p string) int64 {
			if p == m.lib {
				return c.lib
			}
			return 500 << 20
		}
		se := &SpaceError{Dir: m.lib}
		se.unpackToo([]Candidate{{Path: filepath.Join(tmp, "a.mkv"), Size: 3000}})
		if se.Rest != c.want {
			t.Fatalf("%s: the unpack counts %d bytes, want %d", name, se.Rest, c.want)
		}
	}
}

// With the free space check off, only the copy itself refuses. It notes what
// it needed, so nothing is tried while the disk stays full.
func TestNoRoomWithTheCheckOffIsNotTriedForEver(t *testing.T) {
	ctx := context.Background()
	m := setup(t)
	if err := SaveFileRules(ctx, m.s, FileRules{HoldingDays: 7, MinFreeMB: 100, SkipFreeSpaceCheck: true}, domain.System); err != nil {
		t.Fatal(err)
	}
	fakeDisk(t, 10)
	if imp, err := (&Importer{Store: m.s, Ops: Ops{Link: noLink}}).Import(ctx, m.dlID, false, domain.System); err != nil || imp.State != "failed" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if why := ptrText(slotOf(t, m).LastReason); !NoRoom(why) || RoomAgain(ctx, m.s, m.dlID) {
		t.Fatalf("tried again on a disk that is still full: %q", why)
	}
	freeSpaceOf = func(string) int64 { return MinFreeSpace + 2048 }
	if !RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("room came back and is not seen")
	}
}

func TestSameNoRoomKeepsALineOnlyWhileItIsTrue(t *testing.T) {
	line := func(dir string, free int64) string {
		return "the file for S01E01 could not be placed: " + (&SpaceError{Dir: dir, Need: 9 << 30, Keep: 100 * mb, Free: free}).Error()
	}
	was := line("/disk1/Show", 5<<30)
	if got := sameNoRoom(&was, line("/disk1/Show", 6<<30)); got != was {
		t.Errorf("a new line for a little more room: %q", got)
	}
	if now := line("/disk2/Show", 5<<30); sameNoRoom(&was, now) != now {
		t.Error("the line still names the old disk")
	}
	if sameNoRoom(&was, "other") != "other" || sameNoRoom(nil, was) != was {
		t.Error("another reason was not kept")
	}
}

// Episodes are placed one by one: the smallest that waits decides. One that
// still has no room keeps its line, so no new alert goes out for it.
func TestRoomAgainForAPackLooksAtItsSmallestEpisode(t *testing.T) {
	ctx := context.Background()
	w := showSetup(t, []int{1, 2}, ep(1), ep(2))
	for n, size := range map[int]int{1: 3000, 2: 9000} {
		write(t, filepath.Join(w.dl, packName, ep(n)), size)
	}
	if err := execSQL(w.s, fmt.Sprintf(`UPDATE downloads SET files_seen = json_array(json_object('name', '%[1]s/%[2]s', 'size', 3000), json_object('name', '%[1]s/%[3]s', 'size', 9000))`, packName, ep(1), ep(2))); err != nil {
		t.Fatal(err)
	}
	fakeDisk(t, MinFreeSpace+1000)
	im := &Importer{Store: w.s}
	if imp, err := im.Import(ctx, w.dlID, false, domain.System); err != nil || imp.State != "failed" {
		t.Fatalf("import %+v %v", imp, err)
	}
	if RoomAgain(ctx, w.s, w.dlID) {
		t.Fatal("room on a full disk")
	}
	freeSpaceOf = func(string) int64 { return MinFreeSpace + 3000 }
	if !RoomAgain(ctx, w.s, w.dlID) {
		t.Fatal("the small episode fits and waits")
	}
	was := ptrText(w.slot(t, 2).LastReason)
	if err := execSQL(w.s, "UPDATE slots SET state = 'importing' WHERE state = 'needs_a_decision'"); err != nil {
		t.Fatal(err)
	}
	if _, err := im.Import(ctx, w.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if one, two := w.slot(t, 1), w.slot(t, 2); !isPlaced(one) || two.State != mediafiles.SlotNeedsADecision || ptrText(two.LastReason) != was {
		t.Fatalf("E1 %s, E2 %s %q, was %q", one.State, two.State, ptrText(two.LastReason), was)
	}
}

// The person points the title to a Library folder on another disk: the full
// one no longer matters.
func TestRoomAgainAfterTheTitleMovedToAnotherDisk(t *testing.T) {
	ctx := context.Background()
	m := setup(t)
	fakeDisk(t, 10)
	if _, err := (&Importer{Store: m.s}).Import(ctx, m.dlID, false, domain.System); err != nil {
		t.Fatal(err)
	}
	if RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("room on a full disk")
	}
	if err := execSQL(m.s, "UPDATE library_folders SET path = ?", t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if !RoomAgain(ctx, m.s, m.dlID) {
		t.Fatal("still looks at the old disk")
	}
}
