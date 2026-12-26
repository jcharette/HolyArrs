package shows

import (
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A file named by a day several episodes aired on is put on the one its name
// tells, as an import does, and left alone when nothing tells.
func TestMapEpisodeFilesSameDay(t *testing.T) {
	day := func(source, second string, twoRegular bool) metadata.Show {
		sh := metadata.Show{Source: source, Name: "Night Talk", Year: 2020, Episodes: []metadata.Episode{
			{Season: 0, Number: 4, Name: "Backstage", AirDay: "2026-03-14"}, {Season: 12, Number: 31, Name: "Guest One", AirDay: "2026-03-14"}}}
		if twoRegular {
			sh.Episodes = append(sh.Episodes, metadata.Episode{Season: 12, Number: 32, Name: second, AirDay: "2026-03-14"})
		}
		return sh
	}
	const why = "3 episodes aired on 2026-03-14"
	for _, source := range []string{"tvdb", "tmdb"} {
		longDay := day(source, "Guest Number One Returns", true)
		longDay.Episodes[1].Name = "Guest Number One"
		cut := fileWant{why: why}
		if source == "tmdb" {
			cut = fileWant{check: checkDisagree, why: "place it by hand"}
		}
		for _, c := range []struct {
			name, file string
			show       metadata.Show
			want       fileWant
		}{
			{"nothing tells", "Night.Talk.2026.03.14.1080p.WEB-DL-GRP.mkv", day(source, "Guest Two", true), fileWant{why: why}},
			{"a special gives way", "Night.Talk.2026.03.14.1080p.WEB-DL-GRP.mkv", day(source, "", false), fileWant{eps: []string{"S12E31"}, check: checkNumber}},
			{"a release's name tells", "Night.Talk.2026.03.14.Guest.Two.1080p.WEB-DL-GRP.mkv", day(source, "Guest Two", true), fileWant{eps: []string{"S12E32"}, check: checkNumber}},
			{"a part number tells", "Night.Talk.2026.03.14.Part.2.1080p.WEB-DL-GRP.mkv", day(source, "Guest Two", true), fileWant{eps: []string{"S12E32"}, check: checkNumber}},
			{"a Sonarr name with a part number alone", "Night Talk - 2026-03-14 - Part 2 [WEBDL-1080p].mkv", day(source, "Guest Two", true), fileWant{eps: []string{"S12E32"}, check: checkNumber}},
			{"two episodes with one name", "Night Talk - 2026-03-14 - Guest One [WEBDL-1080p].mkv", day(source, "Guest One", true), fileWant{check: checkDisagree, why: "more than one episode has that name"}},
			{"a Sonarr name tells", "Night Talk - 2026-03-14 - Guest Two [WEBDL-1080p].mkv", day(source, "Guest Two", true), fileWant{eps: []string{"S12E32"}, check: checkAgree}},
			{"part two of the same name is not it", "Night Talk - 2026-03-14 - Guest One [WEBDL-1080p].mkv", day(source, "Guest One (2)", true), fileWant{eps: []string{"S12E31"}, check: checkAgree}},
			{"a name cut short may be the other's", "Night Talk - 2026-03-14 - Guest Number One... [WEBDL-1080p].mkv", longDay, cut},
			{"a file that names two holds two", "Night Talk - 2026-03-14 - Guest One + Guest Two [WEBDL-1080p].mkv", day(source, "Guest Two", true), fileWant{eps: []string{"S12E31", "S12E32"}, check: checkAgree}},
		} {
			t.Run(source+"/"+c.name, func(t *testing.T) { checkMapped(t, c.show, "daily", map[string]fileWant{c.file: c.want}) })
		}
	}
	// Of a file's two names each has to name one episode of the day.
	parts := day("tmdb", "Reunion (2)", true)
	parts.Episodes[1].Name = "Reunion (1)"
	checkMapped(t, parts, "daily", map[string]fileWant{
		"Night Talk - 2026-03-14 - Reunion + After Show [WEBDL-1080p].mkv":    {check: checkDisagree, why: "place it by hand"},
		"Night Talk - 2026-03-14 - Reunion (1) + Reunion (2) [HDTV-720p].mkv": {eps: []string{"S12E31", "S12E32"}, check: checkAgree}})
	for _, source := range []string{"tvdb", "tmdb"} {
		reunion := day(source, "TBA", true)
		reunion.Episodes[1].Name = "Reunion"
		checkMapped(t, reunion, "daily", map[string]fileWant{
			"Night Talk - 2026-03-14 - Reunion Part 2 [WEBDL-1080p].mkv": {why: "place it by hand"},
			"Night Talk - 2026-03-14 - Reunion Part 1 [HDTV-720p].mkv":   {eps: []string{"S12E31"}, check: checkAgree}})
		// With a name for both, the part number is the named one's own.
		reunion.Episodes[1].Name, reunion.Episodes[2].Name = "Season Finale", "Reunion"
		checkMapped(t, reunion, "daily", map[string]fileWant{
			"Night Talk - 2026-03-14 - Reunion Part 1 [WEBDL-1080p].mkv": {eps: []string{"S12E32"}, check: checkAgree}})
	}
	// "Part 2" may be a title: another day's episode's, or one the source has no name for.
	titled := day("tmdb", "Guest Two", true)
	titled.Episodes = append(titled.Episodes, metadata.Episode{Season: 12, Number: 3, Name: "Part 2", AirDay: "2025-11-01"})
	standIn := day("tmdb", "Episode 32", true)
	standIn.Episodes[1].Name = "Episode 31"
	const part2 = "Night Talk - 2026-03-14 - Part 2 [WEBDL-1080p].mkv"
	checkMapped(t, titled, "daily", map[string]fileWant{part2: {check: checkDisagree, why: "which is S12E03 here"}})
	checkMapped(t, standIn, "daily", map[string]fileWant{part2: {why: "no name to check it by"}})
	// A special beside the day's one regular episode, which has no name yet.
	unnamed := day("tvdb", "", false)
	unnamed.Episodes[1].Name = "TBA"
	checkMapped(t, unnamed, "daily", map[string]fileWant{
		"Night Talk - 2026-03-14 - Someone Else [WEBDL-1080p].mkv": {eps: []string{"S12E31"}, check: checkNumber}})
	// A day with an episode TheTVDB has no name for yet.
	checkMapped(t, day("tvdb", "TBA", true), "daily", map[string]fileWant{
		"Night Talk - 2026-03-14 - Guest One [WEBDL-1080p][AAC 2.0]-GRP.mkv": {eps: []string{"S12E31"}, check: checkAgree},
		"Night Talk - 2026-03-14 - Someone Else [WEBDL-1080p]-GRP.mkv":       {why: "no name to check it by"}})
}
