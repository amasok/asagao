package textdiff

// stepper counts the steps of one difference and says when they run out.
type stepper struct {
	left int
	used int
}

// step counts one step; false when there are none left.
func (s *stepper) step() bool {
	if s.used >= s.left {
		return false
	}
	s.used++
	return true
}

// diff is the edit script turning a into b: one Op per piece (Equal and Delete walk a,
// Equal and Insert walk b). The common head and tail are taken off first, and the rest is
// compared with Myers' O((N+M)·D) algorithm. found is false when more than maxD edits are
// needed or the steps run out.
func diff(a, b []int, maxD int, steps *stepper) (ops []Op, found bool) {
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}
	mid, ok := myers(a[head:len(a)-tail], b[head:len(b)-tail], maxD, steps)
	if !ok {
		return nil, false
	}
	ops = make([]Op, 0, head+len(mid)+tail)
	for range head {
		ops = append(ops, Equal)
	}
	ops = append(ops, mid...)
	for range tail {
		ops = append(ops, Equal)
	}
	return ops, true
}

// myers is the shortest edit script of a and b, if it has at most maxD edits.
func myers(a, b []int, maxD int, steps *stepper) ([]Op, bool) {
	n, m := len(a), len(b)
	if n == 0 && m == 0 {
		return nil, true
	}
	limit := min(n+m, maxD)
	off := limit + 1
	v := make([]int, 2*limit+3)
	// trace[d] is v after round d, for k in [-d, d] (index k+d).
	var trace [][]int
	for d := 0; d <= limit; d++ {
		for k := -d; k <= d; k += 2 {
			if !steps.step() {
				return nil, false
			}
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1]
			} else {
				x = v[off+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				if !steps.step() {
					return nil, false
				}
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				trace = append(trace, snapshot(v, off, d))
				return backtrack(trace, n, m), true
			}
		}
		trace = append(trace, snapshot(v, off, d))
	}
	return nil, false
}

func snapshot(v []int, off, d int) []int {
	s := make([]int, 2*d+1)
	copy(s, v[off-d:off+d+1])
	return s
}

// backtrack walks the trace from (n, m) back to (0, 0) and returns the ops in order.
func backtrack(trace [][]int, n, m int) []Op {
	var rev []Op
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		prev := trace[d-1]
		at := func(k int) int { return prev[k+d-1] }
		k := x - y
		var pk int
		if k == -d || (k != d && at(k-1) < at(k+1)) {
			pk = k + 1
		} else {
			pk = k - 1
		}
		px := at(pk)
		py := px - pk
		// The edit goes from (px, py) to (mx, my); the snake from there to (x, y).
		mx, my, op := px+1, py, Delete
		if pk == k+1 {
			mx, my, op = px, py+1, Insert
		}
		for x > mx && y > my {
			rev = append(rev, Equal)
			x--
			y--
		}
		rev = append(rev, op)
		x, y = px, py
	}
	for x > 0 && y > 0 {
		rev = append(rev, Equal)
		x--
		y--
	}
	ops := make([]Op, len(rev))
	for i, o := range rev {
		ops[len(rev)-1-i] = o
	}
	return ops
}
