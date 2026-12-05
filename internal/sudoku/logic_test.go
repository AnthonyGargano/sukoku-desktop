package sudoku

import (
	"strings"
	"testing"
)

// A famously hard puzzle that needs far more than basic techniques.
const (
	inkalaPuzzle   = "800000000003600000070090200050007000000045700000100030001000068008500010090000400"
	inkalaSolution = "812753649943682175675491283154237896369845721287169534521974368438526917796318452"
)

func TestUnits(t *testing.T) {
	for u := range units {
		seen := map[cellPos]bool{}
		for _, p := range units[u] {
			if !inBounds(p.r, p.c) || seen[p] {
				t.Fatalf("unit %d has bad or repeated cell %v", u, p)
			}
			seen[p] = true
		}
	}
	if units[9][4] != (cellPos{4, 0}) {
		t.Errorf("column 1, cell 5 = %v, want {4 0}", units[9][4])
	}
	if units[18+5][0] != (cellPos{3, 6}) {
		t.Errorf("box 6 starts at %v, want {3 6}", units[18+5][0])
	}
	for b := 0; b < 9; b++ {
		for _, p := range units[18+b] {
			if boxIndex(p.r, p.c) != b {
				t.Fatalf("box unit %d contains %v from box %d", b, p, boxIndex(p.r, p.c))
			}
		}
	}
}

func TestNewBoard_Candidates(t *testing.T) {
	b := newBoard(parseGrid(t, wikiPuzzle))
	if b.cand[0][0] != 0 {
		t.Error("filled cell should have no candidates")
	}
	// (0,2): row {5,3,7}, column {8}, box {5,3,6,9,8} -> 1,2,4
	if want := uint16(1<<1 | 1<<2 | 1<<4); b.cand[0][2] != want {
		t.Fatalf("cand(0,2) = %b, want %b", b.cand[0][2], want)
	}
}

func TestNakedSingle(t *testing.T) {
	var g Grid
	for c := 0; c < 8; c++ {
		g[0][c] = c + 1
	}
	s, ok := newBoard(g).nextStep()
	if !ok || s.tech != TechNakedSingle || s.p != (cellPos{0, 8}) || s.v != 9 {
		t.Fatalf("step = %+v ok=%v, want naked single 9 at (0,8)", s, ok)
	}
	if !strings.Contains(s.reason, "Naked single") {
		t.Errorf("reason %q should name the technique", s.reason)
	}
}

func TestHiddenSingle(t *testing.T) {
	// Four 1s leave one cell in row 0 for a 1, yet no cell has a single candidate.
	var g Grid
	g[1][3], g[2][6], g[3][0], g[7][1] = 1, 1, 1, 1
	s, ok := newBoard(g).nextStep()
	if !ok || s.tech != TechHiddenSingle || s.p != (cellPos{0, 2}) || s.v != 1 {
		t.Fatalf("step = %+v ok=%v, want hidden single 1 at (0,2)", s, ok)
	}
	if !strings.Contains(s.reason, "row 1") {
		t.Errorf("reason %q should name the row", s.reason)
	}
}

func removeCand(b *board, v int, cells ...cellPos) {
	for _, p := range cells {
		b.cand[p.r][p.c] &^= 1 << uint(v)
	}
}

func eliminatedCells(s step) map[cellPos]uint16 {
	out := map[cellPos]uint16{}
	for _, e := range s.elims {
		out[e.p] = e.mask
	}
	return out
}

func TestPointing(t *testing.T) {
	b := newBoard(Grid{})
	// In the top-left box, 5 is left only in row 0.
	removeCand(b, 5, cellPos{1, 0}, cellPos{1, 1}, cellPos{1, 2}, cellPos{2, 0}, cellPos{2, 1}, cellPos{2, 2})
	s, ok := b.pointing()
	if !ok || s.tech != TechPointing || s.v != 5 {
		t.Fatalf("step = %+v ok=%v, want pointing on 5", s, ok)
	}
	got := eliminatedCells(s)
	if len(got) != 6 {
		t.Fatalf("eliminations = %v, want row 0 columns 3-8", got)
	}
	for c := 3; c < 9; c++ {
		if got[cellPos{0, c}] != 1<<5 {
			t.Errorf("(0,%d) should lose 5", c)
		}
	}
	b.apply(s)
	if b.cand[0][4]&(1<<5) != 0 || b.cand[0][0]&(1<<5) == 0 {
		t.Error("apply should remove 5 outside the box only")
	}
}

func TestClaiming(t *testing.T) {
	b := newBoard(Grid{})
	// In row 0, 7 is left only inside the top-left box.
	for c := 3; c < 9; c++ {
		removeCand(b, 7, cellPos{0, c})
	}
	s, ok := b.claiming()
	if !ok || s.tech != TechClaiming || s.v != 7 {
		t.Fatalf("step = %+v ok=%v, want claiming on 7", s, ok)
	}
	got := eliminatedCells(s)
	if len(got) != 6 {
		t.Fatalf("eliminations = %v, want box cells outside row 0", got)
	}
	for p := range got {
		if p.r == 0 || boxIndex(p.r, p.c) != 0 {
			t.Errorf("unexpected elimination at %v", p)
		}
	}
}

func TestNakedPair(t *testing.T) {
	b := newBoard(Grid{})
	pair := uint16(1<<1 | 1<<2)
	b.cand[0][0], b.cand[0][1] = pair, pair
	s, ok := b.nakedPair()
	if !ok || s.tech != TechNakedPair {
		t.Fatalf("step = %+v ok=%v, want naked pair", s, ok)
	}
	got := eliminatedCells(s)
	if len(got) != 7 {
		t.Fatalf("eliminations = %v, want the other 7 cells of row 0", got)
	}
	for c := 2; c < 9; c++ {
		if got[cellPos{0, c}] != pair {
			t.Errorf("(0,%d) should lose 1 and 2, got %b", c, got[cellPos{0, c}])
		}
	}
	if !strings.Contains(s.reason, "row 1") {
		t.Errorf("reason %q should name the row", s.reason)
	}
}

func TestNextStep_StopsOnEmptySolvedAndBrokenBoards(t *testing.T) {
	if _, ok := newBoard(Grid{}).nextStep(); ok {
		t.Error("an empty grid has no deduction")
	}
	if _, ok := newBoard(parseGrid(t, wikiSolution)).nextStep(); ok {
		t.Error("a solved grid has no deduction")
	}
	b := newBoard(Grid{})
	b.cand[4][4] = 0
	if _, ok := b.nextStep(); ok {
		t.Error("a cell with no candidates should stop the solver")
	}
}

func TestGrade(t *testing.T) {
	if got := Grade(parseGrid(t, wikiPuzzle)); got > TechHiddenSingle {
		t.Errorf("easy puzzle graded %v, want singles", got)
	}
	if got := Grade(parseGrid(t, inkalaPuzzle)); got != TechBeyond {
		t.Errorf("Inkala puzzle graded %v, want %v", got, TechBeyond)
	}
	if got := Grade(parseGrid(t, wikiSolution)); got != TechNone {
		t.Errorf("solved grid graded %v, want %v", got, TechNone)
	}
}

func TestTechniqueStars(t *testing.T) {
	want := []int{1, 1, 2, 3, 4, 5, 5}
	for tech := TechNone; tech <= TechBeyond; tech++ {
		if got := tech.Stars(); got != want[tech] {
			t.Errorf("%v stars = %d, want %d", tech, got, want[tech])
		}
	}
}

func TestTechniqueString(t *testing.T) {
	for tech := TechNone; tech <= TechBeyond; tech++ {
		if tech.String() == "" {
			t.Errorf("Technique(%d) has no name", tech)
		}
	}
}

func TestMakePuzzle_FitsDifficulty(t *testing.T) {
	for _, diff := range []string{Easy, Medium, Hard} {
		for i := 0; i < 3; i++ {
			p, sol := MakePuzzle(diff)
			assertValidSolved(t, sol)
			if n := countClues(&p); n > CluesFor(diff) {
				t.Fatalf("%s: %d clues, want at most %d", diff, n, CluesFor(diff))
			}
			test := p
			if SolveCountMasked(&test, 2) != 1 {
				t.Fatalf("%s: puzzle is not unique", diff)
			}
			if g := Grade(p); !fitsDifficulty(diff, g) {
				t.Fatalf("%s: grade %v does not fit", diff, g)
			}
		}
	}
}

// Repeated hints must solve any Medium puzzle (all are solvable with the
// known techniques), every placement must match the solution, and at least
// one hint must explain an elimination.
func TestLogicalHint_SolvesMediumPuzzles(t *testing.T) {
	for i := 0; i < 5; i++ {
		p, sol := MakePuzzle(Medium)
		g := p
		explained := false
		for steps := 0; g != sol; steps++ {
			if steps > 81 {
				t.Fatalf("puzzle %d: hints did not terminate", i)
			}
			pos, v, tech, reason, ok, _ := logicalHint(g)
			if !ok {
				t.Fatalf("puzzle %d: no hint at step %d", i, steps)
			}
			if g[pos.r][pos.c] != 0 || sol[pos.r][pos.c] != v {
				t.Fatalf("puzzle %d: hint (%d,%d)=%d is wrong", i, pos.r, pos.c, v)
			}
			if tech >= TechPointing && strings.HasPrefix(reason, "First:") {
				explained = true
			}
			g[pos.r][pos.c] = v
		}
		if !explained {
			t.Errorf("puzzle %d: no hint used an elimination technique", i)
		}
	}
}

// Deductions are sound, so even on puzzles too hard to finish, every hint
// must agree with the solution.
func TestLogicalHint_NeverContradictsSolution(t *testing.T) {
	type pair struct{ p, sol Grid }
	cases := []pair{{parseGrid(t, inkalaPuzzle), parseGrid(t, inkalaSolution)}}
	for i := 0; i < 10; i++ {
		p, sol := MakePuzzle(Hard)
		cases = append(cases, pair{p, sol})
	}
	for i, tc := range cases {
		p, sol := tc.p, tc.sol
		assertValidSolved(t, sol)
		for r := 0; r < size; r++ {
			for c := 0; c < size; c++ {
				if p[r][c] != 0 && p[r][c] != sol[r][c] {
					t.Fatalf("puzzle %d: solution does not match givens", i)
				}
			}
		}
		g := p
		for steps := 0; steps < 81; steps++ {
			pos, v, _, _, ok, _ := logicalHint(g)
			if !ok {
				break
			}
			if sol[pos.r][pos.c] != v {
				t.Fatalf("puzzle %d: hint (%d,%d)=%d contradicts solution %d", i, pos.r, pos.c, v, sol[pos.r][pos.c])
			}
			g[pos.r][pos.c] = v
		}
	}
}

func TestExplain_LimitsSteps(t *testing.T) {
	final := step{reason: "final"}
	if got := explain(nil, final); got != "final" {
		t.Errorf("no prior steps: got %q", got)
	}
	prior := make([]step, maxExplainedSteps+2)
	for i := range prior {
		prior[i].reason = "elim"
	}
	got := explain(prior, final)
	if strings.Count(got, "• elim\n") != maxExplainedSteps || !strings.Contains(got, "2 more") || !strings.HasSuffix(got, "final") {
		t.Errorf("explain = %q", got)
	}
}
