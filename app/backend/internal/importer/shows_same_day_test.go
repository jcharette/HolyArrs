package importer

import (
	"context"
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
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

// A download picked by hand for one of the two keeps that choice, except for
// a file that names the other one.
func TestPlanEpisodesSameDayFileNamesTheOther(t *testing.T) {
	const day = "2026-03-14"
	two := []Episode{{Ref: mediafiles.EpisodeRef{ItemID: 5, Season: 12, Episode: 31, AirDay: day, Name: "Guest One"}, SlotID: 5},
		{Ref: mediafiles.EpisodeRef{ItemID: 6, Season: 12, Episode: 32, AirDay: day, Name: "Guest Two"}, SlotID: 6, Wanted: true}}
	part2 := slices.Clone(two)
	part2[0].Ref.Name, part2[1].Ref.Name = "Reunion (2)", "Reunion"
	for _, c := range []struct {
		name, release string
		files         []string
		want          string // the file placed on episode 32
		eps           []Episode
	}{
		{"names the other", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []string{"Night.Talk.2026.03.14.Guest.One.1080p.WEB.H264-GRP.mkv"}, "", two},
		{"both files", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []string{"Night.Talk.2026.03.14.Guest.One.1080p.WEB.H264-GRP.mkv", "Night.Talk.2026.03.14.Guest.Two.1080p.WEB.H264-GRP.mkv"}, "Night.Talk.2026.03.14.Guest.Two.1080p.WEB.H264-GRP.mkv", two},
		{"words that name neither", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []string{"Night.Talk.2026.03.14.Some.Guest.1080p.WEB.H264-GRP.mkv"}, "Night.Talk.2026.03.14.Some.Guest.1080p.WEB.H264-GRP.mkv", two},
		{"picked although its own name says the other", "Night.Talk.2026.03.14.Guest.One.1080p.WEB.H264-GRP", []string{"night.talk.2026.03.14.guest.one.1080p.web.h264-grp.mkv"}, "night.talk.2026.03.14.guest.one.1080p.web.h264-grp.mkv", two},
		{"names the other's part 2", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP", []string{"Night.Talk.2026.03.14.Reunion.Part.2.1080p.WEB.H264-GRP.mkv"}, "", part2},
	} {
		dl := t.TempDir()
		for i, f := range c.files {
			write(t, filepath.Join(dl, f), 20-i) // the other episode's file is the bigger one
		}
		cands, _ := Scan(dl)
		got := ""
		for _, s := range PlanEpisodes(cands, ShowTarget{LibraryPath: t.TempDir(), FolderName: "Night Talk", Show: mediafiles.TitleRef{ID: 1, Name: "Night Talk"}, Order: "daily", Episodes: c.eps, ReleaseName: c.release}) {
			if s.Method == "hardlink" {
				got += filepath.Base(s.SourceFile)
			}
		}
		if got != c.want {
			t.Errorf("%s: placed %q, want %q", c.name, got, c.want)
		}
	}
}

// A season pack with a file that may be either of a day's two episodes waits
// for a person: the pack is not turned down as if it did not hold them. An
// episode that has a file keeps it and goes on looking for a better one.
func TestPackSameDayFileWaitsForAPerson(t *testing.T) {
	for _, has := range []bool{false, true} {
		w := showSetup(t, []int{1, 2, 3}, "Copper.Valley.2026.03.13.1080p.WEB.H264-HOLYARRS.mkv", "Copper.Valley.2026.03.14.1080p.WEB.H264-HOLYARRS.mkv")
		ctx := context.Background()
		if err := w.s.Write(ctx, func(tx *sql.Tx) error {
			if _, err := tx.Exec(`UPDATE items SET air_day = CASE json_extract(numbers, '$.episode') WHEN 1 THEN '2026-03-13' WHEN 4 THEN '2026-03-20' ELSE '2026-03-14' END`); err != nil || !has {
				return err
			}
			rel := w.folder + "/Season 1/old.mkv"
			write(t, filepath.Join(w.lib, filepath.FromSlash(rel)), 10)
			f := &mediafiles.File{VersionID: w.vID, SlotIDs: []int64{w.slots[3]}, RelativePath: rel, Size: 10, AddedAt: time.Now().Add(-time.Hour),
				Languages: []string{}, MediaInfo: map[string]any{}, Origin: "imported", PlacedBy: "hardlink", Role: "main", State: "present"}
			id, err := database.Insert(tx, "files", f, domain.System)
			if err != nil {
				return err
			}
			_, err = tx.Exec("UPDATE slots SET file_id = ? WHERE id = ?", id, w.slots[3])
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System); err != nil {
			t.Fatal(err)
		}
		if sl := w.slot(t, 1); sl.FileID == nil {
			t.Errorf("the day with one episode was not placed: %+v", sl)
		}
		for _, n := range []int{2, 3} {
			sl := w.slot(t, n)
			if has && n == 3 {
				if sl.FileID == nil || sl.State == mediafiles.SlotNeedsADecision {
					t.Errorf("episode 3 has a file: %+v", sl)
				}
				continue
			}
			if sl.FileID != nil || sl.State != mediafiles.SlotNeedsADecision || sl.LastReason == nil || !strings.Contains(*sl.LastReason, "2 episodes aired on 2026-03-14") {
				t.Errorf("episode %d: %+v", n, sl)
			}
		}
	}
}

// A pack's file of a day whose episodes the download was not grabbed for
// holds nothing back: the import is done and the download can be cleared.
func TestPackSameDayFileNobodyNeeds(t *testing.T) {
	w := showSetup(t, []int{1}, "Copper.Valley.2026.03.13.1080p.WEB.H264-HOLYARRS.mkv", "Copper.Valley.2026.03.14.1080p.WEB.H264-HOLYARRS.mkv")
	ctx := context.Background()
	if err := w.s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE items SET air_day = CASE json_extract(numbers, '$.episode') WHEN 1 THEN '2026-03-13' WHEN 4 THEN '2026-03-20' ELSE '2026-03-14' END`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	imp, err := (&Importer{Store: w.s}).Import(ctx, w.dlID, false, domain.System)
	if err != nil || imp.State != "done" {
		t.Errorf("import %+v %v", imp, err)
	}
	if left, err := mediafiles.UnmatchedWaiting(ctx, w.s.Read(), []int64{w.dlID}); err != nil || len(left) != 0 {
		t.Errorf("still waiting: %v %v", left, err)
	}
	for _, n := range []int{2, 3} {
		if sl := w.slot(t, n); sl.FileID != nil || sl.State != mediafiles.SlotWanted {
			t.Errorf("episode %d: %+v", n, sl)
		}
	}
}

// A release that numbers its episodes tells them apart, also when the video
// inside is named by the day alone.
func TestPlanEpisodesSameDayNumberedRelease(t *testing.T) {
	const day, dated = "2026-03-14", "Night.Talk.2026.03.14.1080p.WEB.H264-GRP.mkv"
	for _, c := range []struct {
		name, release string
		wanted        []int64 // episodes 31 and 32 aired that day, 33 a day later, 4 is that day's special
		files         []string
		want          []int64
	}{
		{"one of the two", "Night.Talk.S12E32.1080p.WEB.H264-GRP", []int64{32}, []string{dated}, []int64{32}},
		{"the special", "Night.Talk.S00E04.1080p.WEB.H264-GRP", []int64{4}, []string{dated}, []int64{4}},
		{"both in one file", "Night.Talk.S12E31E32.1080p.WEB.H264-GRP", []int64{31, 32}, []string{dated}, []int64{31, 32}},
		{"both, but two files", "Night.Talk.S12E31E32.1080p.WEB.H264-GRP", []int64{31, 32}, []string{dated, "b/" + dated}, nil},
		{"the file names the other", "Night.Talk.S12E32.1080p.WEB.H264-GRP", []int64{32}, []string{"Night.Talk.2026.03.14.Guest.One.1080p.WEB.H264-GRP.mkv"}, nil},
		{"aired on another day", "Night.Talk.S12E33.1080p.WEB.H264-GRP", []int64{33}, []string{dated}, nil},
		{"a running number", "Night.Talk.432.1080p.WEB.H264-GRP", []int64{32}, []string{dated}, []int64{32}},
		{"no number at all", "Night.Talk.Late.Special.1080p.WEB.H264-GRP", []int64{32}, []string{dated}, []int64{32}},
		{"a season pack", "Night.Talk.S12.1080p.WEB.H264-GRP", []int64{32}, []string{dated}, nil},
	} {
		dl := t.TempDir()
		for i, f := range c.files {
			write(t, filepath.Join(dl, filepath.FromSlash(f)), 20-i)
		}
		cands, _ := Scan(dl)
		var eps []Episode
		for _, r := range []mediafiles.EpisodeRef{{ItemID: 31, Season: 12, Episode: 31, AirDay: day, Name: "Guest One"}, {ItemID: 32, Season: 12, Episode: 32, AirDay: day, Name: "Guest Two"},
			{ItemID: 33, Season: 12, Episode: 33, AirDay: "2026-03-15", Name: "Guest Three"}, {ItemID: 4, Season: 0, Episode: 4, AirDay: day, Name: "Backstage"}} {
			eps = append(eps, Episode{Ref: r, SlotID: r.ItemID, Wanted: slices.Contains(c.wanted, r.ItemID)})
		}
		var got []int64
		for _, s := range PlanEpisodes(cands, ShowTarget{LibraryPath: t.TempDir(), FolderName: "Night Talk", Show: mediafiles.TitleRef{ID: 1, Name: "Night Talk"}, Order: "daily", Episodes: eps, ReleaseName: c.release}) {
			if s.Method == "hardlink" {
				got = append(got, s.TargetSlotIDs...)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: placed on %v, want %v", c.name, got, c.want)
		}
	}
}
