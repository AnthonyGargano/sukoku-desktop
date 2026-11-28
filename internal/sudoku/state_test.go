package sudoku

import (
	"encoding/json"
	"testing"
	"time"
)

func TestStateRoundTrip(t *testing.T) {
	g, clk := newTimedGame(t)
	g.Place(0, 2, 4)
	g.Place(0, 3, 1) // wrong
	g.ToggleNote(1, 1, 7)
	if _, err := g.Hint(); err != nil {
		t.Fatal(err)
	}
	clk.advance(90 * time.Second)

	data, err := json.Marshal(g.State())
	if err != nil {
		t.Fatal(err)
	}
	var s State
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	r, err := Restore(s)
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}

	if !r.Paused() || r.Active() {
		t.Error("a restored game should start paused")
	}
	if r.Seconds() != 90 || r.Errors() != 1 || r.HintsLeft() != MaxHints-1 || r.HintsUsed() != 1 {
		t.Errorf("counters: seconds=%d errors=%d left=%d used=%d", r.Seconds(), r.Errors(), r.HintsLeft(), r.HintsUsed())
	}
	if r.Value(0, 2) != 4 || !r.IsWrong(0, 3) || !r.HasNote(1, 1, 7) || !r.IsGiven(0, 0) {
		t.Error("board, wrong entry or notes not restored")
	}
	if r.Difficulty() != Medium {
		t.Errorf("Difficulty = %q", r.Difficulty())
	}
	time.Sleep(5 * time.Millisecond)
	if r.Seconds() != 90 {
		t.Error("the clock must not run until the game is resumed")
	}
	r.TogglePause()
	if !r.Active() || r.Place(0, 5, 8) != EntryCorrect {
		t.Error("a resumed game should accept input")
	}
}

func TestStateRoundTrip_Unranked(t *testing.T) {
	g := newTestGame(t)
	lose(t, g)
	g.ContinueUnranked()
	r, err := Restore(g.State())
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !r.Unranked() || r.Errors() != MaxErrors {
		t.Error("unranked flag or error count lost")
	}
}

// A lost game is saved until the player chooses, and comes back lost so the
// choice can be offered again.
func TestStateRoundTrip_Lost(t *testing.T) {
	g, clk := newTimedGame(t)
	clk.advance(30 * time.Second)
	lose(t, g)
	r, err := Restore(g.State())
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if !r.Over() || r.Paused() || r.Active() || r.Seconds() != 30 {
		t.Fatalf("over=%v paused=%v active=%v seconds=%d; want a stopped, lost game",
			r.Over(), r.Paused(), r.Active(), r.Seconds())
	}
	if !r.ContinueUnranked() || !r.Active() {
		t.Fatal("a restored lost game should still offer Keep playing")
	}
}

func TestStateRoundTrip_Conflicts(t *testing.T) {
	g, _ := newTimedGameMode(t, CheckConflicts)
	g.Place(0, 2, 1)
	r, err := Restore(g.State())
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if r.Mode() != CheckConflicts || r.Value(0, 2) != 1 || r.IsWrong(0, 2) {
		t.Fatal("checking mode or unchecked entry not restored")
	}
}

func TestRestore_RejectsBadState(t *testing.T) {
	valid := func() State { return newTestGame(t).State() }
	tests := map[string]func(s *State){
		"version":             func(s *State) { s.Version = 99 },
		"difficulty":          func(s *State) { s.Difficulty = "Expert" },
		"checking mode":       func(s *State) { s.Checking = "strict" },
		"missing checking":    func(s *State) { s.Checking = "" },
		"conflicts w/ errors": func(s *State) { s.Checking = "conflicts"; s.Errors = 1 },
		"broken solution":     func(s *State) { s.Solution[0][0], s.Solution[0][1] = s.Solution[0][1], s.Solution[0][0] },
		"out-of-range cell":   func(s *State) { s.Cells[0][2] = 12 },
		"negative cell":       func(s *State) { s.Cells[0][2] = -1 },
		"given changed":       func(s *State) { s.Cells[0][0] = 9 },
		"puzzle vs solution":  func(s *State) { s.Puzzle[0][2] = 9 },
		"bad note bits":       func(s *State) { s.Notes[0][2] = 1 },
		"not unique":          func(s *State) { s.Puzzle = Grid{}; s.Cells = Grid{} },
		"already solved":      func(s *State) { s.Cells = s.Solution },
		"negative errors":     func(s *State) { s.Errors = -1 },
		"max errors not lost": func(s *State) { s.Errors = MaxErrors },
		"lost without errors": func(s *State) { s.Lost = true },
		"lost and unranked":   func(s *State) { s.Lost, s.Unranked, s.Errors = true, true, MaxErrors },
		"hint counts":         func(s *State) { s.HintsLeft = MaxHints; s.HintsUsed = 1 },
		"negative hints":      func(s *State) { s.HintsLeft = MaxHints + 1; s.HintsUsed = -1 },
		"negative elapsed":    func(s *State) { s.ElapsedMS = -1 },
		"huge elapsed":        func(s *State) { s.ElapsedMS = 1 << 62 },
		"huge unranked error": func(s *State) { s.Unranked = true; s.Errors = maxSavedErrors + 1 },
	}
	if _, err := Restore(valid()); err != nil {
		t.Fatalf("valid state rejected: %v", err)
	}
	for name, mutate := range tests {
		s := valid()
		mutate(&s)
		if _, err := Restore(s); err == nil {
			t.Errorf("%s: Restore accepted a bad state", name)
		}
	}
}

func TestIsCompleteSolution(t *testing.T) {
	if !isCompleteSolution(parseGrid(t, wikiSolution)) {
		t.Fatal("valid solution rejected")
	}
	g := parseGrid(t, wikiSolution)
	g[8][8] = 0
	if isCompleteSolution(g) {
		t.Error("incomplete grid accepted")
	}
	g = parseGrid(t, wikiSolution)
	g[0][0], g[1][0] = g[1][0], g[0][0]
	if isCompleteSolution(g) {
		t.Error("grid with duplicates accepted")
	}
}
