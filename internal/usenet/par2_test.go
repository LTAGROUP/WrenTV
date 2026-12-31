package usenet

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/LTAGROUP/wrentv/internal/usenet/usenettest"
)

func TestField(t *testing.T) {
	// The first constants the PAR 2.0 specification lists.
	if got, want := par2Bases(11), []uint16{2, 4, 16, 128, 256, 2048, 8192, 16384, 4107, 32856, 17132}; !slices.Equal(got, want) {
		t.Fatalf("bases %v, want %v", got, want)
	}
	if n := len(par2Bases(32768)); n != 32768 {
		t.Fatalf("%d bases", n)
	}
	for i := uint32(1); i < 65536; i += 97 {
		a, b := uint16(i), uint16(i*40503)
		if gfMul(a, b) != usenettest.Mul(a, b) {
			t.Fatalf("%d × %d", a, b)
		}
		if gfMul(a, gfInv(a)) != 1 {
			t.Fatalf("1/%d", a)
		}
	}
	src := randomBytes(1002, 1)
	dst := randomBytes(1002, 2)
	want := slices.Clone(dst)
	for i := 0; i < len(src); i += 2 {
		binary.LittleEndian.PutUint16(want[i:], binary.LittleEndian.Uint16(want[i:])^usenettest.Mul(binary.LittleEndian.Uint16(src[i:]), 0xBEEF))
	}
	if gfMulAdd(dst, src, 0xBEEF); !bytes.Equal(dst, want) {
		t.Fatal("gfMulAdd")
	}
}

type parPost struct {
	s    *fakeServer
	pool *Pool
	nzb  *NZB
	lay  *Layout
	want []byte
}

const parPart = 1500

func (p *parPost) lose(file int, segs ...int) {
	p.s.mu.Lock()
	defer p.s.mu.Unlock()
	for _, k := range segs {
		delete(p.s.articles, p.nzb.Files[file].Segments[k].ID)
	}
}

// download copies the post as a download does and repairs it.
func (p *parPost) download(t *testing.T) ([]byte, error) {
	t.Helper()
	dir := t.TempDir()
	out, err := os.Create(filepath.Join(dir, "out"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	work, _ := os.Create(filepath.Join(dir, "work"))
	defer work.Close()
	f := NewFile(p.pool, p.nzb, p.lay)
	ch := make(chan Article, 1000)
	f.Lost = func(a Article) { ch <- a }
	if _, err := f.WriteRange(context.Background(), out, 0, f.Size()); err != nil {
		t.Fatal(err)
	}
	close(ch)
	var lost []Article
	for a := range ch {
		lost = append(lost, a)
	}
	if err := Repair(context.Background(), p.pool, p.nzb, p.lay, out, work, lost); err != nil {
		return nil, err
	}
	got, err := os.ReadFile(out.Name())
	return got, err
}

// newParPost posts a video in three volumes with 50 bytes of header and 20
// of trailer each, and PAR2 files for them. names hides the volumes' names.
func newParPost(t *testing.T, slice, recovery int, encrypted, hidden bool) *parPost {
	s := newFakeServer(t)
	p := &parPost{s: s, pool: s.pool(6), nzb: &NZB{}, want: randomBytes(100_003, 5)}
	t.Cleanup(p.pool.Close)
	stored := p.want
	p.lay = &Layout{Name: "movie.mkv", Size: int64(len(p.want))}
	if encrypted {
		key, iv := randomBytes(32, 6), randomBytes(16, 7)
		stored = append(slices.Clone(p.want), make([]byte, 16-len(p.want)%16)...)
		b, _ := aes.NewCipher(key)
		cipher.NewCBCEncrypter(b, iv).CryptBlocks(stored, stored)
		p.lay.AES = &AES{Key: key, IV: iv}
	}
	var files []usenettest.File
	for i := 0; len(stored) > 0; i++ {
		n := min(40_000, len(stored))
		data := slices.Concat(randomBytes(50, int64(10+i)), stored[:n], randomBytes(20, int64(20+i)))
		files = append(files, usenettest.File{Name: fmt.Sprintf("movie.part%d.rar", i+1), Data: data})
		p.lay.Files = append(p.lay.Files, FileLayout{Index: i, Size: int64(len(data)), PartSize: parPart})
		p.lay.Pieces = append(p.lay.Pieces, Piece{File: i, Off: 50, Len: int64(n)})
		stored = stored[n:]
	}
	files = append(files, usenettest.File{Name: "movie.nfo", Data: randomBytes(700, 30)})
	for i, f := range files {
		name := f.Name
		if hidden {
			name = fmt.Sprintf("%x", md5.Sum([]byte{byte(i)}))
		}
		p.nzb.Files = append(p.nzb.Files, s.post(name, f.Data, parPart, fmt.Sprintf(`"%s" yEnc`, name)))
	}
	for _, f := range usenettest.Par2(files, slice, recovery) {
		p.nzb.Files = append(p.nzb.Files, s.post(f.Name, f.Data, parPart, fmt.Sprintf(`"%s" yEnc`, f.Name)))
	}
	return p
}

func TestRepair(t *testing.T) {
	for _, c := range []struct {
		name              string
		slice             int
		encrypted, hidden bool
	}{
		{"slices bigger than articles", 4000, false, false},
		{"slices smaller than articles", 600, false, false},
		{"encrypted", 4000, true, false},
		{"encrypted, small slices", 600, true, false},
		{"hidden names", 4000, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			p := newParPost(t, c.slice, 24, c.encrypted, c.hidden)
			// The middle of one volume, the end of another, across the seam,
			// and a small file the video doesn't use.
			p.lose(0, 12, 26)
			p.lose(1, 0, 13)
			p.lose(3, 0)
			// One repair file is damaged too.
			p.lose(5, 0)
			got, err := p.download(t)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, p.want) {
				t.Fatal("repaired video isn't what was posted")
			}
		})
	}
}

func TestRepairLimits(t *testing.T) {
	p := newParPost(t, 4000, 3, false, false)
	p.lose(0, 2, 12)
	if got, err := p.download(t); err != nil || !bytes.Equal(got, p.want) {
		t.Fatalf("within reach: %v", err)
	}
	p.lose(0, 5, 8, 16, 20)
	if _, err := p.download(t); !errors.Is(err, ErrBeyondRepair) {
		t.Fatalf("beyond reach: %v", err)
	}
	p.nzb.Files = p.nzb.Files[:4]
	if _, err := p.download(t); err == nil || p.nzb.HasRepair() {
		t.Fatalf("no repair files: %v", err)
	}
}

func BenchmarkMulAdd(b *testing.B) {
	src, dst := randomBytes(1<<20, 1), randomBytes(1<<20, 2)
	b.SetBytes(1 << 20)
	for b.Loop() {
		gfMulAdd(dst, src, 0xBEEF)
	}
}
