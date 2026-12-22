package author

import "bytes"

// Matching the lines of the committed file with the lines on screen.

const (
	// Uncommitted marks a line on screen that the commit does not have.
	Uncommitted = -1
	// Unknown marks a line that was not compared (the limits below).
	Unknown = -2
)

// Limits of one comparison. Past them only the common beginning and end are
// matched and the lines between are Unknown.
const (
	maxEdits = 2000       // insertions plus deletions among lines both sides have
	maxSteps = 50_000_000 // lines looked at
)

// Match pairs lines of now with lines of old, byte for byte: out[i] is the index
// in old of now[i], or Uncommitted, or Unknown. Pairs never cross. A
// carriage return at the end of a line is ignored on both sides.
func Match(old, now [][]byte) []int { return match(old, now, maxEdits, maxSteps) }

func match(old, now [][]byte, edits, steps int) []int {
	// lines become numbers: equal number, equal text
	ids := make(map[string]int32, len(old))
	number := func(lines [][]byte) []int32 {
		out := make([]int32, len(lines))
		for i, l := range lines {
			l = bytes.TrimSuffix(l, []byte{'\r'})
			id, ok := ids[string(l)]
			if !ok {
				id = int32(len(ids))
				ids[string(l)] = id
			}
			out[i] = id
		}
		return out
	}
	a, b := number(old), number(now)
	toOld := make([]int, len(b))
	for i := range toOld {
		toOld[i] = Uncommitted
	}
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		toOld[start] = start
		start++
	}
	ea, eb := len(a), len(b)
	for ea > start && eb > start && a[ea-1] == b[eb-1] {
		ea--
		eb--
		toOld[eb] = ea
	}
	// A line only one side has cannot be paired: leave it out, so a file
	// written anew costs nothing.
	inA, inB := make([]bool, len(ids)), make([]bool, len(ids))
	for _, id := range a[start:ea] {
		inA[id] = true
	}
	for _, id := range b[start:eb] {
		inB[id] = true
	}
	var pa, pb []int // places in a and b of the lines both have
	for i := start; i < ea; i++ {
		if inB[a[i]] {
			pa = append(pa, i)
		}
	}
	for i := start; i < eb; i++ {
		if inA[b[i]] {
			pb = append(pb, i)
		}
	}
	pairs, ok := myers(a, b, pa, pb, edits, steps)
	if !ok {
		for i := start; i < eb; i++ {
			toOld[i] = Unknown
		}
		return toOld
	}
	for _, p := range pairs {
		toOld[p[1]] = p[0]
	}
	toNow := make([]int, len(a))
	for i := range toNow {
		toNow[i] = -1
	}
	for j, i := range toOld {
		if i >= 0 {
			toNow[i] = j
		}
	}
	settle(b, toOld, toNow)
	settle(a, toNow, toOld)
	return toOld
}

// myers finds a longest common subsequence of a[pa...] and b[pb...] (E. Myers,
// "An O(ND) difference algorithm"), giving up past the limits.
func myers(a, b []int32, pa, pb []int, edits, steps int) (pairs [][2]int, ok bool) {
	n, m := len(pa), len(pb)
	if n == 0 || m == 0 {
		return nil, true
	}
	limit := min(n+m, edits)
	off := limit + 1
	v := make([]int32, 2*limit+3)
	var trace [][]int32 // v's diagonals -d..d before step d
	for d := 0; d <= limit; d++ {
		trace = append(trace, append([]int32(nil), v[off-d:off+d+1]...))
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = int(v[off+k+1])
			} else {
				x = int(v[off+k-1]) + 1
			}
			y := x - k
			for x < n && y >= 0 && y < m && a[pa[x]] == b[pb[y]] {
				x++
				y++
				steps--
			}
			steps--
			v[off+k] = int32(x)
			if x >= n && y >= m {
				return walkBack(trace, pa, pb, d), true
			}
		}
		if steps < 0 {
			return nil, false
		}
	}
	return nil, false
}

func walkBack(trace [][]int32, pa, pb []int, d int) [][2]int {
	var out [][2]int
	x, y := len(pa), len(pb)
	for ; d > 0; d-- {
		// what step d read: written by step d-1, diagonals -(d-1)..d-1
		at := func(k int) int { return int(trace[d][k+d]) }
		k := x - y
		pk := k - 1
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			pk = k + 1
		}
		px := at(pk)
		py := px - pk
		for x > px && y > py {
			x--
			y--
			out = append(out, [2]int{pa[x], pb[y]})
		}
		x, y = px, py
	}
	for x > 0 && y > 0 {
		x--
		y--
		out = append(out, [2]int{pa[x], pb[y]})
	}
	return out
}

// settle moves each run of unpaired lines as far down as its text allows, as
// git does. Without it, a function added above another may be credited with the
// other's closing brace. seq is the side with the runs, m its pairing, inv
// the other side's.
func settle(seq []int32, m, inv []int) {
	for s := len(seq) - 1; s >= 0; s-- {
		if m[s] >= 0 || (s > 0 && m[s-1] < 0) {
			continue // not the first line of a run
		}
		from, to := s, s+1
		for {
			for to < len(seq) && m[to] < 0 {
				to++
			}
			if to >= len(seq) || seq[from] != seq[to] {
				break
			}
			o := m[to]
			m[from], inv[o] = o, from
			m[to] = -1
			from++
			to++
		}
	}
}
