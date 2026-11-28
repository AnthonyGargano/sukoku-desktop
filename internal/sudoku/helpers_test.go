package sudoku

import "testing"

// A well-known easy puzzle with exactly one solution (solvable with singles).
const (
	wikiPuzzle   = "530070000600195000098000060800060003400803001700020006060000280000419005000080079"
	wikiSolution = "534678912672195348198342567859761423426853791713924856961537284287419635345286179"
)

// parseGrid reads 81 digits (0 or '.' for empty) in row-major order.
func parseGrid(t testing.TB, s string) Grid {
	t.Helper()
	if len(s) != 81 {
		t.Fatalf("grid string has %d chars, want 81", len(s))
	}
	var g Grid
	for i, ch := range s {
		if ch >= '1' && ch <= '9' {
			g[i/9][i%9] = int(ch - '0')
		}
	}
	return g
}

// assertValidSolved fails unless g is a complete, rule-abiding grid.
func assertValidSolved(t testing.TB, g Grid) {
	t.Helper()
	for i := 0; i < 9; i++ {
		var row, col, box uint16
		for j := 0; j < 9; j++ {
			for _, v := range []struct {
				mask *uint16
				val  int
			}{
				{&row, g[i][j]},
				{&col, g[j][i]},
				{&box, g[(i/3)*3+j/3][(i%3)*3+j%3]},
			} {
				if v.val < 1 || v.val > 9 {
					t.Fatalf("unit %d has out-of-range value %d", i, v.val)
				}
				*v.mask |= 1 << uint(v.val)
			}
		}
		if row != fullMask || col != fullMask || box != fullMask {
			t.Fatalf("unit %d is not a permutation of 1..9 (row=%b col=%b box=%b)", i, row, col, box)
		}
	}
}
