package importer

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// A file from a pack is judged later by the quality the pack gave it when
// its own name has none, so no better copy is looked for by mistake.
func TestPackFilesAreJudgedByThePackQuality(t *testing.T) {
	for _, c := range []struct{ pack, file, step string }{
		{"Copper.Valley.S01.1080p.WEB-DL.H264-GRP", "Copper.Valley.S01E0%.mkv", "1080p_web"},
		{"Copper.Valley.S01.1080p.WEB-DL.H264-GRP", "Copper.Valley.S01E0%.1080p.mkv", "1080p_web"},
		{"Copper.Valley.S01.720p.BluRay.x264-GRP", "Copper.Valley.S01E0%.mkv", "720p_bluray"},
		{"Copper.Valley.S01.1080p.WEBRip.x265-GRP", "Copper.Valley.S01E0%.mkv", "1080p_web"},
		{"Copper.Valley.S01.1080p.BluRay.REMUX.AVC-GRP", "Copper.Valley.S01E0%.mkv", "1080p_remux"},
		// What the file name says is kept.
		{"Copper.Valley.S01.1080p.WEB-DL.H264-GRP", "Copper.Valley.S01E0%.1080p.HDTV.x264-GRP.mkv", "1080p_tv"},
	} {
		w := releaseWorld(t, c.pack, []int{1, 2}, packFile(c.file, "1"), packFile(c.file, "2"))
		runImport(t, w)
		f := importedFile(t, w, 1)
		judged := releasename.Parse(mediafiles.JudgeName(*f.ReleaseName, f.MediaInfo), releasename.Hints{})
		if got := string(mediafiles.StepFor(judged)); got != c.step || f.MediaInfo["step"] != c.step {
			t.Errorf("%s in %s: judged as %s, stored as %v, want %s", c.file, c.pack, got, f.MediaInfo["step"], c.step)
		}
	}
}

func packFile(pattern, n string) string {
	b := []byte(pattern)
	for i := range b {
		if b[i] == '%' {
			b[i] = n[0]
		}
	}
	return string(b)
}
