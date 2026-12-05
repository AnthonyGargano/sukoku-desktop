package sudoku

import (
	"fmt"
	"math/bits"
	"strings"
)

// Technique is a human solving technique, ordered from easiest to hardest.
type Technique int

const (
	TechNone Technique = iota
	TechNakedSingle
	TechHiddenSingle
	TechPointing  // a box's candidates for a digit all lie in one row or column
	TechClaiming  // a row's or column's candidates for a digit all lie in one box
	TechNakedPair // two cells in a house share the same two candidates
	TechBeyond    // not solvable with the techniques above
)

func (t Technique) String() string {
	switch t {
	case TechNone:
		return "none"
	case TechNakedSingle:
		return "naked single"
	case TechHiddenSingle:
		return "hidden single"
	case TechPointing:
		return "pointing pair"
	case TechClaiming:
		return "box/line reduction"
	case TechNakedPair:
		return "naked pair"
	default:
		return "beyond basic techniques"
	}
}

// Stars rates a technique from 1 to 5. Five is the hardest grade these
// techniques can report.
func (t Technique) Stars() int {
	switch {
	case t <= TechNakedSingle:
		return 1
	case t == TechHiddenSingle:
		return 2
	case t == TechPointing:
		return 3
	case t == TechClaiming:
		return 4
	default:
		return 5
	}
}

type cellPos struct{ r, c int }

// units lists the 27 houses: rows 0-8, columns 9-17, boxes 18-26 (reading order).
var units = func() (u [27][size]cellPos) {
	for i := 0; i < size; i++ {
		for j := 0; j < size; j++ {
			u[i][j] = cellPos{i, j}
			u[9+i][j] = cellPos{j, i}
			u[18+i][j] = cellPos{(i/3)*3 + j/3, (i%3)*3 + j%3}
		}
	}
	return u
}()

var boxNames = [9]string{
	"top-left", "top-middle", "top-right",
	"middle-left", "centre", "middle-right",
	"bottom-left", "bottom-middle", "bottom-right",
}

func unitName(u int) string {
	switch {
	case u < 9:
		return fmt.Sprintf("row %d", u+1)
	case u < 18:
		return fmt.Sprintf("column %d", u-8)
	default:
		return "the " + boxNames[u-18] + " box"
	}
}

func cellName(p cellPos) string { return fmt.Sprintf("row %d, col %d", p.r+1, p.c+1) }

// board is a grid plus the pencil-mark candidates a solver has deduced.
type board struct {
	g    Grid
	cand [size][size]uint16 // candidate bits 1..9 of empty cells; 0 when filled
}

func newBoard(g Grid) *board {
	b := &board{g: g}
	var rows, cols, boxes [size]uint16
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if v := g[r][c]; v != 0 {
				bit := uint16(1) << uint(v)
				rows[r] |= bit
				cols[c] |= bit
				boxes[boxIndex(r, c)] |= bit
			}
		}
	}
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if g[r][c] == 0 {
				b.cand[r][c] = fullMask &^ (rows[r] | cols[c] | boxes[boxIndex(r, c)])
			}
		}
	}
	return b
}

func (b *board) place(r, c, v int) {
	b.g[r][c] = v
	b.cand[r][c] = 0
	bit := uint16(1) << uint(v)
	for i := 0; i < size; i++ {
		b.cand[r][i] &^= bit
		b.cand[i][c] &^= bit
	}
	br, bc := (r/3)*3, (c/3)*3
	for i := br; i < br+3; i++ {
		for j := bc; j < bc+3; j++ {
			b.cand[i][j] &^= bit
		}
	}
}

func (b *board) complete() bool {
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if b.g[r][c] == 0 {
				return false
			}
		}
	}
	return true
}

// broken reports whether some empty cell has no candidates left.
func (b *board) broken() bool {
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if b.g[r][c] == 0 && b.cand[r][c] == 0 {
				return true
			}
		}
	}
	return false
}

type elimination struct {
	p    cellPos
	mask uint16
}

// step is one deduction: either a placement (singles) or candidate removals.
type step struct {
	tech   Technique
	p      cellPos
	v      int
	elims  []elimination
	reason string
}

func (s step) isPlacement() bool { return s.tech == TechNakedSingle || s.tech == TechHiddenSingle }

func (b *board) apply(s step) {
	if s.isPlacement() {
		b.place(s.p.r, s.p.c, s.v)
		return
	}
	for _, e := range s.elims {
		b.cand[e.p.r][e.p.c] &^= e.mask
	}
}

// nextStep returns the easiest available deduction. Every step either places
// a digit or removes at least one candidate, so repeated steps terminate.
func (b *board) nextStep() (step, bool) {
	if b.broken() {
		return step{}, false
	}
	for _, find := range []func() (step, bool){
		b.nakedSingle, b.hiddenSingle, b.pointing, b.claiming, b.nakedPair,
	} {
		if s, ok := find(); ok {
			return s, true
		}
	}
	return step{}, false
}

func (b *board) nakedSingle() (step, bool) {
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			m := b.cand[r][c]
			if b.g[r][c] == 0 && bits.OnesCount16(m) == 1 {
				v := bits.TrailingZeros16(m)
				p := cellPos{r, c}
				return step{
					tech: TechNakedSingle, p: p, v: v,
					reason: fmt.Sprintf("Naked single: only %d fits at %s; its row, column and box rule out every other digit.", v, cellName(p)),
				}, true
			}
		}
	}
	return step{}, false
}

// cellsWith lists the cells of a house that still have candidate v.
func (b *board) cellsWith(u, v int) []cellPos {
	bit := uint16(1) << uint(v)
	var out []cellPos
	for _, p := range units[u] {
		if b.cand[p.r][p.c]&bit != 0 {
			out = append(out, p)
		}
	}
	return out
}

func (b *board) hiddenSingle() (step, bool) {
	for u := range units {
		for v := 1; v <= 9; v++ {
			if cells := b.cellsWith(u, v); len(cells) == 1 {
				p := cells[0]
				return step{
					tech: TechHiddenSingle, p: p, v: v,
					reason: fmt.Sprintf("Hidden single: in %s, %d can only go at %s.", unitName(u), v, cellName(p)),
				}, true
			}
		}
	}
	return step{}, false
}

// eliminate collects removals of v from cells for which skip is false.
func (b *board) eliminate(u, v int, skip func(cellPos) bool) []elimination {
	bit := uint16(1) << uint(v)
	var out []elimination
	for _, p := range units[u] {
		if !skip(p) && b.cand[p.r][p.c]&bit != 0 {
			out = append(out, elimination{p, bit})
		}
	}
	return out
}

func sameRow(cells []cellPos) bool {
	for _, p := range cells[1:] {
		if p.r != cells[0].r {
			return false
		}
	}
	return true
}

func sameCol(cells []cellPos) bool {
	for _, p := range cells[1:] {
		if p.c != cells[0].c {
			return false
		}
	}
	return true
}

func sameBox(cells []cellPos) bool {
	for _, p := range cells[1:] {
		if boxIndex(p.r, p.c) != boxIndex(cells[0].r, cells[0].c) {
			return false
		}
	}
	return true
}

func (b *board) pointing() (step, bool) {
	for box := 18; box < 27; box++ {
		for v := 1; v <= 9; v++ {
			cells := b.cellsWith(box, v)
			if len(cells) < 2 {
				continue
			}
			inBox := func(p cellPos) bool { return boxIndex(p.r, p.c) == box-18 }
			var line int
			switch {
			case sameRow(cells):
				line = cells[0].r
			case sameCol(cells):
				line = 9 + cells[0].c
			default:
				continue
			}
			if elims := b.eliminate(line, v, inBox); len(elims) > 0 {
				return step{
					tech: TechPointing, v: v, elims: elims,
					reason: fmt.Sprintf("Pointing pair: in %s, %d can only be in %s, so %d is removed from the rest of %s.",
						unitName(box), v, unitName(line), v, unitName(line)),
				}, true
			}
		}
	}
	return step{}, false
}

func (b *board) claiming() (step, bool) {
	for line := 0; line < 18; line++ {
		for v := 1; v <= 9; v++ {
			cells := b.cellsWith(line, v)
			if len(cells) < 2 || !sameBox(cells) {
				continue
			}
			box := 18 + boxIndex(cells[0].r, cells[0].c)
			inLine := func(p cellPos) bool {
				if line < 9 {
					return p.r == line
				}
				return p.c == line-9
			}
			if elims := b.eliminate(box, v, inLine); len(elims) > 0 {
				return step{
					tech: TechClaiming, v: v, elims: elims,
					reason: fmt.Sprintf("Box/line reduction: in %s, %d can only be in %s, so %d is removed from the rest of that box.",
						unitName(line), v, unitName(box), v),
				}, true
			}
		}
	}
	return step{}, false
}

func (b *board) nakedPair() (step, bool) {
	for u := range units {
		cells := units[u]
		for i := 0; i < size; i++ {
			a := cells[i]
			m := b.cand[a.r][a.c]
			if bits.OnesCount16(m) != 2 {
				continue
			}
			for j := i + 1; j < size; j++ {
				o := cells[j]
				if b.cand[o.r][o.c] != m {
					continue
				}
				var elims []elimination
				for k, p := range cells {
					if k == i || k == j {
						continue
					}
					if hit := b.cand[p.r][p.c] & m; hit != 0 {
						elims = append(elims, elimination{p, hit})
					}
				}
				if len(elims) == 0 {
					continue
				}
				d1 := bits.TrailingZeros16(m)
				d2 := bits.TrailingZeros16(m &^ (1 << uint(d1)))
				return step{
					tech: TechNakedPair, elims: elims,
					reason: fmt.Sprintf("Naked pair: %s and %s can only be %d or %d, so those digits are removed from the rest of %s.",
						cellName(a), cellName(o), d1, d2, unitName(u)),
				}, true
			}
		}
	}
	return step{}, false
}

// Grade reports the hardest technique needed to solve a puzzle by logic
// alone, or TechBeyond if these techniques get stuck.
func Grade(puzzle Grid) Technique {
	b := newBoard(puzzle)
	hardest := TechNone
	for {
		s, ok := b.nextStep()
		if !ok {
			break
		}
		if s.tech > hardest {
			hardest = s.tech
		}
		b.apply(s)
	}
	if !b.complete() {
		return TechBeyond
	}
	return hardest
}

// maxExplainedSteps limits how many elimination steps a hint spells out.
const maxExplainedSteps = 3

// logicalHint applies techniques to g until a digit can be placed and
// explains how. When it gets stuck, ok is false and the returned board holds
// the candidates deduced so far.
func logicalHint(g Grid) (p cellPos, v int, tech Technique, reason string, ok bool, b *board) {
	b = newBoard(g)
	var prior []step
	for {
		s, found := b.nextStep()
		if !found {
			return cellPos{}, 0, TechNone, "", false, b
		}
		if s.isPlacement() {
			tech = s.tech
			for _, e := range prior {
				if e.tech > tech {
					tech = e.tech
				}
			}
			return s.p, s.v, tech, explain(prior, s), true, b
		}
		prior = append(prior, s)
		b.apply(s)
	}
}

func explain(prior []step, final step) string {
	if len(prior) == 0 {
		return final.reason
	}
	var sb strings.Builder
	sb.WriteString("First:\n")
	for i, s := range prior {
		if i == maxExplainedSteps {
			fmt.Fprintf(&sb, "• …plus %d more elimination(s).\n", len(prior)-maxExplainedSteps)
			break
		}
		sb.WriteString("• " + s.reason + "\n")
	}
	sb.WriteString("Then:\n" + final.reason)
	return sb.String()
}
