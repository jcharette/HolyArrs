package plugins

import (
	"fmt"
	"testing"
)

// A kept pack is given without unpacking, the newest stay, and bytes that
// cannot be unpacked are never kept.
func TestPlainPacksKeepsTheNewest(t *testing.T) {
	var p plainPacks
	for i := range plainKept {
		p.list = append(p.list, plainPack{fmt.Sprint(i), []byte{byte(i)}})
	}
	// The packed bytes are no bzip2, so only a kept pack can answer.
	got, err := p.get("2", nil)
	if err != nil || len(got) != 1 || got[0] != 2 || p.list[0].sum != "2" || p.list[1].sum != "0" || p.list[2].sum != "1" {
		t.Fatalf("%v %v %+v", got, err, p.list)
	}
	if _, err := p.get("new", []byte("junk")); err == nil || len(p.list) != plainKept || p.list[0].sum != "2" {
		t.Fatalf("junk: %v %+v", err, p.list)
	}
	empty := []byte{'B', 'Z', 'h', '9', 0x17, 0x72, 0x45, 0x38, 0x50, 0x90, 0, 0, 0, 0} // bzip2 of nothing
	if _, err := p.get("new", empty); err != nil || len(p.list) != plainKept || p.list[0].sum != "new" || p.list[2].sum != "0" {
		t.Fatalf("new pack: %v %+v", err, p.list)
	}
}
