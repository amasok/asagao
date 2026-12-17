package textdiff

// run is a run of pieces with the same Op. a holds the indexes into a (Equal, Delete), b
// the indexes into b (Equal, Insert).
type run struct {
	op   Op
	a, b []int
}

func (r run) len() int {
	if r.op == Insert {
		return len(r.b)
	}
	return len(r.a)
}

// block is either an Equal run (eq) or a change: the deletes and the inserts between two
// Equal runs.
type block struct {
	equal    bool
	a, b     []int // Equal: both; change: deleted indexes of a, inserted indexes of b
	del, ins []int
}

// group turns an edit script into runs, with the deletes of each change before its inserts.
func group(ops []Op) []run {
	return fromBlocks(toBlocks(ops))
}

func toBlocks(ops []Op) []block {
	var blocks []block
	x, y := 0, 0
	cur := func(equal bool) *block {
		if len(blocks) == 0 || blocks[len(blocks)-1].equal != equal {
			blocks = append(blocks, block{equal: equal})
		}
		return &blocks[len(blocks)-1]
	}
	for _, o := range ops {
		switch o {
		case Equal:
			bl := cur(true)
			bl.a = append(bl.a, x)
			bl.b = append(bl.b, y)
			x++
			y++
		case Delete:
			bl := cur(false)
			bl.del = append(bl.del, x)
			x++
		case Insert:
			bl := cur(false)
			bl.ins = append(bl.ins, y)
			y++
		}
	}
	return blocks
}

func fromBlocks(blocks []block) []run {
	var runs []run
	for _, bl := range blocks {
		if bl.equal {
			runs = append(runs, run{op: Equal, a: bl.a, b: bl.b})
			continue
		}
		if len(bl.del) > 0 {
			runs = append(runs, run{op: Delete, a: bl.del})
		}
		if len(bl.ins) > 0 {
			runs = append(runs, run{op: Insert, b: bl.ins})
		}
	}
	return runs
}

// cleanup joins near edits (design-diff.md 4.2 step 5): an Equal run between two changes,
// no longer than either change, becomes part of one change, so that "送信" → "ログイン"
// reads as [-送信-]{+ログイン+} and not as small pieces. It repeats until nothing changes.
func cleanup(runs []run) []run {
	blocks := toBlocksFromRuns(runs)
	for changed := true; changed; {
		changed = false
		for i := 1; i+1 < len(blocks); i++ {
			eq, p, n := blocks[i], blocks[i-1], blocks[i+1]
			if !eq.equal || p.equal || n.equal {
				continue
			}
			l := len(eq.a)
			if l > len(p.del)+len(p.ins) || l > len(n.del)+len(n.ins) {
				continue
			}
			merged := block{
				del: concat(p.del, eq.a, n.del),
				ins: concat(p.ins, eq.b, n.ins),
			}
			blocks = append(blocks[:i-1], append([]block{merged}, blocks[i+2:]...)...)
			changed = true
			i--
		}
	}
	return fromBlocks(blocks)
}

func toBlocksFromRuns(runs []run) []block {
	var blocks []block
	for _, r := range runs {
		if r.op == Equal {
			blocks = append(blocks, block{equal: true, a: r.a, b: r.b})
			continue
		}
		if len(blocks) == 0 || blocks[len(blocks)-1].equal {
			blocks = append(blocks, block{})
		}
		bl := &blocks[len(blocks)-1]
		if r.op == Delete {
			bl.del = append(bl.del, r.a...)
		} else {
			bl.ins = append(bl.ins, r.b...)
		}
	}
	return blocks
}

func concat(xs ...[]int) []int {
	n := 0
	for _, x := range xs {
		n += len(x)
	}
	out := make([]int, 0, n)
	for _, x := range xs {
		out = append(out, x...)
	}
	return out
}
