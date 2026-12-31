package usenet

import (
	"encoding/binary"
	"sync"
)

// The field PAR2 counts in: 16-bit words, with 0x1100B as its polynomial.

const gfOrder = 65535

var gfTables = sync.OnceValue(func() *struct {
	exp [2 * gfOrder]uint16
	log [gfOrder + 1]uint32
} {
	t := new(struct {
		exp [2 * gfOrder]uint16
		log [gfOrder + 1]uint32
	})
	x := uint32(1)
	for i := range uint32(gfOrder) {
		t.exp[i], t.exp[i+gfOrder] = uint16(x), uint16(x)
		t.log[x] = i
		if x <<= 1; x > 0xFFFF {
			x ^= 0x1100B
		}
	}
	return t
})

func gfMul(a, b uint16) uint16 {
	if a == 0 || b == 0 {
		return 0
	}
	t := gfTables()
	return t.exp[t.log[a]+t.log[b]]
}

func gfInv(a uint16) uint16 {
	t := gfTables()
	return t.exp[(gfOrder-t.log[a])%gfOrder]
}

func gfPow(a uint16, n uint32) uint16 {
	if a == 0 {
		return 0
	}
	t := gfTables()
	return t.exp[uint64(t.log[a])*uint64(n)%gfOrder]
}

// gfMulAdd adds c times src to dst, both little-endian words of the same
// even length.
func gfMulAdd(dst, src []byte, c uint16) {
	if c == 0 {
		return
	}
	var lo, hi [256]uint64
	for i := 1; i < 256; i++ {
		lo[i], hi[i] = uint64(gfMul(uint16(i), c)), uint64(gfMul(uint16(i)<<8, c))
	}
	n := len(src) &^ 7
	dst = dst[:len(src)]
	for i := 0; i < n; i += 8 {
		x := binary.LittleEndian.Uint64(src[i:])
		r := lo[x&0xFF] ^ hi[x>>8&0xFF] |
			(lo[x>>16&0xFF]^hi[x>>24&0xFF])<<16 |
			(lo[x>>32&0xFF]^hi[x>>40&0xFF])<<32 |
			(lo[x>>48&0xFF]^hi[x>>56])<<48
		binary.LittleEndian.PutUint64(dst[i:], binary.LittleEndian.Uint64(dst[i:])^r)
	}
	for i := n; i+1 < len(src); i += 2 {
		r := lo[src[i]] ^ hi[src[i+1]]
		dst[i] ^= byte(r)
		dst[i+1] ^= byte(r >> 8)
	}
}

// par2Bases are the numbers PAR2 gives the first n input blocks: the powers
// of two whose exponent shares no factor with 65535.
func par2Bases(n int) []uint16 {
	t := gfTables()
	out := make([]uint16, 0, n)
	for l := 1; len(out) < n && l < gfOrder; l++ {
		if l%3 != 0 && l%5 != 0 && l%17 != 0 && l%257 != 0 {
			out = append(out, t.exp[l])
		}
	}
	return out
}

// solveRecovery picks len(bases) of the recovery blocks and returns, for
// each missing block, what to multiply each by to get it back: out[k][j] is
// for missing block k and recovery block rows[j]. nil when they don't settle it.
func solveRecovery(bases []uint16, exponents []uint32) (rows []int, out [][]uint16) {
	m, n := len(bases), len(exponents)
	if n < m {
		return nil, nil
	}
	a := make([][]uint16, n) // the equations, then how each was made of the originals
	at := make([]int, n)
	for j := range a {
		a[j] = make([]uint16, m)
		for k, b := range bases {
			a[j][k] = gfPow(b, exponents[j])
		}
		at[j] = j
	}
	// Find m independent rows first, so only those are worked with.
	tmp := make([][]uint16, n)
	for j := range a {
		tmp[j] = append([]uint16(nil), a[j]...)
	}
	for k := range m {
		p := k
		for p < n && tmp[p][k] == 0 {
			p++
		}
		if p == n {
			return nil, nil
		}
		tmp[k], tmp[p] = tmp[p], tmp[k]
		at[k], at[p] = at[p], at[k]
		inv := gfInv(tmp[k][k])
		for j := k + 1; j < n; j++ {
			if f := gfMul(tmp[j][k], inv); f != 0 {
				for x := k; x < m; x++ {
					tmp[j][x] ^= gfMul(f, tmp[k][x])
				}
			}
		}
	}
	rows = at[:m:m]
	w := make([][]uint16, m)
	for i, j := range rows {
		w[i] = make([]uint16, 2*m)
		copy(w[i], a[j])
		w[i][m+i] = 1
	}
	for k := range m {
		p := k
		for p < m && w[p][k] == 0 {
			p++
		}
		if p == m {
			return nil, nil
		}
		w[k], w[p] = w[p], w[k]
		inv := gfInv(w[k][k])
		for x := range w[k] {
			w[k][x] = gfMul(w[k][x], inv)
		}
		for j := range m {
			if f := w[j][k]; j != k && f != 0 {
				for x := range w[j] {
					w[j][x] ^= gfMul(f, w[k][x])
				}
			}
		}
	}
	out = make([][]uint16, m)
	for k := range out {
		out[k] = w[k][m:]
	}
	return rows, out
}
