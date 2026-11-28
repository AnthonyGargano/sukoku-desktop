package sudoku

import (
	"strings"
	"testing"
)

func TestUnitHelpers(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	if !rowHas(g, 0, 5) || rowHas(g, 0, 9) {
		t.Error("rowHas wrong for row 0")
	}
	if !colHas(g, 0, 8) || colHas(g, 0, 9) {
		t.Error("colHas wrong for column 0")
	}
	if !boxHas(g, 1, 1, 9) || boxHas(g, 1, 1, 4) {
		t.Error("boxHas wrong for box 0")
	}
	// boxHas must work from any cell of the box.
	if !boxHas(g, 2, 2, 5) || !boxHas(g, 0, 0, 8) {
		t.Error("boxHas depends on which cell of the box is passed")
	}
}

func TestCandidates(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	if got := candidates(g, 0, 0); got != nil {
		t.Errorf("filled cell should have no candidates, got %v", got)
	}
	// (0,2): row {5,3,7}, column {8}, box {5,3,6,9,8} -> 1,2,4
	got := candidates(g, 0, 2)
	want := []int{1, 2, 4}
	if len(got) != len(want) {
		t.Fatalf("candidates(0,2) = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidates(0,2) = %v, want %v", got, want)
		}
	}
}

func TestFindHint_NakedSingle(t *testing.T) {
	var g Grid
	for c := 0; c < 8; c++ {
		g[0][c] = c + 1
	}
	r, c, v, reason, ok := FindHint(g)
	if !ok || r != 0 || c != 8 || v != 9 {
		t.Fatalf("FindHint = (%d,%d,%d,ok=%v), want (0,8,9,true)", r, c, v, ok)
	}
	if !strings.Contains(reason, "Naked single") {
		t.Errorf("reason %q should describe a naked single", reason)
	}
}

func TestFindHint_HiddenSingleInRow(t *testing.T) {
	// Four 1s leave exactly one cell in row 0 that can hold a 1, yet no cell
	// anywhere has only one candidate.
	var g Grid
	g[1][3], g[2][6], g[3][0], g[7][1] = 1, 1, 1, 1
	r, c, v, reason, ok := FindHint(g)
	if !ok || r != 0 || c != 2 || v != 1 {
		t.Fatalf("FindHint = (%d,%d,%d,ok=%v), want (0,2,1,true)", r, c, v, ok)
	}
	if !strings.Contains(reason, "Hidden single (row)") {
		t.Errorf("reason %q should describe a row hidden single", reason)
	}
}

func TestFindHint_NoHintOnEmptyOrSolvedGrid(t *testing.T) {
	var empty Grid
	if _, _, _, reason, ok := FindHint(empty); ok || reason == "" {
		t.Errorf("empty grid: ok=%v reason=%q, want no hint with an explanation", ok, reason)
	}
	if _, _, _, _, ok := FindHint(parseGrid(t, wikiSolution)); ok {
		t.Error("solved grid should offer no hint")
	}
}

// Every hint must agree with the real solution, and for this puzzle
// repeatedly applying hints must solve it.
func TestFindHint_StepsSolveEasyPuzzle(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	sol := parseGrid(t, wikiSolution)
	steps := 0
	for {
		r, c, v, _, ok := FindHint(g)
		if !ok {
			break
		}
		if g[r][c] != 0 {
			t.Fatalf("step %d: hint targets filled cell (%d,%d)", steps, r, c)
		}
		if sol[r][c] != v {
			t.Fatalf("step %d: hint (%d,%d)=%d contradicts solution %d", steps, r, c, v, sol[r][c])
		}
		g[r][c] = v
		steps++
		if steps > 81 {
			t.Fatal("hints did not terminate")
		}
	}
	if g != sol {
		t.Fatalf("hints stalled after %d steps without solving", steps)
	}
	if steps != 81-30 {
		t.Errorf("took %d steps, want %d (one per empty cell)", steps, 81-30)
	}
}

// Hints are logical deductions, so on generated puzzles every one must still
// be correct even when the puzzle is too hard to finish with singles.
func TestFindHint_NeverContradictsSolution(t *testing.T) {
	for i := 0; i < 25; i++ {
		p, sol := MakeUniquePuzzleFast(30)
		g := p
		for steps := 0; steps < 81; steps++ {
			r, c, v, _, ok := FindHint(g)
			if !ok {
				break
			}
			if sol[r][c] != v {
				t.Fatalf("puzzle %d: hint (%d,%d)=%d contradicts solution %d", i, r, c, v, sol[r][c])
			}
			g[r][c] = v
		}
	}
}
