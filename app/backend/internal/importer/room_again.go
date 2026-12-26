package importer

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// NoRoom says whether an import stopped because the Library disk was too full.
// The words of a plugin that holds a download are never read for that: such a
// download waits for a person.
func NoRoom(reason string) bool {
	return strings.Contains(reason, ": not enough free space ") && !strings.HasPrefix(reason, ReviewHeldPrefix)
}

// sameNoRoom keeps the line a Slot already waits on when only the free space
// in it differs: that is no news, so no new alert goes out.
func sameNoRoom(was *string, now string) string {
	if was != nil && NoRoom(now) {
		before, _, _ := strings.Cut(*was, ", only ")
		if again, _, _ := strings.Cut(now, ", only "); again == before {
			return *was
		}
	}
	return now
}

// copyRefused notes a file the copy itself found no room for, as the check
// before it does: with that check off, only the copy says no.
func (im *Importer) copyRefused(ctx context.Context, imp *mediafiles.Import, unpacked []Candidate, slotID, titleID, dlID int64, by domain.Actor) {
	var low *SpaceError
	for i, r := range imp.Result {
		if i >= len(imp.Plan) || imp.Plan[i].Method != "hardlink" || !strings.HasPrefix(r.Error, "not enough free space") {
			continue
		}
		fi, err := os.Stat(r.SourceFile)
		if err != nil {
			continue
		}
		var se *SpaceError
		if errors.As(CheckSpace(filepath.Dir(imp.Plan[i].TargetPath), fi.Size()), &se) && (low == nil || se.Need < low.Need) {
			low = se
		}
	}
	if low != nil {
		low.unpackToo(unpacked)
		im.lowSpace(ctx, low, slotID, titleID, dlID, by)
	}
}

var diskIDOf = diskID

// unpackToo counts the files unpacked for this import onto the same disk: they
// take their room before each try, and give it back after one that was refused.
func (e *SpaceError) unpackToo(unpacked []Candidate) {
	if e == nil {
		return
	}
	for _, c := range unpacked {
		if sameRoom(filepath.Dir(c.Path), e.Dir) {
			e.Rest += c.Size
		}
	}
}

// sameRoom says whether two folders share their free space. Two shares of one
// btrfs or ZFS pool look like two disks, but have the same room.
func sameRoom(a, b string) bool {
	if da, db := diskIDOf(a), diskIDOf(b); da == "" || db == "" || da == db {
		return true
	}
	fa, fb := freeSpaceOf(a), freeSpaceOf(b)
	return max(fa, fb)-min(fa, fb) <= max(fa, fb)/100
}

// RoomAgain says whether the disk that was too full for a download now has the
// room its last try asked for. Half copies in that folder count as room: the
// next try removes them first. It also says yes when it cannot tell: the
// import checks the space itself.
func RoomAgain(ctx context.Context, s *database.Store, downloadID int64) bool {
	rules, err := ReadFileRules(ctx, s.Read())
	if err != nil {
		return true
	}
	raw, err := s.LastDownloadEvent(ctx, downloadID, domain.EventFreeSpaceLow)
	if err != nil || raw == "" {
		return true
	}
	if rules.SkipFreeSpaceCheck {
		rules.MinFreeMB = MinFreeSpace / mib // what a copy still asks for
	}
	var last struct {
		Folder     string
		Need, Rest int64
	}
	if json.Unmarshal([]byte(raw), &last) != nil || last.Folder == "" || movedAway(ctx, s, downloadID, last.Folder) {
		return true
	}
	free := freeSpaceOf(existingDir(last.Folder))
	return free < 0 || free+halfCopies(last.Folder) >= last.Need+last.Rest+int64(rules.MinFreeMB)*mib
}

// movedAway says whether the download now goes to a Library folder that does
// not hold dir, the folder its last try found too full.
func movedAway(ctx context.Context, s *database.Store, downloadID int64, dir string) bool {
	db := s.Read()
	var d domain.Download
	var sl mediafiles.Slot
	var ver mediafiles.Version
	var lf mediafiles.LibraryFolder
	if database.Get(ctx, db, "downloads", downloadID, &d) != nil || len(d.SlotIDs) == 0 ||
		database.Get(ctx, db, "slots", d.SlotIDs[0], &sl) != nil || database.Get(ctx, db, "versions", sl.VersionID, &ver) != nil ||
		database.Get(ctx, db, "library_folders", ver.LibraryFolderID, &lf) != nil {
		return false
	}
	return filepath.Clean(lf.Path) != filepath.Clean(dir) && !under(lf.Path, dir)
}

// halfCopies is the size of the half copies in dir that nothing writes now.
func halfCopies(dir string) (n int64) {
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		if _, live := activeParts.Load(filepath.Join(dir, e.Name())); live || !isPart(e) {
			continue
		}
		if fi, err := e.Info(); err == nil {
			n += fi.Size()
		}
	}
	return n
}
