package sudoku

import (
	"errors"
	"testing"
)

// newTestGame starts a game on the well-known easy puzzle.
// Row 0 of the puzzle is "5 3 . . 7 . . . ." and the solution row is "5 3 4 6 7 8 9 1 2".
func newTestGame(t *testing.T) *Game {
	t.Helper()
	return NewGameFromPuzzle(Medium, parseGrid(t, wikiPuzzle), parseGrid(t, wikiSolution))
}

// fillAll enters the solution into every empty cell, in row-major order.
// It returns the result of the last placement.
func fillAll(t *testing.T, g *Game) EntryResult {
	t.Helper()
	var last EntryResult
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if g.IsGiven(r, c) {
				continue
			}
			last = g.Place(r, c, wikiSolutionAt(t, r, c))
		}
	}
	return last
}

func wikiSolutionAt(t *testing.T, r, c int) int {
	t.Helper()
	return parseGrid(t, wikiSolution)[r][c]
}

func TestCluesFor(t *testing.T) {
	tests := map[string]int{
		Easy:     40,
		Medium:   32,
		Hard:     25,
		"":       32,
		"Expert": 32,
	}
	for name, want := range tests {
		if got := CluesFor(name); got != want {
			t.Errorf("CluesFor(%q) = %d, want %d", name, got, want)
		}
	}
}

func TestFormatClock(t *testing.T) {
	tests := []struct {
		seconds int
		want    string
	}{
		{0, "00:00"},
		{9, "00:09"},
		{75, "01:15"},
		{3599, "59:59"},
		{3600, "60:00"},
		{-5, "00:00"},
	}
	for _, tt := range tests {
		if got := FormatClock(tt.seconds); got != tt.want {
			t.Errorf("FormatClock(%d) = %q, want %q", tt.seconds, got, tt.want)
		}
	}
}

func TestNewGame_StartsActiveWithGivens(t *testing.T) {
	g := NewGame(Easy)
	if g.Difficulty() != Easy {
		t.Fatalf("Difficulty = %q, want %q", g.Difficulty(), Easy)
	}
	if !g.Active() || g.Solved() || g.Over() || g.Paused() {
		t.Fatal("new game should be active and not solved, lost or paused")
	}
	if g.HintsLeft() != MaxHints {
		t.Fatalf("HintsLeft = %d, want %d", g.HintsLeft(), MaxHints)
	}
	givens := 0
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if g.IsGiven(r, c) {
				givens++
			}
		}
	}
	if givens == 0 || givens > CluesFor(Easy) {
		t.Fatalf("givens = %d, want 1..%d", givens, CluesFor(Easy))
	}
}

func TestPlace_CorrectWrongAndIgnored(t *testing.T) {
	g := newTestGame(t)

	if got := g.Place(0, 2, 4); got != EntryCorrect {
		t.Fatalf("correct digit: got %v, want EntryCorrect", got)
	}
	if g.Value(0, 2) != 4 || g.IsWrong(0, 2) {
		t.Fatal("correct entry not stored as a non-wrong value")
	}

	if got := g.Place(0, 3, 1); got != EntryWrong {
		t.Fatalf("wrong digit: got %v, want EntryWrong", got)
	}
	if !g.IsWrong(0, 3) || g.Value(0, 3) != 1 {
		t.Fatal("wrong entry should stay on the board and be flagged")
	}
	if g.Errors() != 1 {
		t.Fatalf("Errors = %d, want 1", g.Errors())
	}

	ignored := []struct {
		name    string
		r, c, v int
	}{
		{"given cell", 0, 0, 1},
		{"digit zero", 0, 2, 0},
		{"digit ten", 0, 2, 10},
		{"row out of range", 9, 0, 4},
		{"column out of range", 0, -1, 4},
		{"same value again", 0, 2, 4},
	}
	before := g.Errors()
	for _, tt := range ignored {
		if got := g.Place(tt.r, tt.c, tt.v); got != EntryIgnored {
			t.Errorf("%s: got %v, want EntryIgnored", tt.name, got)
		}
	}
	if g.Errors() != before {
		t.Fatalf("ignored placements changed the error count to %d", g.Errors())
	}
}

func TestPlace_ReplacingWrongEntryCountsEachMistake(t *testing.T) {
	g := newTestGame(t)
	// (0,2) has solution 4; these are all wrong and distinct.
	for _, v := range []int{1, 2, 3} {
		if got := g.Place(0, 2, v); got != EntryWrong {
			t.Fatalf("placing %d: got %v, want EntryWrong", v, got)
		}
	}
	if g.Errors() != 3 {
		t.Fatalf("Errors = %d, want 3", g.Errors())
	}
}

func TestPlace_LosesGameAtMaxErrors(t *testing.T) {
	g := newTestGame(t)
	wrongValues := []int{1, 2, 3, 5, 6} // (0,2) solution is 4
	for i, v := range wrongValues {
		g.Place(0, 2, v)
		wantOver := i == len(wrongValues)-1
		if g.Over() != wantOver {
			t.Fatalf("after %d mistakes: Over = %v, want %v", i+1, g.Over(), wantOver)
		}
	}
	if g.Errors() != MaxErrors {
		t.Fatalf("Errors = %d, want %d", g.Errors(), MaxErrors)
	}
	if g.Active() {
		t.Fatal("lost game should not be active")
	}
	if got := g.Place(0, 2, 4); got != EntryIgnored {
		t.Fatalf("placing after game over: got %v, want EntryIgnored", got)
	}
	if g.Solved() {
		t.Fatal("a lost game must not be marked solved")
	}
}

func TestClear(t *testing.T) {
	g := newTestGame(t)
	if g.Clear(0, 0) {
		t.Error("clearing a given should do nothing")
	}
	if g.Clear(0, 2) {
		t.Error("clearing an empty cell should report no change")
	}
	g.Place(0, 2, 1) // wrong
	if !g.Clear(0, 2) {
		t.Fatal("clearing a wrong entry should report a change")
	}
	if g.Value(0, 2) != 0 || g.IsWrong(0, 2) {
		t.Fatal("cell should be empty after Clear")
	}
	if g.Errors() != 1 {
		t.Fatalf("clearing must not undo the mistake count; Errors = %d", g.Errors())
	}
}

func TestToggleNote(t *testing.T) {
	g := newTestGame(t)
	if !g.ToggleNote(0, 2, 5) || !g.HasNote(0, 2, 5) {
		t.Fatal("note 5 should be set on empty cell (0,2)")
	}
	if !g.ToggleNote(0, 2, 5) || g.HasNote(0, 2, 5) {
		t.Fatal("second toggle should remove note 5")
	}
	if g.ToggleNote(0, 0, 5) {
		t.Error("notes on a given cell should be refused")
	}
	g.Place(0, 2, 1) // wrong entry fills the cell
	if g.ToggleNote(0, 2, 5) {
		t.Error("notes on a filled cell should be refused")
	}
	if g.ToggleNote(0, 4, 0) || g.ToggleNote(0, 4, 10) {
		t.Error("out-of-range note digits should be refused")
	}
}

func TestPlace_CorrectClearsNotesAndPrunesPeers(t *testing.T) {
	g := newTestGame(t)
	g.ToggleNote(0, 2, 3) // own note, should vanish when the cell is solved
	g.ToggleNote(1, 2, 4) // same box as (0,2): should lose note 4 when 4 is placed
	g.ToggleNote(0, 5, 4) // same row as (0,2): should lose note 4 too
	g.ToggleNote(5, 2, 4) // same column as (0,2): should lose note 4 too
	g.ToggleNote(3, 3, 4) // unrelated cell: keeps note 4

	if got := g.Place(0, 2, 4); got != EntryCorrect {
		t.Fatalf("got %v, want EntryCorrect", got)
	}
	if g.HasNote(0, 2, 3) {
		t.Error("solved cell should drop its own notes")
	}
	for _, p := range [][2]int{{1, 2}, {0, 5}, {5, 2}} {
		if g.HasNote(p[0], p[1], 4) {
			t.Errorf("peer %v should have lost note 4", p)
		}
	}
	if !g.HasNote(3, 3, 4) {
		t.Error("unrelated cell should keep note 4")
	}
}

func TestRemaining_IgnoresWrongEntries(t *testing.T) {
	g := newTestGame(t)
	base := g.Remaining(4)
	if base <= 0 {
		t.Fatalf("Remaining(4) = %d on a fresh board, want > 0", base)
	}
	g.Place(0, 2, 4) // correct: one fewer 4 left
	if got := g.Remaining(4); got != base-1 {
		t.Fatalf("after correct 4: Remaining = %d, want %d", got, base-1)
	}

	before1 := g.Remaining(1)
	g.Place(0, 3, 1) // wrong 1 must not count as placed
	if got := g.Remaining(1); got != before1 {
		t.Fatalf("wrong 1 changed Remaining(1) from %d to %d", before1, got)
	}
	if g.Remaining(0) != 0 || g.Remaining(10) != 0 {
		t.Error("out-of-range digits should report 0 remaining")
	}
}

func TestSolve_ClaimOnce(t *testing.T) {
	g := newTestGame(t)
	g.Tick()
	g.Tick()
	if got := fillAll(t, g); got != EntryCorrect {
		t.Fatalf("last placement: got %v, want EntryCorrect", got)
	}
	if !g.Solved() || g.Active() {
		t.Fatal("board matches solution: game should be solved and inactive")
	}

	secs, errs, ok := g.ClaimResult()
	if !ok {
		t.Fatal("first ClaimResult should succeed")
	}
	if secs != 2 || errs != 0 {
		t.Fatalf("ClaimResult = (%d,%d), want (2,0)", secs, errs)
	}
	if _, _, ok := g.ClaimResult(); ok {
		t.Fatal("second ClaimResult must not succeed; the score would be double-counted")
	}
}

func TestSolve_ClaimRefusedWhenUnsolved(t *testing.T) {
	g := newTestGame(t)
	if _, _, ok := g.ClaimResult(); ok {
		t.Fatal("ClaimResult on an unsolved game should fail")
	}
}

func TestSolve_LockedAfterCompletion(t *testing.T) {
	g := newTestGame(t)
	fillAll(t, g)
	if g.Clear(0, 2) {
		t.Error("cells must not change after the puzzle is solved")
	}
	if g.Place(0, 2, 1) != EntryIgnored {
		t.Error("placing after solve should be ignored")
	}
	if g.Tick() {
		t.Error("clock must stop after solve")
	}
	if g.TogglePause() {
		t.Error("a solved game cannot be paused")
	}
}

func TestPause_BlocksInputAndClock(t *testing.T) {
	g := newTestGame(t)
	if !g.TogglePause() {
		t.Fatal("TogglePause should return true when pausing")
	}
	if !g.Paused() || g.Active() {
		t.Fatal("paused game should be paused and inactive")
	}

	if g.Place(0, 2, 4) != EntryIgnored {
		t.Error("placing while paused should be ignored")
	}
	if g.Clear(0, 0) || g.Clear(0, 2) {
		t.Error("clearing while paused should do nothing")
	}
	if g.ToggleNote(0, 2, 5) {
		t.Error("notes while paused should be refused")
	}
	if g.Tick() {
		t.Error("clock must not advance while paused")
	}
	if _, err := g.Hint(); !errors.Is(err, ErrInactive) {
		t.Errorf("hint while paused: err = %v, want ErrInactive", err)
	}
	if g.HintsLeft() != MaxHints {
		t.Error("a refused hint must not consume a hint")
	}

	if g.TogglePause() {
		t.Fatal("second TogglePause should resume")
	}
	if !g.Active() {
		t.Fatal("resumed game should be active")
	}
	if !g.Tick() || g.Seconds() != 1 {
		t.Fatalf("clock should resume; Seconds = %d", g.Seconds())
	}
}

func TestTick_CountsOnlyWhileActive(t *testing.T) {
	g := newTestGame(t)
	for i := 0; i < 3; i++ {
		g.Tick()
	}
	if g.Seconds() != 3 {
		t.Fatalf("Seconds = %d, want 3", g.Seconds())
	}
}

func TestHint_LogicalHintIsCorrect(t *testing.T) {
	g := newTestGame(t)
	h, err := g.Hint()
	if err != nil {
		t.Fatalf("Hint: %v", err)
	}
	if !h.Logical {
		t.Error("the easy puzzle has a logical step; hint should be logical")
	}
	if h.Value != wikiSolutionAt(t, h.Row, h.Col) {
		t.Fatalf("hint (%d,%d)=%d is not the solution", h.Row, h.Col, h.Value)
	}
	if h.Reason == "" {
		t.Error("hint should explain itself")
	}
	if g.HintsLeft() != MaxHints-1 {
		t.Fatalf("HintsLeft = %d, want %d", g.HintsLeft(), MaxHints-1)
	}
}

func TestHint_IgnoresWrongEntries(t *testing.T) {
	g := newTestGame(t)
	// Put a wrong digit in a cell that the logical solver would otherwise use.
	g.Place(0, 2, 1)
	for i := 0; i < MaxHints; i++ {
		h, err := g.Hint()
		if err != nil {
			t.Fatalf("hint %d: %v", i, err)
		}
		if h.Value != wikiSolutionAt(t, h.Row, h.Col) {
			t.Fatalf("hint %d suggests %d at (%d,%d), solution is %d",
				i, h.Value, h.Row, h.Col, wikiSolutionAt(t, h.Row, h.Col))
		}
	}
}

func TestHint_RunsOut(t *testing.T) {
	g := newTestGame(t)
	for i := 0; i < MaxHints; i++ {
		if _, err := g.Hint(); err != nil {
			t.Fatalf("hint %d: %v", i, err)
		}
	}
	if _, err := g.Hint(); !errors.Is(err, ErrNoHints) {
		t.Fatalf("after %d hints: err = %v, want ErrNoHints", MaxHints, err)
	}
	if g.HintsLeft() != 0 {
		t.Fatalf("HintsLeft = %d, want 0", g.HintsLeft())
	}
}

func TestHint_FallbackRevealsRandomCell(t *testing.T) {
	// An empty puzzle has no logical single, so Hint must fall back to a
	// random unsolved cell. Pick the last one for a predictable result.
	sol := parseGrid(t, wikiSolution)
	g := NewGameFromPuzzle(Medium, Grid{}, sol)
	g.intn = func(n int) int { return n - 1 }

	h, err := g.Hint()
	if err != nil {
		t.Fatalf("Hint: %v", err)
	}
	if h.Logical {
		t.Fatal("fallback hint should not be marked logical")
	}
	if h.Row != 8 || h.Col != 8 || h.Value != sol[8][8] {
		t.Fatalf("fallback = (%d,%d)=%d, want (8,8)=%d", h.Row, h.Col, h.Value, sol[8][8])
	}
}

func TestHint_BoardCompleteRefused(t *testing.T) {
	sol := parseGrid(t, wikiSolution)
	g := NewGameFromPuzzle(Medium, sol, sol) // every cell is a given
	if _, err := g.Hint(); !errors.Is(err, ErrBoardComplete) {
		t.Fatalf("err = %v, want ErrBoardComplete", err)
	}
	if g.HintsLeft() != MaxHints {
		t.Error("refused hint must not consume a hint")
	}
}

func TestGameStateAccessors(t *testing.T) {
	g := newTestGame(t)
	if g.Value(0, 0) != 5 || !g.IsGiven(0, 0) || g.IsGiven(0, 2) {
		t.Error("givens and empty cells reported incorrectly")
	}
	if g.IsWrong(0, 0) {
		t.Error("a given is never wrong")
	}
	if g.HasNote(0, 2, 0) || g.HasNote(0, 2, 10) {
		t.Error("out-of-range note digit should be false")
	}
	if g.Errors() != 0 || g.HintsLeft() != MaxHints || g.Seconds() != 0 {
		t.Error("fresh game counters are wrong")
	}
}
