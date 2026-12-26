package plugins

import "sync"

// plainKept is how many unpacked packs stay in memory, about 1 MB each: a
// home shows one or two languages.
const plainKept = 3

// plainPacks keeps the packs served last, unpacked, newest first. Every page
// load asks for its pack, and unpacking takes far longer than reading the
// file. The zero value is ready to use.
type plainPacks struct {
	mu   sync.Mutex
	list []plainPack
}

type plainPack struct {
	sum  string
	text []byte // shared: never written to
}

// get gives the pack whose packed bytes have the hash sum, unpacking it when
// it is not kept. One pack is unpacked at a time, so many calls at once cost
// one unpacking.
func (p *plainPacks) get(sum string, packed []byte) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for i, x := range p.list {
		if x.sum == sum {
			copy(p.list[1:i+1], p.list[:i])
			p.list[0] = x
			return x.text, nil
		}
	}
	text, err := unpackPack(packed)
	if err != nil {
		return nil, err
	}
	p.list = append([]plainPack{{sum, text}}, p.list[:min(len(p.list), plainKept-1)]...)
	return text, nil
}
