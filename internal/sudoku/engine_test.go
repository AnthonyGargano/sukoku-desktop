package sudoku

import (
	"math/rand"
	"testing"
)

func TestGrid_CloneIsIndependent(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	c := g.Clone()
	c[0][2] = 4
	if g[0][2] != 0 {
		t.Fatal("mutating the clone changed the original")
	}
}

func TestGrid_IsSafe(t *testing.T) {
	g := parseGrid(t, wikiPuzzle) // row 0 = 5 3 . . 7 . . . .
	tests := []struct {
		name    string
		r, c, v int
		want    bool
	}{
		{"row-only conflict", 0, 2, 7, false},    // 7 at (0,4)
		{"column-only conflict", 8, 0, 5, false}, // 5 at (0,0)
		{"box-only conflict", 1, 1, 8, false},    // 8 at (2,2)
		{"free digit", 0, 2, 4, true},
		{"another free digit", 0, 2, 2, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := g.IsSafe(tt.r, tt.c, tt.v); got != tt.want {
				t.Errorf("IsSafe(%d,%d,%d) = %v, want %v", tt.r, tt.c, tt.v, got, tt.want)
			}
		})
	}
}

func TestGrid_FindEmpty(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	r, c, ok := g.FindEmpty()
	if !ok || r != 0 || c != 2 {
		t.Fatalf("FindEmpty = (%d,%d,%v), want (0,2,true)", r, c, ok)
	}
	full := parseGrid(t, wikiSolution)
	if _, _, ok := full.FindEmpty(); ok {
		t.Fatal("FindEmpty reported an empty cell on a full grid")
	}
}

func TestGenerateSolved_ProducesValidGrids(t *testing.T) {
	gens := map[string]func() Grid{
		"legacy": GenerateSolved,
		"fast":   GenerateSolvedFast,
	}
	for name, gen := range gens {
		t.Run(name, func(t *testing.T) {
			for i := 0; i < 20; i++ {
				assertValidSolved(t, gen())
			}
		})
	}
}

func TestGenerateSolvedFast_IsRandomised(t *testing.T) {
	seen := map[Grid]bool{}
	for i := 0; i < 10; i++ {
		seen[GenerateSolvedFast()] = true
	}
	if len(seen) < 2 {
		t.Fatal("ten generated grids were all identical")
	}
}

func TestSolveCountMasked_KnownPuzzles(t *testing.T) {
	unique := parseGrid(t, wikiPuzzle)
	var empty Grid

	// Two equal digits in a row can never be completed.
	contradiction := parseGrid(t, wikiPuzzle)
	contradiction[0][2] = 5 // duplicates (0,0)

	// Cell (0,0) has no legal digit: 1..4 in its row, 5..8 in its column,
	// 9 in its box.
	var dead Grid
	for i, v := range []int{1, 2, 3, 4} {
		dead[0][i+1] = v
	}
	for i, v := range []int{5, 6, 7, 8} {
		dead[i+3][0] = v
	}
	dead[1][1] = 9

	tests := []struct {
		name  string
		grid  Grid
		limit int
		want  int
	}{
		{"unique puzzle", unique, 2, 1},
		{"empty grid hits the limit", empty, 2, 2},
		{"limit of 1 stops early", empty, 1, 1},
		{"duplicate givens", contradiction, 2, 0},
		{"cell with no candidates", dead, 2, 0},
		{"solved grid counts as one", parseGrid(t, wikiSolution), 2, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := tt.grid
			if got := SolveCountMasked(&g, tt.limit); got != tt.want {
				t.Errorf("SolveCountMasked = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestSolveCountMasked_DoesNotModifyGrid(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	before := g
	SolveCountMasked(&g, 2)
	if g != before {
		t.Fatal("solver left the grid modified")
	}
	SolveCount(&g, 1)
	if g != before {
		t.Fatal("legacy solver left the grid modified")
	}
}

func TestSolvers_Agree(t *testing.T) {
	// A puzzle with a couple of givens removed from a solved grid may have
	// several solutions; both solvers must agree on "unique or not".
	for i := 0; i < 16; i++ {
		solved := GenerateSolvedFast()
		p := solved
		// Alternate easy (usually unique) and sparse (usually ambiguous) boards;
		// the naive legacy solver is slow on hard unique boards, so avoid those.
		removed := 40
		if i%2 == 1 {
			removed = 55
		}
		for _, idx := range rand.Perm(81)[:removed] {
			p[idx/9][idx%9] = 0
		}
		a, b := p, p
		fast := SolveCountMasked(&a, 2) == 1
		slow := SolveCount(&b, 1) == 1
		if fast != slow {
			t.Fatalf("solvers disagree on uniqueness (fast=%v legacy=%v)", fast, slow)
		}
	}
}

func TestMakeUniquePuzzleFast_Properties(t *testing.T) {
	for _, target := range []int{40, 32} {
		p, sol := MakeUniquePuzzleFast(target)
		assertValidSolved(t, sol)
		if n := countClues(&p); n > target {
			t.Errorf("target %d: puzzle has %d clues", target, n)
		}
		g := p
		if SolveCountMasked(&g, 2) != 1 {
			t.Errorf("target %d: puzzle is not uniquely solvable", target)
		}
		// Every given must agree with the stored solution.
		for r := 0; r < 9; r++ {
			for c := 0; c < 9; c++ {
				if p[r][c] != 0 && p[r][c] != sol[r][c] {
					t.Fatalf("target %d: given (%d,%d) contradicts solution", target, r, c)
				}
			}
		}
	}
}

func TestMakeUniquePuzzleFast_HardReachesTarget(t *testing.T) {
	// Hard must never ship with more givens than its label promises.
	for i := 0; i < 20; i++ {
		p, sol := MakeUniquePuzzleFast(25)
		assertValidSolved(t, sol)
		if n := countClues(&p); n > 25 {
			t.Fatalf("run %d: hard puzzle has %d clues, want at most 25", i, n)
		}
		g := p
		if SolveCountMasked(&g, 2) != 1 {
			t.Fatalf("run %d: hard puzzle is not uniquely solvable", i)
		}
	}
}

func TestMakeUniquePuzzle_Legacy(t *testing.T) {
	p, sol := MakeUniquePuzzle(40)
	assertValidSolved(t, sol)
	g := p
	if SolveCount(&g, 1) != 1 {
		t.Fatal("legacy puzzle is not uniquely solvable")
	}
}

func TestCountClues(t *testing.T) {
	g := parseGrid(t, wikiPuzzle)
	if got := countClues(&g); got != 30 {
		t.Fatalf("countClues = %d, want 30", got)
	}
	var empty Grid
	if countClues(&empty) != 0 {
		t.Fatal("empty grid should have 0 clues")
	}
}
