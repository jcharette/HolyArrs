package importer

import (
	"path/filepath"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// Two episodes aired on one day: a file named by that day fills neither on
// its own, and only the one it was grabbed for.
func TestPlanEpisodesSameDay(t *testing.T) {
	dl := t.TempDir()
	write(t, filepath.Join(dl, "Night.Talk.2026.03.14.1080p.WEB.H264-GRP.mkv"), 10)
	cands, _ := Scan(dl)
	ep := func(id int64, season, n int, wanted bool) Episode {
		return Episode{Ref: mediafiles.EpisodeRef{ItemID: id, Season: season, Episode: n, AirDay: "2026-03-14"}, SlotID: id, Wanted: wanted}
	}
	grabbed := ""
	plan := func(eps ...Episode) mediafiles.PlanStep {
		steps := PlanEpisodes(cands, ShowTarget{LibraryPath: t.TempDir(), FolderName: "Night Talk", Show: mediafiles.TitleRef{ID: 1, Name: "Night Talk"}, Order: "daily", Episodes: eps, ReleaseName: grabbed})
		if len(steps) != 1 {
			t.Fatalf("steps %+v", steps)
		}
		return steps[0]
	}
	if s := plan(ep(5, 12, 31, true), ep(6, 12, 32, true), ep(7, 0, 4, true)); s.Method == "hardlink" {
		t.Errorf("two that day: %s fills %v", s.Method, s.TargetSlotIDs)
	}
	grabbed = "Night.Talk.2026.03.14.1080p.WEB.H264-GRP"
	if s := plan(ep(5, 12, 31, false), ep(6, 12, 32, true), ep(7, 0, 4, false)); s.Method != "hardlink" || len(s.TargetSlotIDs) != 1 || s.TargetSlotIDs[0] != 6 {
		t.Errorf("grabbed for one of two: %s fills %v %v", s.Method, s.TargetSlotIDs, s.Why)
	}
	grabbed = ""
	if s := plan(ep(5, 12, 31, true), ep(7, 0, 4, true)); s.Method != "hardlink" || len(s.TargetSlotIDs) != 1 || s.TargetSlotIDs[0] != 5 {
		t.Errorf("one and a special: %s fills %v", s.Method, s.TargetSlotIDs)
	}
}
