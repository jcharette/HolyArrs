package mediafiles

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

func TestRecordReleaseQuality(t *testing.T) {
	for _, c := range []struct{ release, name, want string }{
		{"Show.S01.1080p.WEB-DL.H264-GRP", "Show.S01E01", "WEBDL-1080p"},
		{"Show.S01.2160p.WEBRip.x265-GRP", "Show.S01E01", "WEBRip-2160p"},
		{"Show.S01.1080p.BluRay.x264-GRP", "Show.S01E01.1080p", "Bluray-1080p"},
		{"Show.S01.720p.HDTV.x264-GRP", "Show.S01E01", "HDTV-720p"},
		{"Show.S01.1080p.WEB-DL.H264-GRP", "Show.S01E01.1080p.BluRay.x264-GRP", ""},
		{"Show.S01.1080p.BluRay.REMUX.AVC-GRP", "Show.S01E01", "Bluray-1080p Remux"},
		{"Show.S01.2160p.BluRay.REMUX.HEVC-GRP", "Show.S01E01.2160p", "Bluray-2160p Remux"},
		{"Show.S01-GRP", "Show.S01E01", ""},
	} {
		info := map[string]any{"torrent_name": c.release}
		RecordReleaseQuality(info, c.name, releasename.Parse(c.release, releasename.Hints{Show: true}))
		if got, _ := info[RecordedQualityKey].(string); got != c.want {
			t.Errorf("%s from %s: recorded %q, want %q", c.name, c.release, got, c.want)
		}
	}
}
