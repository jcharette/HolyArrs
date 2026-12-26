package importer

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

func wantRecorded(t *testing.T, f mediafiles.File, sl mediafiles.Slot, step string, good bool) {
	t.Helper()
	judged := releasename.Parse(mediafiles.JudgeName(*f.ReleaseName, f.MediaInfo), releasename.Hints{})
	if got := string(mediafiles.StepFor(judged)); got != step || f.MediaInfo["step"] != step {
		t.Errorf("judged as %s, stored as %v, want %s", got, f.MediaInfo["step"], step)
	}
	if state := map[bool]mediafiles.SlotState{true: mediafiles.SlotInLibrary, false: mediafiles.SlotBetterWanted}[good]; sl.State != state || sl.GoodEnough != good {
		t.Errorf("slot is %s, good enough %v; want %s", sl.State, sl.GoodEnough, state)
	}
}

// An episode of a pack put in place by hand is judged by the pack's quality
// too: it is not marked for a better copy when the pack reaches the goal.
func TestByHandPackFileKeepsThePackQuality(t *testing.T) {
	for goal, good := range map[string]bool{"1080p_web": true, "1080p_bluray": false} {
		w := releaseWorld(t, "Copper.Valley.S01.1080p.WEB-DL.H264-GRP", []int{1, 2}, "Copper Valley 1.mkv", "Copper Valley 2.mkv")
		execAll(t, w.s, []any{"UPDATE pick_rules SET body = json_set(body, '$.good_enough_at', ?)", goal},
			[]any{"UPDATE slots SET state = ? WHERE id = ?", mediafiles.SlotNeedsADecision, w.slots[1]})
		rs, err := (&Importer{Store: w.s}).ImportByHand(context.Background(),
			[]ByHandItem{{Path: filepath.Join(w.dl, packName, "Copper Valley 1.mkv"), SlotID: w.slots[1]}}, domain.System)
		if err != nil || len(rs) != 1 || rs[0].Outcome != "placed" {
			t.Fatalf("%v %+v", err, rs)
		}
		wantRecorded(t, importedFile(t, w, 1), w.slot(t, 1), "1080p_web", good)
	}
}

// A movie that came with a second video keeps its own file name, and is
// judged by the download's quality at once, not only on the next look.
func TestMovieWithExtraVideoIsGoodEnoughAtOnce(t *testing.T) {
	d := "Dune.Part.Two.2024.1080p.WEB-DL.H264-GRP"
	for goal, good := range map[string]bool{"1080p_web": true, "1080p_bluray": false} {
		w := movieReleaseWorld(t, d, make([]byte, 2048), d+"/Dune Part Two.mkv", d+"/def456.mkv")
		execAll(t, w.s, []any{"UPDATE pick_rules SET body = json_set(body, '$.good_enough_at', ?)", goal})
		f := movieImported(t, w)
		wantRecorded(t, f, movieSlot(t, w), "1080p_web", good)
	}
}

func movieSlot(t *testing.T, w world) mediafiles.Slot {
	t.Helper()
	var sl mediafiles.Slot
	if err := database.Get(context.Background(), w.s.Read(), "slots", w.slotID, &sl); err != nil {
		t.Fatal(err)
	}
	return sl
}

// A file that only claims the pack's size takes no quality from the pack, so
// it is judged by its real size.
func TestByHandPackFileOfASmallerSizeIsJudgedByItsHeader(t *testing.T) {
	w := releaseWorld(t, "Copper.Valley.S01.2160p.WEB-DL.H265-GRP", []int{1, 2}, "Copper.Valley.S01E01.2160p.mkv", "Copper.Valley.S01E02.2160p.mkv")
	src := filepath.Join(w.dl, packName, "Copper.Valley.S01E01.2160p.mkv")
	sizedMKV(t, src, 1920, 1080)
	execAll(t, w.s, []any{"UPDATE pick_rules SET body = json_set(body, '$.good_enough_at', '2160p_web')"},
		[]any{"UPDATE slots SET state = ? WHERE id = ?", mediafiles.SlotNeedsADecision, w.slots[1]})
	if rs, err := (&Importer{Store: w.s}).ImportByHand(context.Background(), []ByHandItem{{Path: src, SlotID: w.slots[1]}}, domain.System); err != nil || len(rs) != 1 || rs[0].Outcome != "placed" {
		t.Fatalf("%v %+v", err, rs)
	}
	f := importedFile(t, w, 1)
	judged := releasename.Parse(mediafiles.JudgeName(*f.ReleaseName, f.MediaInfo), releasename.Hints{})
	if f.MediaInfo[mediafiles.RecordedQualityKey] != nil || judged.Resolution.Value != 1080 {
		t.Errorf("a 1080p file counts as %dp, recorded %v", judged.Resolution.Value, f.MediaInfo[mediafiles.RecordedQualityKey])
	}
}
