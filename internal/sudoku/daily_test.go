package sudoku

import "testing"

func samePuzzle(a, b *Game) bool {
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if a.puzzle[r][c] != b.puzzle[r][c] || a.solution[r][c] != b.solution[r][c] {
				return false
			}
		}
	}
	return true
}

func TestValidDate(t *testing.T) {
	for _, ok := range []string{"2026-11-28", "2024-02-29"} {
		if !ValidDate(ok) {
			t.Errorf("ValidDate(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "2026-13-01", "2026-02-30", "28-11-2026", "2026-11-28T00:00", "yesterday"} {
		if ValidDate(bad) {
			t.Errorf("ValidDate(%q) = true", bad)
		}
	}
}

func TestDailySeed_StableAndPerDay(t *testing.T) {
	if DailySeed("2026-11-28") != DailySeed("2026-11-28") {
		t.Fatal("seed must be stable")
	}
	if DailySeed("2026-11-28") == DailySeed("2026-11-29") {
		t.Fatal("consecutive days should not share a seed")
	}
	if DailySeed("2026-11-28") < 0 {
		t.Fatal("seed must be non-negative")
	}
}

func TestNewDailyGame_SameDaySamePuzzle(t *testing.T) {
	a, err := NewDailyGame("2026-11-28", CheckInstant)
	if err != nil {
		t.Fatal(err)
	}
	b, err := NewDailyGame("2026-11-28", CheckConflicts)
	if err != nil {
		t.Fatal(err)
	}
	if !samePuzzle(a, b) {
		t.Fatal("two games for the same day must have the same puzzle")
	}
}

func TestNewDailyGame_DifferentDaysDiffer(t *testing.T) {
	a, _ := NewDailyGame("2026-11-28", CheckInstant)
	b, _ := NewDailyGame("2026-11-29", CheckInstant)
	if samePuzzle(a, b) {
		t.Fatal("different days should give different puzzles")
	}
}

func TestNewDailyGame_Metadata(t *testing.T) {
	g, err := NewDailyGame("2026-11-28", CheckInstant)
	if err != nil {
		t.Fatal(err)
	}
	if g.Difficulty() != Daily || g.DailyDate() != "2026-11-28" {
		t.Fatalf("difficulty=%q daily=%q", g.Difficulty(), g.DailyDate())
	}
	if s := g.Stars(); s < 3 || s > 5 {
		t.Fatalf("daily stars = %d, want 3 to 5", s)
	}
	if !g.Active() || g.HintsLeft() != MaxHints {
		t.Fatal("a new daily game should be active with full hints")
	}
	if _, err := NewDailyGame("not-a-date", CheckInstant); err == nil {
		t.Fatal("invalid date should be rejected")
	}
}

func TestDailyState_RoundTrip(t *testing.T) {
	g, err := NewDailyGame("2026-11-28", CheckInstant)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Restore(g.State())
	if err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if r.DailyDate() != "2026-11-28" || r.Difficulty() != Daily {
		t.Fatalf("restored daily=%q difficulty=%q", r.DailyDate(), r.Difficulty())
	}
}

func TestDailyState_RejectsMismatchedDate(t *testing.T) {
	daily, _ := NewDailyGame("2026-11-28", CheckInstant)
	noDate := daily.State()
	noDate.Daily = ""
	if _, err := Restore(noDate); err == nil {
		t.Error("a daily game without a date should be rejected")
	}

	badDate := daily.State()
	badDate.Daily = "2026-02-30"
	if _, err := Restore(badDate); err == nil {
		t.Error("a daily game with an impossible date should be rejected")
	}

	medium := newTestGame(t).State()
	medium.Daily = "2026-11-28"
	if _, err := Restore(medium); err == nil {
		t.Error("a non-daily game carrying a date should be rejected")
	}
}

func TestDailyState_RejectsSwappedPuzzle(t *testing.T) {
	daily, _ := NewDailyGame("2026-11-28", CheckInstant)
	other, _ := NewDailyGame("2026-11-29", CheckInstant)
	tampered := daily.State()
	tampered.Puzzle, tampered.Solution = other.puzzle, other.solution
	tampered.Cells = other.puzzle
	if _, err := Restore(tampered); err == nil {
		t.Error("a daily save with another day's puzzle should be rejected")
	}
}
