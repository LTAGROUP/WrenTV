package usenettest

import (
	"crypto/md5"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"slices"
)

// Mul is multiplication in PAR2's field, written straight from its
// definition rather than with the tables under test.
func Mul(a, b uint16) uint16 {
	var r uint32
	x := uint32(a)
	for ; b != 0; b >>= 1 {
		if b&1 != 0 {
			r ^= x
		}
		if x <<= 1; x&0x10000 != 0 {
			x ^= 0x1100B
		}
	}
	return uint16(r)
}

// File is a posted file.
type File struct {
	Name string
	Data []byte
}

// Par2 writes PAR2 files as the specification has them: an index, and
// volumes of 1, 2, 4… recovery slices.
func Par2(files []File, slice, recovery int) []File {
	pad := func(b []byte) []byte { return append(slices.Clone(b), make([]byte, (4-len(b)%4)%4)...) }
	u64 := func(n int) []byte { return binary.LittleEndian.AppendUint64(nil, uint64(n)) }
	u32 := func(n int) []byte { return binary.LittleEndian.AppendUint32(nil, uint32(n)) }
	type in struct {
		File
		id [16]byte
	}
	var ins []in
	for _, f := range files {
		head := md5.Sum(f.Data[:min(len(f.Data), 16384)])
		ins = append(ins, in{f, md5.Sum(append(append(head[:], u64(len(f.Data))...), f.Name...))})
	}
	// IDs are sorted as little-endian numbers.
	slices.SortFunc(ins, func(a, b in) int {
		for i := 15; i >= 0; i-- {
			if a.id[i] != b.id[i] {
				return int(a.id[i]) - int(b.id[i])
			}
		}
		return 0
	})
	main := append(u64(slice), u32(len(ins))...)
	for _, f := range ins {
		main = append(main, f.id[:]...)
	}
	set := md5.Sum(main)
	packet := func(kind string, body []byte) []byte {
		rest := append(append(slices.Clone(set[:]), kind...), body...)
		sum := md5.Sum(rest)
		return slices.Concat([]byte("PAR2\x00PKT"), u64(64+len(body)), sum[:], rest)
	}
	critical := packet("PAR 2.0\x00Main\x00\x00\x00\x00", main)
	var blocks [][]byte
	for _, f := range ins {
		whole, head := md5.Sum(f.Data), md5.Sum(f.Data[:min(len(f.Data), 16384)])
		critical = append(critical, packet("PAR 2.0\x00FileDesc", slices.Concat(f.id[:], whole[:], head[:], u64(len(f.Data)), pad([]byte(f.Name))))...)
		sums := slices.Clone(f.id[:])
		for off := 0; off < len(f.Data); off += slice {
			b := make([]byte, slice)
			copy(b, f.Data[off:])
			blocks = append(blocks, b)
			m := md5.Sum(b)
			sums = append(append(sums, m[:]...), u32(int(crc32.ChecksumIEEE(b)))...)
		}
		critical = append(critical, packet("PAR 2.0\x00IFSC\x00\x00\x00\x00", sums)...)
	}
	bases := []uint16{}
	for l, x := 1, uint16(2); len(bases) < len(blocks); l, x = l+1, Mul(x, 2) {
		if l%3 != 0 && l%5 != 0 && l%17 != 0 && l%257 != 0 {
			bases = append(bases, x)
		}
	}
	recv := func(e int) []byte {
		out := make([]byte, slice)
		for i, b := range blocks {
			c := uint16(1)
			for range e {
				c = Mul(c, bases[i])
			}
			for k := 0; k < slice; k += 2 {
				binary.LittleEndian.PutUint16(out[k:], binary.LittleEndian.Uint16(out[k:])^Mul(binary.LittleEndian.Uint16(b[k:]), c))
			}
		}
		return packet("PAR 2.0\x00RecvSlic", append(u32(e), out...))
	}
	out := []File{{"movie.par2", critical}}
	for e, n := 0, 1; e < recovery; e, n = e+n, n*2 {
		n = min(n, recovery-e)
		vol := slices.Clone(critical)
		for k := range n {
			vol = append(vol, recv(e+k)...)
		}
		out = append(out, File{fmt.Sprintf("movie.vol%02d+%02d.par2", e, n), vol})
	}
	return out
}
