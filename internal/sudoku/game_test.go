package sudoku

import (
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeClock struct{ t time.Time }

func (f *fakeClock) now() time.Time          { return f.t }
func (f *fakeClock) advance(d time.Duration) { f.t = f.t.Add(d) }

// newTimedGame starts a game on the well-known easy puzzle with a fake clock.
// Row 0 of the puzzle is "5 3 . . 7 . . . ." and the solution row is "5 3 4 6 7 8 9 1 2".
func newTimedGame(t *testing.T) (*Game, *fakeClock) {
	t.Helper()
	return newTimedGameMode(t, CheckInstant)
}

func newTimedGameMode(t *testing.T, mode CheckMode) (*Game, *fakeClock) {
	t.Helper()
	clk := &fakeClock{t: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	g := newGame(Medium, mode, parseGrid(t, wikiPuzzle), parseGrid(t, wikiSolution), clk.now)
	g.syncClock()
	return g, clk
}

func newTestGame(t *testing.T) *Game {
	t.Helper()
	g, _ := newTimedGame(t)
	return g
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

// lose makes MaxErrors wrong entries at (0,2), whose solution is 4.
func lose(t *testing.T, g *Game) {
	t.Helper()
	for _, v := range []int{1, 2, 3, 5, 6} {
		g.Place(0, 2, v)
	}
	if !g.Over() {
		t.Fatal("game should be lost")
	}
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
	g := NewGame(Easy, CheckInstant)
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
		{"same value again", 0, 3, 1},
		{"overwrite correct entry", 0, 2, 9},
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

func TestPlace_CorrectEntriesAreLocked(t *testing.T) {
	g := newTestGame(t)
	g.Place(0, 2, 4)
	if g.Clear(0, 2) {
		t.Error("a correct entry must not be erasable")
	}
	if g.Place(0, 2, 1) != EntryIgnored || g.Value(0, 2) != 4 {
		t.Error("a correct entry must not be overwritten")
	}
	if g.Errors() != 0 {
		t.Error("a refused overwrite must not count as a mistake")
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
	if g.Active() || !g.Finished() {
		t.Fatal("lost game should be finished and inactive")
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

func TestUndoRedo(t *testing.T) {
	g := newTestGame(t)
	if g.CanUndo() || g.Undo() || g.Redo() {
		t.Fatal("a fresh game has nothing to undo or redo")
	}
	g.ToggleNote(1, 2, 4)
	g.Place(0, 2, 4) // correct: prunes note 4 from (1,2)
	g.Place(0, 3, 1) // wrong

	if !g.Undo() || g.Value(0, 3) != 0 {
		t.Fatal("undo should remove the wrong entry")
	}
	if g.Errors() != 1 {
		t.Fatalf("undo must not refund mistakes; Errors = %d", g.Errors())
	}
	if !g.Undo() || g.Value(0, 2) != 0 || !g.HasNote(1, 2, 4) {
		t.Fatal("undoing the correct entry should restore the cell and the pruned note")
	}
	if !g.Undo() || g.HasNote(1, 2, 4) || g.CanUndo() {
		t.Fatal("undoing the note should restore the fresh board")
	}

	if !g.Redo() || !g.HasNote(1, 2, 4) {
		t.Fatal("redo should reapply the note")
	}
	if !g.Redo() || g.Value(0, 2) != 4 {
		t.Fatal("redo should reapply the correct entry")
	}
	if g.Errors() != 1 {
		t.Fatalf("redo must not count a mistake twice; Errors = %d", g.Errors())
	}

	g.Place(0, 5, 8) // correct; a new move clears redo
	if g.CanRedo() {
		t.Fatal("a new move should clear the redo stack")
	}
}

func TestUndo_RefusedWhenInactive(t *testing.T) {
	g := newTestGame(t)
	g.Place(0, 3, 1)
	g.TogglePause()
	if g.CanUndo() || g.Undo() {
		t.Fatal("undo should be refused while paused")
	}
	g.TogglePause()
	fillAll(t, g)
	if g.Undo() {
		t.Fatal("undo should be refused after the puzzle is solved")
	}
}

func TestUndo_HistoryIsCapped(t *testing.T) {
	g := newTestGame(t)
	for i := 0; i < maxHistory+10; i++ {
		g.ToggleNote(0, 2, 5)
	}
	if len(g.undo) != maxHistory {
		t.Fatalf("undo stack = %d entries, want %d", len(g.undo), maxHistory)
	}
}

func TestSolve_ClaimOnce(t *testing.T) {
	g, clk := newTimedGame(t)
	clk.advance(2500 * time.Millisecond)
	if _, err := g.Hint(); err != nil {
		t.Fatalf("Hint: %v", err)
	}
	if got := fillAll(t, g); got != EntryCorrect {
		t.Fatalf("last placement: got %v, want EntryCorrect", got)
	}
	if !g.Solved() || g.Active() {
		t.Fatal("board matches solution: game should be solved and inactive")
	}

	res, ok := g.ClaimResult()
	if !ok {
		t.Fatal("first ClaimResult should succeed")
	}
	if res != (Result{Seconds: 2, Errors: 0, Hints: 1}) {
		t.Fatalf("ClaimResult = %+v, want {2 0 1}", res)
	}
	if _, ok := g.ClaimResult(); ok {
		t.Fatal("second ClaimResult must not succeed; the score would be double-counted")
	}
}

func TestSolve_ClaimRefusedWhenUnsolved(t *testing.T) {
	g := newTestGame(t)
	if _, ok := g.ClaimResult(); ok {
		t.Fatal("ClaimResult on an unsolved game should fail")
	}
}

func TestSolve_LockedAfterCompletion(t *testing.T) {
	g, clk := newTimedGame(t)
	clk.advance(3 * time.Second)
	fillAll(t, g)
	clk.advance(time.Minute)
	if g.Seconds() != 3 {
		t.Errorf("clock must stop at the solve; Seconds = %d, want 3", g.Seconds())
	}
	if g.Clear(0, 2) {
		t.Error("cells must not change after the puzzle is solved")
	}
	if g.Place(0, 2, 1) != EntryIgnored {
		t.Error("placing after solve should be ignored")
	}
	if g.TogglePause() {
		t.Error("a solved game cannot be paused")
	}
}

func TestPause_BlocksInputAndStopsClock(t *testing.T) {
	g, clk := newTimedGame(t)
	clk.advance(10 * time.Second)
	if !g.TogglePause() {
		t.Fatal("TogglePause should return true when pausing")
	}
	if !g.Paused() || g.Active() {
		t.Fatal("paused game should be paused and inactive")
	}
	clk.advance(time.Hour)
	if g.Seconds() != 10 {
		t.Fatalf("clock must not run while paused; Seconds = %d, want 10", g.Seconds())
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
	clk.advance(5 * time.Second)
	if g.Seconds() != 15 {
		t.Fatalf("clock should resume; Seconds = %d, want 15", g.Seconds())
	}
}

// Rapid pause toggling must not gain or lose time: only active spans count.
func TestClock_PauseTogglingIsExact(t *testing.T) {
	g, clk := newTimedGame(t)
	for i := 0; i < 20; i++ {
		clk.advance(700 * time.Millisecond) // active
		g.TogglePause()
		clk.advance(300 * time.Millisecond) // paused
		g.TogglePause()
	}
	if got, want := g.Elapsed(), 14*time.Second; got != want {
		t.Fatalf("Elapsed = %v, want %v", got, want)
	}
}

func TestClock_StopsOnLoss(t *testing.T) {
	g, clk := newTimedGame(t)
	clk.advance(4 * time.Second)
	lose(t, g)
	clk.advance(time.Minute)
	if g.Seconds() != 4 {
		t.Fatalf("clock must stop on loss; Seconds = %d, want 4", g.Seconds())
	}
}

func TestContinueUnranked(t *testing.T) {
	g, clk := newTimedGame(t)
	if g.ContinueUnranked() {
		t.Fatal("cannot continue a game that is not lost")
	}
	lose(t, g)
	if !g.ContinueUnranked() || !g.Unranked() || !g.Active() || g.Over() {
		t.Fatal("after continuing, the game should be active and unranked")
	}
	clk.advance(2 * time.Second)
	if g.Seconds() != 2 {
		t.Fatalf("clock should run again; Seconds = %d, want 2", g.Seconds())
	}
	g.Place(0, 2, 7) // another mistake no longer ends the game
	if g.Over() || g.Errors() != MaxErrors+1 {
		t.Fatalf("Over = %v, Errors = %d; mistakes should count but not end the game", g.Over(), g.Errors())
	}
	g.Clear(0, 2)
	fillAll(t, g)
	if !g.Solved() {
		t.Fatal("an unranked game can still be solved")
	}
	if _, ok := g.ClaimResult(); ok {
		t.Fatal("an unranked game must not produce a leaderboard result")
	}
}

func TestRevealSolution(t *testing.T) {
	g := newTestGame(t)
	if g.RevealSolution() {
		t.Fatal("reveal is only available after a loss")
	}
	g.Place(0, 3, 6) // correct, so it is not marked revealed
	g.ToggleNote(1, 1, 7)
	lose(t, g) // (0,2) holds a wrong 6
	if !g.RevealSolution() || !g.Revealed() || g.Active() {
		t.Fatal("reveal should end the game with the solution shown")
	}
	if g.Value(0, 2) != 4 || g.IsWrong(0, 2) || !g.IsRevealed(0, 2) {
		t.Error("the wrong cell should now show its answer, marked revealed")
	}
	if g.IsRevealed(0, 0) || g.IsRevealed(0, 3) {
		t.Error("givens and correct entries are not revealed cells")
	}
	if g.HasNote(1, 1, 7) {
		t.Error("notes should be cleared")
	}
	if g.ContinueUnranked() || g.RevealSolution() {
		t.Error("a revealed game cannot continue or reveal again")
	}
	if g.Solved() {
		t.Error("revealing is not solving")
	}
}

func TestHasProgress(t *testing.T) {
	steps := []func(g *Game){
		func(g *Game) { g.Place(0, 2, 4) },
		func(g *Game) { g.ToggleNote(0, 2, 5) },
		func(g *Game) { g.Place(0, 2, 1); g.Clear(0, 2) },
		func(g *Game) { _, _ = g.Hint() },
	}
	for i, step := range steps {
		g := newTestGame(t)
		if g.HasProgress() {
			t.Fatal("a fresh game has no progress")
		}
		step(g)
		if !g.HasProgress() {
			t.Errorf("step %d should count as progress", i)
		}
	}
}

func TestHint_LogicalHintIsCorrect(t *testing.T) {
	g := newTestGame(t)
	h, err := g.Hint()
	if err != nil {
		t.Fatalf("Hint: %v", err)
	}
	if !h.Logical || h.Technique > TechHiddenSingle {
		t.Errorf("the easy puzzle has a single; got logical=%v technique=%v", h.Logical, h.Technique)
	}
	if h.Value != wikiSolutionAt(t, h.Row, h.Col) {
		t.Fatalf("hint (%d,%d)=%d is not the solution", h.Row, h.Col, h.Value)
	}
	if h.Reason == "" {
		t.Error("hint should explain itself")
	}
	if g.HintsLeft() != MaxHints-1 || g.HintsUsed() != 1 {
		t.Fatalf("HintsLeft = %d, HintsUsed = %d", g.HintsLeft(), g.HintsUsed())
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
	if g.HintsLeft() != 0 || g.HintsUsed() != MaxHints {
		t.Fatalf("HintsLeft = %d, HintsUsed = %d", g.HintsLeft(), g.HintsUsed())
	}
}

func TestHint_FallbackBreaksTiesRandomly(t *testing.T) {
	// An empty puzzle has no logical step and every cell has 9 candidates,
	// so the fallback picks among all 81. Pick the last one.
	sol := parseGrid(t, wikiSolution)
	g := NewGameFromPuzzle(Medium, CheckInstant, Grid{}, sol)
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

func TestHint_FallbackPicksFewestCandidates(t *testing.T) {
	// A single given leaves no logical step; its 20 peers have 8 candidates
	// and every other cell has 9. The first peer in reading order is (0,1).
	sol := parseGrid(t, wikiSolution)
	var p Grid
	p[0][0] = sol[0][0]
	g := NewGameFromPuzzle(Medium, CheckInstant, p, sol)
	g.intn = func(int) int { return 0 }
	h, err := g.Hint()
	if err != nil {
		t.Fatalf("Hint: %v", err)
	}
	if h.Logical || h.Row != 0 || h.Col != 1 || h.Value != sol[0][1] {
		t.Fatalf("hint = %+v, want fallback reveal of (0,1)=%d", h, sol[0][1])
	}
	if !strings.Contains(h.Reason, "fewest options (8)") {
		t.Errorf("reason %q should explain the choice", h.Reason)
	}
}

func TestHint_BoardCompleteRefused(t *testing.T) {
	sol := parseGrid(t, wikiSolution)
	g := NewGameFromPuzzle(Medium, CheckInstant, sol, sol) // every cell is a given
	if _, err := g.Hint(); !errors.Is(err, ErrBoardComplete) {
		t.Fatalf("err = %v, want ErrBoardComplete", err)
	}
	if g.HintsLeft() != MaxHints {
		t.Error("refused hint must not consume a hint")
	}
}

func TestCheckMode_StringRoundTrip(t *testing.T) {
	for _, m := range []CheckMode{CheckInstant, CheckConflicts} {
		got, err := ParseCheckMode(m.String())
		if err != nil || got != m {
			t.Errorf("ParseCheckMode(%q) = (%v, %v), want %v", m.String(), got, err, m)
		}
	}
	if _, err := ParseCheckMode("strict"); err == nil {
		t.Error("unknown mode should be rejected")
	}
}

func TestConflicts_EntriesAreUncheckedAndEditable(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	if g.Mode() != CheckConflicts {
		t.Fatal("mode not set")
	}
	// (0,2) has solution 4.
	if got := g.Place(0, 2, 1); got != EntryPlaced {
		t.Fatalf("wrong digit: got %v, want EntryPlaced", got)
	}
	if g.IsWrong(0, 2) || g.Errors() != 0 {
		t.Fatal("conflicts-only checking must not mark or count mistakes")
	}
	if got := g.Place(0, 2, 4); got != EntryPlaced {
		t.Fatalf("correct digit: got %v, want EntryPlaced (no correctness signal)", got)
	}
	if g.Place(0, 2, 2) != EntryPlaced || !g.Clear(0, 2) {
		t.Fatal("entries must stay editable, since locking would reveal correct ones")
	}
	if g.Place(0, 0, 1) != EntryIgnored || g.Clear(0, 0) {
		t.Fatal("givens stay locked")
	}
}

func TestConflicts_NeverLost(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	for _, v := range []int{1, 2, 3, 5, 6, 7, 8, 9, 1, 2} {
		g.Place(0, 2, v)
	}
	if g.Over() || !g.Active() || g.Errors() != 0 {
		t.Fatalf("over=%v errors=%d; conflicts-only games cannot be lost", g.Over(), g.Errors())
	}
}

func TestConflicts_IsConflict(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	if g.IsConflict(0, 2) {
		t.Error("an empty cell is never a conflict")
	}
	g.Place(0, 2, 1) // no 1 in row 0, column 2 or the top-left box
	if g.IsConflict(0, 2) {
		t.Error("a wrong but rule-abiding entry is not a conflict")
	}
	g.Place(0, 2, 5) // row clash with the given 5 at (0,0)
	if !g.IsConflict(0, 2) || !g.IsConflict(0, 0) {
		t.Error("both clashing cells should be conflicts")
	}
	g.Place(0, 2, 6) // box-only clash with the given 6 at (1,0)
	if !g.IsConflict(0, 2) || !g.IsConflict(1, 0) {
		t.Error("a clash within the box should be a conflict")
	}
	g.Place(7, 2, 8) // column-only clash with the given 8 at (2,2)
	if !g.IsConflict(7, 2) || !g.IsConflict(2, 2) {
		t.Error("a clash within the column should be a conflict")
	}
}

func TestConflicts_RemainingCountsEveryEntry(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	before := g.Remaining(1)
	g.Place(0, 2, 1) // wrong, but must still count as placed
	if got := g.Remaining(1); got != before-1 {
		t.Fatalf("Remaining(1) = %d, want %d", got, before-1)
	}
}

func TestConflicts_AnyEntryPrunesPeerNotes(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	g.ToggleNote(0, 5, 1)
	g.Place(0, 2, 1) // wrong entry still prunes the row
	if g.HasNote(0, 5, 1) {
		t.Error("placing 1 should remove note 1 from peers")
	}
}

func TestConflicts_SolveAndClaim(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	g.Place(0, 2, 1) // a wrong entry along the way
	if got := fillAll(t, g); got != EntryPlaced {
		t.Fatalf("last placement: got %v, want EntryPlaced", got)
	}
	if !g.Solved() {
		t.Fatal("a board matching the solution is solved")
	}
	res, ok := g.ClaimResult()
	if !ok || res.Errors != 0 {
		t.Fatalf("ClaimResult = (%+v, %v), want ranked with no errors", res, ok)
	}
}

func TestConflicts_HintIgnoresWrongEntries(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	g.Place(0, 2, 1)
	for i := 0; i < MaxHints; i++ {
		h, err := g.Hint()
		if err != nil {
			t.Fatalf("hint %d: %v", i, err)
		}
		if h.Value != wikiSolutionAt(t, h.Row, h.Col) {
			t.Fatalf("hint %d (%d,%d)=%d contradicts the solution", i, h.Row, h.Col, h.Value)
		}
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
	if g.Errors() != 0 || g.HintsLeft() != MaxHints || g.HintsUsed() != 0 || g.Seconds() != 0 {
		t.Error("fresh game counters are wrong")
	}
	if g.Unranked() || g.Revealed() || g.Finished() {
		t.Error("fresh game flags are wrong")
	}
}
