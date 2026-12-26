package mediafiles

import (
	"strconv"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// recordedSource are the words each source is recorded by, in the old apps'
// spelling.
var recordedSource = map[string]string{"web_dl": "WEBDL", "web_rip": "WEBRip", "bluray": "Bluray", "remux": "Bluray", "tv": "HDTV", "dvd": "DVD"}

// RecordReleaseQuality keeps in mediaInfo the quality an imported file took
// from its download's name, when its own name (name) gives no source: a file
// "Show.S01E01.mkv" from "Show.S01.1080p.WEB-DL-GRP". The file is judged by
// its own name later, and without this it counts as a guessed TV copy, so a
// better one is looked for. p is the file's parse with the download's quality
// filled in. A quality that would not read back the same is not kept.
func RecordReleaseQuality(mediaInfo map[string]any, name string, p releasename.Result) {
	word := recordedSource[p.Source.Value]
	if word == "" || releasename.Parse(JudgeName(name, mediaInfo), releasename.Hints{}).Source.Value != "" {
		return
	}
	if p.Resolution.Value > 0 {
		word += "-" + strconv.Itoa(p.Resolution.Value) + "p"
	}
	if p.Source.Value == "remux" {
		word += " Remux" // "Bluray-1080p Remux", as Radarr writes it
	}
	mediaInfo[RecordedQualityKey] = word
	if got := releasename.Parse(JudgeName(name, mediaInfo), releasename.Hints{}); StepFor(got) != StepFor(p) {
		delete(mediaInfo, RecordedQualityKey)
	}
}

// RecordedName is the name a file just placed is judged by: with the quality
// it took from its download, when it took one, as on every later look.
func RecordedName(name string, mediaInfo map[string]any) string {
	if mediaInfo[RecordedQualityKey] == nil {
		return name
	}
	return JudgeName(name, mediaInfo)
}
