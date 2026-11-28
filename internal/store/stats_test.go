package store

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"sudoku/internal/sudoku"
)

func TestStats_RecordGame(t *testing.T) {
	st := emptyStats()
	st.RecordGame(sudoku.Medium, true, 200)
	st.RecordGame(sudoku.Medium, true, 150)
	st.RecordGame(sudoku.Medium, true, 300)
	st.RecordGame(sudoku.Medium, false, 0)
	got := st.Tracks[sudoku.Medium]
	if got.Played != 4 || got.Won != 3 || got.BestSeconds != 150 {
		t.Fatalf("Medium = %+v, want played 4, won 3, best 150", got)
	}
	st.RecordGame("Expert", true, 1)
	if _, ok := st.Tracks["Expert"]; ok {
		t.Fatal("unknown tracks must be ignored")
	}
}

func TestStats_DailyStreak(t *testing.T) {
	st := emptyStats()
	for _, d := range []string{"2026-11-26", "2026-11-27", "2026-11-28"} {
		if !st.RecordDaily(d, true) {
			t.Fatalf("%s should record", d)
		}
	}
	if st.DailyStreak != 3 || st.BestDailyStreak != 3 || st.DailyLastWin != "2026-11-28" {
		t.Fatalf("after 3 wins in a row: %+v", st)
	}

	st.RecordDaily("2026-11-30", true) // skipped the 29th
	if st.DailyStreak != 1 || st.BestDailyStreak != 3 {
		t.Fatalf("after a gap: streak %d best %d, want 1 and 3", st.DailyStreak, st.BestDailyStreak)
	}

	st.RecordDaily("2026-12-01", false) // a loss breaks the streak
	st.RecordDaily("2026-12-02", true)
	if st.DailyStreak != 1 {
		t.Fatalf("a loss should break the streak; streak = %d", st.DailyStreak)
	}
}

func TestStats_DailyCountsOncePerDay(t *testing.T) {
	st := emptyStats()
	if !st.RecordDaily("2026-11-28", true) {
		t.Fatal("first record should succeed")
	}
	if st.RecordDaily("2026-11-28", true) || st.RecordDaily("2026-11-28", false) {
		t.Fatal("a second record for the same day must be refused")
	}
	if st.DailyStreak != 1 {
		t.Fatalf("streak = %d after a repeated record, want 1", st.DailyStreak)
	}
	if st.RecordDaily("nonsense", true) {
		t.Fatal("invalid dates must be refused")
	}
}

func TestStats_DailyStreakAcrossMonthEnd(t *testing.T) {
	st := emptyStats()
	st.RecordDaily("2026-02-28", true)
	st.RecordDaily("2026-03-01", true)
	if st.DailyStreak != 2 {
		t.Fatalf("streak across the end of February = %d, want 2", st.DailyStreak)
	}
}

func TestStats_SaveLoadRoundTrip(t *testing.T) {
	useDirs(t)
	st := LoadStats()
	st.RecordGame(sudoku.Hard, true, 610)
	st.RecordDaily("2026-11-28", true)
	if err := SaveStats(st); err != nil {
		t.Fatalf("SaveStats: %v", err)
	}
	got := LoadStats()
	if got.Tracks[sudoku.Hard].Won != 1 || got.Tracks[sudoku.Hard].BestSeconds != 610 {
		t.Fatalf("track not restored: %+v", got.Tracks[sudoku.Hard])
	}
	if got.DailyStreak != 1 || got.DailyDone != "2026-11-28" {
		t.Fatalf("daily not restored: %+v", got)
	}
}

func TestLoadStats_MissingIsEmpty(t *testing.T) {
	useDirs(t)
	st := LoadStats()
	for _, d := range Difficulties {
		if _, ok := st.Tracks[d]; !ok {
			t.Fatalf("track %s missing from empty stats", d)
		}
	}
}

func TestLoadStats_ClampsBadValues(t *testing.T) {
	useDirs(t)
	bad := Stats{
		Tracks: map[string]TrackStats{
			sudoku.Easy: {Played: -5, Won: 3, BestSeconds: -1},
			sudoku.Hard: {Played: 2, Won: 9, BestSeconds: 40},
			"Expert":    {Played: 100},
		},
		DailyDone:       "not a date",
		DailyLastWin:    "2026-99-99",
		DailyStreak:     -4,
		BestDailyStreak: -1,
	}
	b, _ := json.Marshal(bad)
	if err := os.WriteFile(statsPath(), b, 0o600); err != nil {
		t.Fatal(err)
	}
	st := LoadStats()
	if e := st.Tracks[sudoku.Easy]; e.Played != 0 || e.Won != 0 || e.BestSeconds != 0 {
		t.Errorf("negative Easy not clamped: %+v", e)
	}
	if h := st.Tracks[sudoku.Hard]; h.Won != 2 {
		t.Errorf("Won above Played not clamped: %+v", h)
	}
	if _, ok := st.Tracks["Expert"]; ok {
		t.Error("unknown track kept")
	}
	if st.DailyDone != "" || st.DailyLastWin != "" || st.DailyStreak != 0 || st.BestDailyStreak != 0 {
		t.Errorf("invalid daily fields kept: %+v", st)
	}
}

func TestLoadStats_CorruptFileIsEmpty(t *testing.T) {
	useDirs(t)
	if err := os.WriteFile(statsPath(), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st := LoadStats(); st.Tracks[sudoku.Medium].Played != 0 {
		t.Fatal("corrupt stats should load as empty")
	}
}

func TestStats_OlderDailyCannotOverwriteNewer(t *testing.T) {
	st := emptyStats()
	st.RecordDaily("2026-11-28", true)
	if st.RecordDaily("2026-11-27", true) {
		t.Fatal("an older day must not be recorded after a newer one")
	}
	if st.RecordDaily("2026-11-28", false) {
		t.Fatal("the same day must not be recorded twice")
	}
	if st.DailyDone != "2026-11-28" || st.DailyLastWin != "2026-11-28" || st.DailyStreak != 1 {
		t.Fatalf("state changed by a refused record: %+v", st)
	}
}

func TestLoadStats_ClampsHugeValues(t *testing.T) {
	useDirs(t)
	raw := `{"tracks":{"Medium":{"played":99999999999,"won":99999999999,"best_seconds":99999999999}},"daily_streak":99999999999}`
	if err := os.WriteFile(statsPath(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	st := LoadStats()
	m := st.Tracks[sudoku.Medium]
	if m.Played > maxStatCount || m.Won > m.Played || m.BestSeconds > maxBestSeconds {
		t.Fatalf("values not clamped: %+v", m)
	}
	if st.DailyStreak > maxStatCount || st.BestDailyStreak < st.DailyStreak {
		t.Fatalf("streak not clamped: %+v", st)
	}
}

func TestLoadStats_DailyFieldsAgree(t *testing.T) {
	useDirs(t)
	// A streak that does not end on the last win, and a last win after the
	// last day recorded, are both impossible and must be repaired.
	raw := `{"tracks":{},"daily_done":"2026-11-27","daily_last_win":"2026-11-28","daily_streak":5,"best_daily_streak":5}`
	if err := os.WriteFile(statsPath(), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	st := LoadStats()
	if st.DailyLastWin != "" || st.DailyStreak != 0 {
		t.Fatalf("inconsistent daily fields kept: %+v", st)
	}
	if st.BestDailyStreak != 5 {
		t.Fatalf("best streak should be kept, got %d", st.BestDailyStreak)
	}
}

func TestStats_CloneIsIndependent(t *testing.T) {
	st := emptyStats()
	c := st.Clone()
	c.RecordGame(sudoku.Easy, true, 60)
	c.RecordDaily("2026-11-28", true)
	if st.Tracks[sudoku.Easy].Played != 0 || st.DailyDone != "" {
		t.Fatal("changing a clone must not change the original")
	}
}

func TestLoadStats_OversizedFileGivesEmptyStats(t *testing.T) {
	useDirs(t)
	big := make([]byte, 2<<20) // over the 1 MiB read cap
	if err := os.WriteFile(statsPath(), big, 0o600); err != nil {
		t.Fatal(err)
	}
	if st := LoadStats(); st.Tracks[sudoku.Medium].Played != 0 || st.DailyStreak != 0 {
		t.Fatalf("oversized file should load as empty stats, got %+v", st)
	}
}

func TestStats_Summary(t *testing.T) {
	st := emptyStats()
	st.RecordGame(sudoku.Medium, true, 150)
	st.RecordGame(sudoku.Medium, false, 0)
	st.RecordDaily("2026-11-28", true)
	got := st.Summary()
	for _, want := range []string{
		"Medium: 2 played, 1 won (50%), best 02:30",
		"Easy: no games yet",
		"Daily streak: 1 (best 1)",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("summary missing %q:\n%s", want, got)
		}
	}
}

func TestDifficulties_IncludesDaily(t *testing.T) {
	found := false
	for _, d := range Difficulties {
		if d == sudoku.Daily {
			found = true
		}
	}
	if !found {
		t.Fatal("Daily must have a leaderboard")
	}
}
