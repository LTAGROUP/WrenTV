package usenet

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Posts usually come with PAR2 files: checksums of the post's files cut into
// slices, and recovery slices that each stand in for any one lost slice.
// Repair gives a downloaded video the articles the news servers no longer
// have. It needs every slice that's left, so it's for whole downloads; a
// stream fills its gaps instead (holes.go).

// ErrBeyondRepair means more of a post is gone than its PAR2 files can make up.
var ErrBeyondRepair = errors.New("too much of the post is missing to repair")

const (
	// maxLostSlices bounds the work: each lost slice takes a pass of
	// arithmetic over the whole post.
	maxLostSlices = 1000
	// repairMemory is how much of the lost slices is worked on at once.
	repairMemory = 192 << 20
	// maxSliceSize is past anything posted.
	maxSliceSize = 256 << 20
	// maxPass is the most of a slice worked on at once.
	maxPass = 16 << 20
)

var (
	par2NameRE = regexp.MustCompile(`(?i)\.par2$`)
	par2VolRE  = regexp.MustCompile(`(?i)\.vol\d+[+-](\d+)`)
	par2Magic  = []byte("PAR2\x00PKT")
)

const (
	par2Head     = 64
	par2TypeMain = "PAR 2.0\x00Main\x00\x00\x00\x00"
	par2TypeDesc = "PAR 2.0\x00FileDesc"
	par2TypeIFSC = "PAR 2.0\x00IFSC\x00\x00\x00\x00"
	par2TypeRecv = "PAR 2.0\x00RecvSlic"
)

// HasRepair says whether a post comes with PAR2 files.
func (n *NZB) HasRepair() bool {
	return slices.ContainsFunc(n.Files, func(f NZBFile) bool { return par2NameRE.MatchString(f.Name()) })
}

// RepairBytes is roughly how much of a post its PAR2 files can make up.
func (n *NZB) RepairBytes() int64 {
	var b int64
	for _, f := range n.Files {
		if par2NameRE.MatchString(f.Name()) {
			b += f.Bytes()
		}
	}
	return b
}

// ArticleBytes is roughly how big an article is.
func (n *NZB) ArticleBytes(a Article) int64 {
	if a.File < 0 || a.File >= len(n.Files) || a.Seg < 0 || a.Seg >= len(n.Files[a.File].Segments) {
		return 0
	}
	return n.Files[a.File].Segments[a.Seg].Bytes
}

// Ranges is where in the video an article's bytes are, each from and to.
func (l *Layout) Ranges(a Article) [][2]int64 {
	var out [][2]int64
	pos := int64(0)
	for _, pc := range l.Pieces {
		if fl := l.Files[pc.File]; fl.Index == a.File {
			from := max(int64(a.Seg)*fl.PartSize, pc.Off)
			to := min(int64(a.Seg+1)*fl.PartSize, pc.Off+pc.Len)
			if from < to {
				from, to = pos+from-pc.Off, pos+to-pc.Off
				if l.AES != nil {
					// Whole blocks are lost, and the one after them.
					from, to = from/aes.BlockSize*aes.BlockSize-l.AES.Skip, to-l.AES.Skip+2*aes.BlockSize
				}
				if from, to = max(from, 0), min(to, l.Size); from < to {
					out = append(out, [2]int64{from, to})
				}
			}
		}
		pos += pc.Len
	}
	return out
}

type par2Sum struct {
	md5 [16]byte
	crc uint32
}

type par2File struct {
	id     [16]byte
	name   string
	length int64
	head   [16]byte // MD5 of the first 16 KB
	sums   []par2Sum
	first  int // its first slice, counted over the whole set
	at     int // in par2Set.found, or -1 when the post doesn't have it
}

func (f *par2File) slices(size int64) int { return int((f.length + size - 1) / size) }

type par2Set struct {
	id    [16]byte
	size  int64 // of a slice
	ids   [][16]byte
	descs map[[16]byte]*par2File
	sums  map[[16]byte][]par2Sum
	// recovery is where each recovery slice read so far is in the work file.
	recovery map[uint32]int64

	files []*par2File
	total int
	found Layout // the files the post has, one after another
	start []int64
}

// repair is one video being put right.
type repair struct {
	pool *Pool
	nzb  *NZB
	lay  *Layout
	out  *os.File // the video, zeros where articles were lost
	work *os.File
	end  int64 // of the recovery slices in work
	set  *par2Set
}

// Repair works out the lost articles of a downloaded video from the post's
// PAR2 files, and writes them into out, which holds lay's video with zeros in
// their place. work is an empty file for it to use.
func Repair(ctx context.Context, pool *Pool, nzb *NZB, lay *Layout, out, work *os.File, lost []Article) error {
	if len(lost) == 0 {
		return nil
	}
	r := &repair{pool: pool, nzb: nzb, lay: lay, out: out, work: work}
	vols, err := r.index(ctx)
	if err != nil {
		return err
	}
	if err := r.match(ctx, lost); err != nil {
		return err
	}
	gone, err := r.lostSlices(ctx, lost)
	if err != nil {
		return err
	}
	// Reading everything that's left can turn up more that's gone.
	for range 4 {
		if err := r.collect(ctx, vols, len(gone)); err != nil {
			return err
		}
		more, err := r.solve(ctx, gone)
		if err != nil {
			return err
		}
		if len(more) == 0 {
			return nil
		}
		for i := range more {
			gone[i] = true
		}
	}
	return ErrBeyondRepair
}

// ---------- reading PAR2 files ----------

type par2Vol struct {
	file   int
	slices int // how many recovery slices its name says it has; 0 = none said
	read   bool
}

// index reads PAR2 files, smallest first, until the post's files and their
// checksums are known, and returns the ones there are.
func (r *repair) index(ctx context.Context) ([]*par2Vol, error) {
	var vols []*par2Vol
	for i, f := range r.nzb.Files {
		if !par2NameRE.MatchString(f.Name()) {
			continue
		}
		v := &par2Vol{file: i}
		if m := par2VolRE.FindStringSubmatch(f.Name()); m != nil {
			v.slices, _ = strconv.Atoi(m[1])
		}
		vols = append(vols, v)
	}
	if len(vols) == 0 {
		return nil, errors.New("articles are missing and the post has no repair files")
	}
	slices.SortStableFunc(vols, func(a, b *par2Vol) int {
		return int(min(max(r.nzb.Files[a.file].Bytes()-r.nzb.Files[b.file].Bytes(), -1), 1))
	})
	var last error
	sets := map[[16]byte]*par2Set{}
	for _, v := range vols {
		if err := r.readVol(ctx, v, sets); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			last = err
			continue
		}
		// A post can have a set for each of its videos.
		for _, s := range sets {
			if s.complete() && r.covers(s) {
				r.set = s
				return vols, nil
			}
		}
	}
	if last == nil {
		last = errors.New("the post's repair files aren't for this video")
	}
	return nil, last
}

func (s *par2Set) complete() bool {
	if s.size == 0 || len(s.ids) == 0 {
		return false
	}
	for _, id := range s.ids {
		if s.descs[id] == nil || s.sums[id] == nil {
			return false
		}
	}
	return true
}

// covers says whether a set is for the files the video is in. Names can be
// hidden, so sizes count too.
func (r *repair) covers(s *par2Set) bool {
	names, sizes := map[string]bool{}, map[int64]bool{}
	for _, d := range s.descs {
		names[strings.ToLower(d.name)], sizes[d.length] = true, true
	}
	return !slices.ContainsFunc(r.lay.Files, func(fl FileLayout) bool {
		return !sizes[fl.Size] && !names[strings.ToLower(r.nzb.Files[fl.Index].Name())]
	})
}

// readVol reads one PAR2 file's packets; recovery slices of the set in use
// go to the work file. Parts of it that are gone cost only their packets.
func (r *repair) readVol(ctx context.Context, v *par2Vol, sets map[[16]byte]*par2Set) error {
	v.read = true
	fl, err := r.sizeOf(ctx, v.file, 0)
	if err != nil {
		return err
	}
	f := NewFile(r.pool, r.nzb, &Layout{Size: fl.Size, Files: []FileLayout{fl}, Pieces: []Piece{{Len: fl.Size}}})
	f.Ahead, f.Bulk, f.Lost = 16, true, func(Article) {}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pr, pw := io.Pipe()
	defer pr.Close()
	go func() {
		err := errCrashed
		defer func() { pw.CloseWithError(err) }()
		if _, err = f.WriteRange(Background(ctx), pw, 0, fl.Size); err == nil {
			err = io.EOF
		}
	}()
	err = readPackets(pr, func(set [16]byte, kind string, body []byte) error {
		s := sets[set]
		if s == nil {
			s = &par2Set{id: set, descs: map[[16]byte]*par2File{}, sums: map[[16]byte][]par2Sum{}, recovery: map[uint32]int64{}}
			sets[set] = s
		}
		return s.add(r, kind, body)
	})
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

// readPackets calls fn with each whole packet in a PAR2 file, skipping over
// what's damaged.
func readPackets(rd io.Reader, fn func(set [16]byte, kind string, body []byte) error) error {
	br := bufio.NewReaderSize(rd, 1<<20)
	for {
		head, err := br.Peek(par2Head)
		if err != nil {
			return err
		}
		n := int64(binary.LittleEndian.Uint64(head[8:]))
		if !bytes.HasPrefix(head, par2Magic) || n < par2Head || n%4 != 0 || n > maxSliceSize+par2Head+4 {
			// Look for the next packet.
			skip := 1
			buf, _ := br.Peek(br.Buffered())
			if i := bytes.Index(buf[1:], par2Magic); i >= 0 {
				skip = i + 1
			} else if len(buf) > len(par2Magic) {
				skip = len(buf) - len(par2Magic) + 1
			}
			_, _ = br.Discard(skip)
			continue
		}
		var sum, set [16]byte
		copy(sum[:], head[16:])
		copy(set[:], head[32:])
		kind := string(head[48:64])
		h := md5.New()
		h.Write(head[32:64])
		// A damaged packet's length can't be trusted, so its body is only
		// looked at, not taken, when it fits in the buffer.
		if n <= int64(br.Size()) {
			whole, err := br.Peek(int(n))
			if err != nil {
				_, _ = br.Discard(1)
				continue
			}
			h.Write(whole[par2Head:])
			if !bytes.Equal(h.Sum(nil), sum[:]) {
				_, _ = br.Discard(1)
				continue
			}
			if err := fn(set, kind, whole[par2Head:]); err != nil {
				return err
			}
			_, _ = br.Discard(int(n))
			continue
		}
		_, _ = br.Discard(par2Head)
		var body bytes.Buffer
		if _, err := io.CopyN(&body, br, n-par2Head); err != nil {
			return err
		}
		h.Write(body.Bytes())
		if bytes.Equal(h.Sum(nil), sum[:]) {
			if err := fn(set, kind, body.Bytes()); err != nil {
				return err
			}
		}
	}
}

func (s *par2Set) add(r *repair, kind string, b []byte) error {
	switch kind {
	case par2TypeMain:
		if len(b) < 12 || s.size != 0 {
			return nil
		}
		size, n := int64(binary.LittleEndian.Uint64(b)), int(binary.LittleEndian.Uint32(b[8:]))
		if size <= 0 || size%4 != 0 || size > maxSliceSize || n > 32768 || len(b) < 12+16*n {
			return nil
		}
		s.size = size
		for i := range n {
			s.ids = append(s.ids, [16]byte(b[12+16*i:]))
		}
	case par2TypeDesc:
		if len(b) < 56 {
			return nil
		}
		f := &par2File{id: [16]byte(b), head: [16]byte(b[32:]), length: int64(binary.LittleEndian.Uint64(b[48:])),
			name: strings.TrimRight(string(b[56:]), "\x00"), at: -1}
		if f.length >= 0 {
			s.descs[f.id] = f
		}
	case par2TypeIFSC:
		if len(b) < 16 {
			return nil
		}
		sums := []par2Sum{}
		for x := b[16:]; len(x) >= 20; x = x[20:] {
			sums = append(sums, par2Sum{md5: [16]byte(x), crc: binary.LittleEndian.Uint32(x[16:])})
		}
		s.sums[[16]byte(b)] = sums
	case par2TypeRecv:
		// Only once it's known to be the set that's needed: the first files
		// read are small, and are read again if they turn out to matter.
		if r.set != s || int64(len(b)) != 4+s.size {
			return nil
		}
		e := binary.LittleEndian.Uint32(b)
		if _, have := s.recovery[e]; have {
			return nil
		}
		if _, err := r.work.WriteAt(b[4:], r.end); err != nil {
			return err
		}
		s.recovery[e] = r.end
		r.end += s.size
	}
	return nil
}

// collect reads PAR2 files until there's a recovery slice for each lost one.
func (r *repair) collect(ctx context.Context, vols []*par2Vol, want int) error {
	if want > maxLostSlices {
		return ErrBeyondRepair
	}
	for _, v := range vols {
		// What index read was before the set was known.
		if len(r.set.recovery) == 0 {
			v.read = false
		}
	}
	for len(r.set.recovery) < want {
		// The smallest that has all that's still needed, else the biggest.
		var next *par2Vol
		short := want - len(r.set.recovery)
		for _, v := range vols {
			if v.read {
				continue
			}
			if next == nil || v.slices > next.slices && next.slices < short || v.slices >= short && v.slices < next.slices {
				next = v
			}
		}
		if next == nil {
			return fmt.Errorf("%w: %d blocks are lost and there are %d to repair them with", ErrBeyondRepair, want, len(r.set.recovery))
		}
		if err := r.readVol(ctx, next, map[[16]byte]*par2Set{r.set.id: r.set}); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			slog.Debug("usenet repair file", "file", r.nzb.Files[next.file].Name(), "err", err)
		}
	}
	return nil
}

// ---------- the post's files ----------

// sizeOf is how an NZB file is split. length is its size when it's known,
// for files whose articles don't say because the first ones are gone.
func (r *repair) sizeOf(ctx context.Context, i int, length int64) (FileLayout, error) {
	for _, fl := range r.lay.Files {
		if fl.Index == i {
			return fl, nil
		}
	}
	segs := r.nzb.Files[i].Segments
	var last error
	for k := 0; k < len(segs) && k < 4; k++ {
		body, err := r.pool.Body(Background(ctx), segs[k].ID)
		if err != nil {
			last = err
			if !errors.Is(err, ErrMissing) {
				return FileLayout{}, err
			}
			continue
		}
		p, err := decodeYEnc(body)
		if err != nil {
			last = fmt.Errorf("%w: %w", errDamaged, err)
			continue
		}
		fl := FileLayout{Index: i, Size: p.Size, PartSize: int64(len(p.Data))}
		if fl.Size <= 0 {
			fl.Size = max(length, int64(len(p.Data)))
		}
		if k > 0 {
			fl.PartSize = p.Begin / int64(k)
		} else if len(segs) == 1 {
			fl.PartSize = max(fl.Size, 1)
		}
		if fl.PartSize <= 0 || (fl.Size+fl.PartSize-1)/fl.PartSize != int64(len(segs)) {
			return FileLayout{}, fmt.Errorf("file %q isn't split evenly", p.Name)
		}
		return fl, nil
	}
	return FileLayout{}, last
}

// match finds which of the post's files each file in the set is.
func (r *repair) match(ctx context.Context, lost []Article) error {
	s := r.set
	used := map[int]bool{}
	inLay := map[int]bool{}
	for _, fl := range r.lay.Files {
		inLay[fl.Index] = true
	}
	byName := map[string][]int{}
	for i, f := range r.nzb.Files {
		if n := strings.ToLower(f.Name()); n != "" && !par2NameRE.MatchString(n) {
			byName[n] = append(byName[n], i)
		}
	}
	at := map[[16]byte]int{}
	var hidden []*par2File
	for _, id := range s.ids {
		d := s.descs[id]
		if is := byName[strings.ToLower(d.name)]; len(is) == 1 {
			at[id], used[is[0]] = is[0], true
			continue
		}
		hidden = append(hidden, d)
	}
	if len(hidden) > 0 {
		// Their names are hidden: go by how they start.
		type start struct {
			file int
			head [16]byte
			ok   bool
		}
		var left []*start
		for i, f := range r.nzb.Files {
			if !used[i] && !par2NameRE.MatchString(f.Name()) {
				left = append(left, &start{file: i})
			}
		}
		var wg sync.WaitGroup
		sem := make(chan struct{}, 8)
		var mu sync.Mutex
		var bad error
		for _, st := range left {
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				fl, err := r.sizeOf(ctx, st.file, 0)
				if err == nil {
					f := NewFile(r.pool, r.nzb, &Layout{Size: fl.Size, Files: []FileLayout{fl}, Pieces: []Piece{{Len: fl.Size}}})
					p := make([]byte, min(16<<10, fl.Size))
					if _, err = f.ReadAtContext(Background(ctx), p, 0); err == nil {
						st.head, st.ok = md5.Sum(p), true
					}
				}
				if err != nil && !errors.Is(err, ErrMissing) && !errors.Is(err, errDamaged) {
					mu.Lock()
					bad = err
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, d := range hidden {
			for _, st := range left {
				if st.ok && !used[st.file] && st.head == d.head {
					at[d.id], used[st.file] = st.file, true
					break
				}
			}
		}
		// One whose start is gone goes by its size, when no other has it.
		for _, d := range hidden {
			if _, ok := at[d.id]; ok {
				continue
			}
			same := 0
			for _, o := range hidden {
				if _, ok := at[o.id]; !ok && o.length == d.length {
					same++
				}
			}
			var is []int
			for _, fl := range r.lay.Files {
				if !used[fl.Index] && fl.Size == d.length {
					is = append(is, fl.Index)
				}
			}
			if same == 1 && len(is) == 1 {
				at[d.id], used[is[0]] = is[0], true
			}
		}
		if len(at) < len(s.ids) && bad != nil {
			return bad // a server that didn't answer isn't a missing file
		}
	}
	for i := range inLay {
		if !used[i] && slices.ContainsFunc(lost, func(a Article) bool { return a.File == i }) {
			return errors.New("the post's repair files aren't for this video")
		}
	}
	for _, id := range s.ids {
		d := s.descs[id]
		if len(s.sums[id]) != d.slices(s.size) {
			return errors.New("the post's repair files are damaged")
		}
		d.sums, d.first = s.sums[id], s.total
		s.total += len(d.sums)
		s.files = append(s.files, d)
		i, ok := at[id]
		if !ok {
			continue
		}
		fl, err := r.sizeOf(ctx, i, d.length)
		if err != nil || fl.Size != d.length {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err != nil && !errors.Is(err, ErrMissing) && !errors.Is(err, errDamaged) {
				return err
			}
			if inLay[i] {
				return errors.New("the post's repair files aren't for this video")
			}
			continue // counted as gone
		}
		d.at = len(s.found.Files)
		s.start = append(s.start, s.found.Size)
		s.found.Files = append(s.found.Files, fl)
		s.found.Pieces = append(s.found.Pieces, Piece{File: d.at, Len: fl.Size})
		s.found.Size += fl.Size
	}
	if s.total == 0 || s.total > 32768 {
		return errors.New("the post's repair files are damaged")
	}
	// A set over a whole season would mean reading all of it for one episode.
	if s.found.Size > 3*r.lay.Size+2<<30 {
		return errors.New("the post's repair files are for much more than this video")
	}
	return nil
}

// lostSlices lists the slices that lost articles were in, asking about the
// articles the download didn't need.
func (r *repair) lostSlices(ctx context.Context, lost []Article) (map[int]bool, error) {
	s := r.set
	gone := map[int]bool{}
	mark := func(d *par2File, seg int) {
		part := s.found.Files[d.at].PartSize
		a, b := int64(seg)*part, min(int64(seg+1)*part, d.length)
		for i := a / s.size; i*s.size < b; i++ {
			gone[d.first+int(i)] = true
		}
	}
	known := map[Article]bool{}
	for _, a := range lost {
		known[a] = true
	}
	asked := map[string]Article{}
	var ids []string
	files := map[int]*par2File{}
	for _, d := range s.files {
		if d.at < 0 {
			for i := range d.sums {
				gone[d.first+i] = true
			}
			continue
		}
		i := s.found.Files[d.at].Index
		files[i] = d
		for seg, sg := range r.nzb.Files[i].Segments {
			if a := (Article{i, seg}); known[a] {
				mark(d, seg)
			} else if !r.stored(a) {
				asked[sg.ID] = a
				ids = append(ids, sg.ID)
			}
		}
	}
	// Asked on a few connections: a server can take its time over each.
	var mu sync.Mutex
	var wg sync.WaitGroup
	var bad error
	sem := make(chan struct{}, 4)
	for batch := range slices.Chunk(ids, 200) {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			mu.Lock()
			stop := bad != nil || len(gone) > maxLostSlices
			mu.Unlock()
			if stop {
				return
			}
			missing, err := r.pool.missing(Background(ctx), batch)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				bad = err
			}
			for _, id := range missing {
				a := asked[id]
				mark(files[a.File], a.Seg)
			}
		}()
	}
	wg.Wait()
	if bad != nil {
		return nil, bad
	}
	if len(gone) > maxLostSlices {
		return nil, ErrBeyondRepair
	}
	return gone, nil
}

// stored says whether the downloaded video holds all of an article.
func (r *repair) stored(a Article) bool {
	if r.lay.AES != nil {
		return false
	}
	for k, fl := range r.lay.Files {
		if fl.Index != a.File {
			continue
		}
		from := int64(a.Seg) * fl.PartSize
		to := min(from+fl.PartSize, fl.Size)
		for _, pc := range r.lay.Pieces {
			if pc.File == k && pc.Off <= from && pc.Off+pc.Len >= to {
				return true
			}
		}
	}
	return false
}

// read fills p with a set file's bytes at off, zeros past its end: from the
// downloaded video where it's there, else from the news servers.
func (r *repair) read(ctx context.Context, net *File, d *par2File, p []byte, off int64) error {
	clear(p)
	if off >= d.length {
		return nil
	}
	p = p[:min(int64(len(p)), d.length-off)]
	index := r.set.found.Files[d.at].Index
	type run struct{ from, to int64 }
	need := []run{{off, off + int64(len(p))}}
	pos := int64(0)
	for _, pc := range r.lay.Pieces {
		at := pos
		pos += pc.Len
		if r.lay.AES != nil || r.lay.Files[pc.File].Index != index {
			continue
		}
		from, to := max(off, pc.Off), min(off+int64(len(p)), pc.Off+pc.Len)
		if from >= to {
			continue
		}
		if _, err := r.out.ReadAt(p[from-off:to-off], at+from-pc.Off); err != nil {
			return err
		}
		var rest []run
		for _, n := range need {
			if n.from < from {
				rest = append(rest, run{n.from, min(n.to, from)})
			}
			if n.to > to {
				rest = append(rest, run{max(n.from, to), n.to})
			}
		}
		need = rest
	}
	for _, n := range need {
		if n.from < n.to {
			if _, err := net.read(ctx, p[n.from-off:n.to-off], r.set.start[d.at]+n.from, false); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------- arithmetic ----------

// solve works out the lost slices and writes them where they belong. It
// returns slices found to be gone or damaged on the way, when there were any.
func (r *repair) solve(ctx context.Context, gone map[int]bool) ([]int, error) {
	s := r.set
	lost := make([]int, 0, len(gone))
	for i := range gone {
		lost = append(lost, i)
	}
	slices.Sort(lost)
	bases := par2Bases(s.total)
	if len(bases) < s.total {
		return nil, errors.New("the post's repair files are damaged")
	}
	var exps []uint32
	for e := range s.recovery {
		exps = append(exps, e)
	}
	slices.Sort(exps)
	exps = exps[:min(len(exps), len(lost)+8)]
	lb := make([]uint16, len(lost))
	for k, i := range lost {
		lb[k] = bases[i]
	}
	rows, inv := solveRecovery(lb, exps)
	if rows == nil {
		return nil, ErrBeyondRepair
	}
	m := len(lost)
	slog.Info("usenet repair", "file", r.lay.Name, "lost", m, "blocks", s.total, "size", s.size)
	net := NewFile(r.pool, r.nzb, &s.found)
	bg := Background(ctx)
	width := min(s.size, maxPass, max(int64(repairMemory/(2*m)), 64<<10)&^7)
	workers := max(runtime.GOMAXPROCS(0)-1, 1)
	each := func(n int, fn func(int)) {
		var wg sync.WaitGroup
		next := make(chan int)
		for range min(workers, n) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := range next {
					fn(i)
				}
			}()
		}
		for i := range n {
			next <- i
		}
		close(next)
		wg.Wait()
	}
	acc, rec := make([][]byte, m), make([][]byte, m)
	for i := range acc {
		acc[i], rec[i] = make([]byte, width), make([]byte, width)
	}
	type block struct {
		i    int
		data []byte
		err  error
	}
	for from := int64(0); from < s.size; from += width {
		w := min(width, s.size-from)
		for j, row := range rows {
			if _, err := r.work.ReadAt(acc[j][:w], s.recovery[exps[row]]+from); err != nil {
				return nil, err
			}
		}
		// Slices are read a few at a time, and added in as they come.
		rctx, cancel := context.WithCancel(bg)
		todo, got := make(chan [2]int), make(chan block, 2)
		var readers sync.WaitGroup
		free := make(chan []byte, 8)
		for range 6 {
			free <- nil
			readers.Add(1)
			go func() {
				defer readers.Done()
				for t := range todo {
					var buf []byte
					select {
					case buf = <-free:
					case <-rctx.Done():
						continue
					}
					if buf == nil {
						buf = make([]byte, width)
					}
					d := s.files[t[0]]
					err := r.read(rctx, net, d, buf[:w], int64(t[1])*s.size+from)
					select {
					case got <- block{d.first + t[1], buf, err}:
					case <-rctx.Done():
					}
				}
			}()
		}
		go func() {
			defer func() { close(todo); readers.Wait(); close(got) }()
			for fi, d := range s.files {
				for k := range d.sums {
					if gone[d.first+k] {
						continue
					}
					select {
					case todo <- [2]int{fi, k}:
					case <-rctx.Done():
						return
					}
				}
			}
		}()
		var more []int
		var fail error
		for b := range got {
			switch {
			case fail != nil:
			case errors.Is(b.err, ErrMissing), errors.Is(b.err, errDamaged):
				more = append(more, b.i)
			case b.err != nil:
				fail = b.err
				cancel()
			case w == s.size && crc32.ChecksumIEEE(b.data) != r.sum(b.i).crc:
				more = append(more, b.i)
			case len(more) == 0:
				each(m, func(j int) { gfMulAdd(acc[j][:w], b.data[:w], gfPow(bases[b.i], exps[rows[j]])) })
			}
			if len(more) > maxLostSlices && fail == nil {
				fail = ErrBeyondRepair
				cancel()
			}
			select {
			case free <- b.data:
			default:
			}
		}
		cancel()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if fail != nil || len(more) > 0 {
			return more, fail
		}
		each(m, func(k int) {
			clear(rec[k])
			for j := range m {
				gfMulAdd(rec[k][:w], acc[j][:w], inv[k][j])
			}
		})
		for k := range rec {
			if _, err := r.work.WriteAt(rec[k][:w], r.end+int64(k)*s.size+from); err != nil {
				return nil, err
			}
		}
	}
	// Nothing is written to the video until every slice checks out.
	for k, i := range lost {
		h := md5.New()
		if _, err := io.Copy(h, io.NewSectionReader(r.work, r.end+int64(k)*s.size, s.size)); err != nil {
			return nil, err
		}
		if want := r.sum(i).md5; !bytes.Equal(h.Sum(nil), want[:]) {
			return nil, errors.New("the repaired data doesn't match the post's checksums")
		}
	}
	return nil, r.patch(lost)
}

func (r *repair) sum(i int) par2Sum {
	d := r.fileOf(i)
	return d.sums[i-d.first]
}

func (r *repair) fileOf(i int) *par2File {
	fs := r.set.files
	k, _ := slices.BinarySearchFunc(fs, i, func(d *par2File, i int) int {
		switch {
		case i < d.first:
			return 1
		case i >= d.first+len(d.sums):
			return -1
		}
		return 0
	})
	return fs[k]
}

// patch writes the recovered slices over the video.
func (r *repair) patch(lost []int) error {
	if r.lay.AES != nil {
		return r.patchAES(lost)
	}
	for k, i := range lost {
		d := r.fileOf(i)
		if d.at < 0 {
			continue
		}
		off := int64(i-d.first) * r.set.size
		if err := r.eachPiece(d, off, min(off+r.set.size, d.length), func(at, from, to int64) error {
			_, err := io.Copy(io.NewOffsetWriter(r.out, at), io.NewSectionReader(r.work, r.end+int64(k)*r.set.size+from-off, to-from))
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// eachPiece calls fn with the parts of [from, to) of a set file that are in
// the layout: where each is in the layout's bytes, and in the file.
func (r *repair) eachPiece(d *par2File, from, to int64, fn func(at, from, to int64) error) error {
	index, pos := r.set.found.Files[d.at].Index, int64(0)
	for _, pc := range r.lay.Pieces {
		if a, b := max(from, pc.Off), min(to, pc.Off+pc.Len); a < b && r.lay.Files[pc.File].Index == index {
			if err := fn(pos+a-pc.Off, a, b); err != nil {
				return err
			}
		}
		pos += pc.Len
	}
	return nil
}

// patchAES decrypts what was recovered on its way to the video. A block is
// decrypted with the one before it, which may not have been lost, so the
// stored bytes around each run are put together first.
func (r *repair) patchAES(lost []int) error {
	at := map[int]int{}
	for k, i := range lost {
		at[i] = k
	}
	f := NewFile(r.pool, r.nzb, r.lay)
	f.patched = func(p []byte, file int, off int64) bool {
		for _, d := range r.set.files {
			if d.at < 0 || r.set.found.Files[d.at].Index != r.lay.Files[file].Index {
				continue
			}
			for n := 0; n < len(p); {
				i := (off + int64(n)) / r.set.size
				k, ok := at[d.first+int(i)]
				if !ok {
					return false
				}
				in := off + int64(n) - i*r.set.size
				c := min(int64(len(p)-n), r.set.size-in)
				if _, err := r.work.ReadAt(p[n:n+int(c)], r.end+int64(k)*r.set.size+in); err != nil {
					return false
				}
				n += int(c)
			}
			return true
		}
		return false
	}
	ctx := Background(context.Background())
	for _, i := range lost {
		d := r.fileOf(i)
		if d.at < 0 {
			continue
		}
		off := int64(i-d.first) * r.set.size
		if err := r.eachPiece(d, off, min(off+r.set.size, d.length), func(at, from, to int64) error {
			// Whole blocks change, and the one after them.
			a := max(at/aes.BlockSize*aes.BlockSize-r.lay.AES.Skip, 0)
			b := min(at+to-from-r.lay.AES.Skip+2*aes.BlockSize, r.lay.Size)
			if a >= b {
				return nil
			}
			_, err := f.WriteRange(ctx, io.NewOffsetWriter(r.out, a), a, b-a)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}
