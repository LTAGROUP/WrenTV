package livetv

// What a channel's tables say it holds.
type contents int

const (
	unknown contents = iota
	soundOnly
	withPicture
)

// tables reads a transport stream's programme tables (PAT and PMT), to tell
// a channel with no video.
type tables struct {
	pmts  map[int]bool // the pids that hold a PMT, and whether it's been read
	parts map[int][]byte
	sound bool
}

// read takes whole packets. Anything it doesn't recognise counts as a
// picture: such a channel is passed on as it is.
func (t *tables) read(b []byte) contents {
	for ; len(b) >= tsPacket && b[0] == 0x47; b = b[tsPacket:] {
		p := b[:tsPacket]
		pid := int(p[1]&0x1f)<<8 | int(p[2])
		if _, pmt := t.pmts[pid]; pid != 0 && !pmt {
			continue
		}
		section := t.section(pid, p)
		if section == nil {
			continue
		}
		if pid == 0 {
			t.programmes(section)
			continue
		}
		if section[0] != 2 {
			continue // another table on the same pid
		}
		sound, picture := streams(section)
		if picture {
			return withPicture
		}
		t.sound = t.sound || sound
		t.pmts[pid] = true
		all := true
		for _, read := range t.pmts {
			all = all && read
		}
		if all && t.sound {
			return soundOnly
		}
	}
	return unknown
}

// section puts together the table a packet belongs to: nil until it's whole.
func (t *tables) section(pid int, p []byte) []byte {
	if p[3]&0x10 == 0 {
		return nil // no payload
	}
	at := 4
	if p[3]&0x20 != 0 {
		at += 1 + int(p[4])
	}
	if at >= tsPacket {
		return nil
	}
	body := p[at:]
	if t.parts == nil {
		t.parts = map[int][]byte{}
	}
	if p[1]&0x40 != 0 { // a table starts here, after a pointer to it
		if skip := 1 + int(body[0]); skip < len(body) {
			t.parts[pid] = append([]byte(nil), body[skip:]...)
		} else {
			delete(t.parts, pid)
			return nil
		}
	} else if t.parts[pid] != nil {
		t.parts[pid] = append(t.parts[pid], body...)
	}
	s := t.parts[pid]
	if len(s) < 3 {
		return nil
	}
	size := 3 + (int(s[1]&0x0f)<<8 | int(s[2]))
	if len(s) < size {
		return nil
	}
	delete(t.parts, pid)
	return s[:size]
}

// programmes notes where a PAT says the PMTs are.
func (t *tables) programmes(s []byte) {
	if s[0] != 0 || len(s) < 12 {
		return
	}
	if t.pmts == nil {
		t.pmts = map[int]bool{}
	}
	for e := s[8 : len(s)-4]; len(e) >= 4; e = e[4:] {
		pid := int(e[2]&0x1f)<<8 | int(e[3])
		if e[0]|e[1] == 0 { // the network's own table
			continue
		}
		if _, ok := t.pmts[pid]; !ok {
			t.pmts[pid] = false
		}
	}
}

// streams is what a PMT lists.
func streams(s []byte) (sound, picture bool) {
	if len(s) < 16 {
		return false, true
	}
	at := 12 + (int(s[10]&0x0f)<<8 | int(s[11]))
	for end := len(s) - 4; at+5 <= end; {
		switch s[at] {
		case 0x03, 0x04, 0x0f, 0x11, 0x81, 0x87: // MPEG audio, AAC, AC-3
			sound = true
		case 0x05, 0x06, 0x0b, 0x0c, 0x0d, 0x15, 0x86: // data, ID3, ad markers
		default:
			picture = true
		}
		at += 5 + (int(s[at+3]&0x0f)<<8 | int(s[at+4]))
	}
	return sound, picture
}
