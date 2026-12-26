package mediafiles

import (
	"slices"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/releasename"
)

// The functions here score a File already in the Library the way their
// Title-only forms do, and also read the release group stored on the File
// when its name names none. name is the name the File is judged by: its
// release name, or its file name when it has none. A file the old app
// renamed can name no group the parser reads, but the group the old app
// recorded for it is kept on the File at import.
// v is the Version the File is in, which may ask for audio languages of its own.

// CurrentOfOwnedFile is CurrentOfTitleFile for File f (JudgeName of name,
// its size, import time, audio tracks and stored group).
func CurrentOfOwnedFile(f File, name string, v Version, t Title, rules PickRulesBody) Current {
	cur := currentOfTitleFile(JudgeName(name, f.MediaInfo), storedGroup(f), f.Size, f.AddedAt, FileLanguages(f.MediaInfo, v.AudioLanguages), t, rules)
	withAudio(cur.parse, f.MediaInfo, v)
	cur.Download, _ = f.MediaInfo["torrent_name"].(string)
	cur.Release = name
	cur.Protocol, _ = f.MediaInfo["protocol"].(string)
	cur.Edition, _ = f.MediaInfo["edition"].(string)
	return cur
}

// ScoreOwnedFile is ScoreTitleFile for File f.
func ScoreOwnedFile(f File, name string, v Version, t Title, rules PickRulesBody) FilePoints {
	return filePoints(CurrentOfOwnedFile(f, name, v, t, rules), rules)
}

// OwnedFileReachesGoodEnough is OwnedReachesGoodEnoughFor for File f.
func OwnedFileReachesGoodEnough(f File, name string, v Version, t Title, rules PickRulesBody) bool {
	return ownedReachesGoodEnough(name, f.MediaInfo, storedGroup(f), v, t, rules)
}

// ImportedFile judges a file just placed: whether it is good enough, and
// whether it holds the audio it is wanted for. As on every later look, its own
// tracks (facts) say the latter, not the languages its name claims, and group
// is the one stored on the File, read when name names none.
func ImportedFile(name, group string, facts map[string]any, v Version, t Title, rules PickRulesBody) (goodEnough, holdsAudio bool) {
	holdsAudio = fileMeetsLanguage(name, facts, v, t, rules)
	return holdsAudio && reachesGoodEnough(name, group, t, rules), holdsAudio
}

// fileMeetsLanguage is meetsLanguage for a file with this name and inspected
// facts (mediaInfo).
func fileMeetsLanguage(name string, mediaInfo map[string]any, v Version, t Title, rules PickRulesBody) bool {
	if len(v.AudioLanguages) == 0 && !rules.Language.AsksLanguage() {
		return true
	}
	p := releasename.Parse(name, hintsFor(rules))
	withTitle(&p, t)
	withAudio(&p, mediaInfo, v)
	return meetsLanguage(p, rules)
}

// withAudio gives a file's parse the languages of its audio tracks (mediaInfo)
// and those its Version asks for. A Matroska track without a language is stored
// as English, the format's default. When the name or the title says another
// language, that track may just as well be in it, so it counts as unlabelled.
func withAudio(p *releasename.Result, mediaInfo map[string]any, v Version) {
	p.AudioLanguages = nil
	said := languagesOf(*p)
	p.AudioLanguages, p.VersionLanguages = FileLanguages(mediaInfo, v.AudioLanguages), v.AudioLanguages
	p.AudioUnlabelled, _ = mediaInfo["audio_unknown"].(bool)
	if mediaInfo["first_audio_language"] == nil && slices.Contains(p.AudioLanguages, "en") {
		p.AudioUnlabelled = p.AudioUnlabelled || slices.ContainsFunc(said, func(l string) bool { return l != "en" })
	}
}

// storedGroup is the release group stored on f ("" when none).
func storedGroup(f File) string {
	if f.Group == nil {
		return ""
	}
	return *f.Group
}

// withGroup gives a file's parse the group stored on its File when the
// name names none. A group the name does name is kept.
func withGroup(p *releasename.Result, group string) {
	if p.Group.Value == "" && group != "" {
		p.Group = releasename.Field[string]{Value: group, Conf: releasename.Sure}
	}
}
