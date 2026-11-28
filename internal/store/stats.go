package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"sudoku/internal/sudoku"
)

// TrackStats are the lifetime numbers for one game type.
type TrackStats struct {
	Played      int `json:"played"`       // ranked games that ended in a win or a loss
	Won         int `json:"won"`          // ranked wins
	BestSeconds int `json:"best_seconds"` // fastest ranked win, 0 if none
}

// Stats are the lifetime numbers shown in the Stats dialog. Only ranked games
// count: a game lost and then continued unranked is counted once, as a loss.
type Stats struct {
	Tracks          map[string]TrackStats `json:"tracks"`
	DailyDone       string                `json:"daily_done"`     // last day a daily was finished (win or loss)
	DailyLastWin    string                `json:"daily_last_win"` // last day a daily was won
	DailyStreak     int                   `json:"daily_streak"`   // consecutive days won, ending at DailyLastWin
	BestDailyStreak int                   `json:"best_daily_streak"`
}

const dayLayout = "2006-01-02"

// statsPath is where the stats are saved.
func statsPath() string { return filepath.Join(DataDir(), "stats.json") }

func emptyStats() Stats {
	st := Stats{Tracks: map[string]TrackStats{}}
	for _, d := range Difficulties {
		st.Tracks[d] = TrackStats{}
	}
	return st
}

// LoadStats reads the stats. A missing, oversized or corrupt file gives empty
// stats, and out-of-range values are clamped, so a bad file cannot break the
// dialog.
func LoadStats() Stats {
	data, err := readCapped(statsPath())
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			log.Printf("ignoring stats: %v", err)
		}
		return emptyStats()
	}
	var raw Stats
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("ignoring unreadable stats: %v", err)
		return emptyStats()
	}
	st := emptyStats()
	for _, d := range Difficulties {
		t := raw.Tracks[d]
		t.Played = clamp(t.Played, maxStatCount)
		t.Won = min(clamp(t.Won, maxStatCount), t.Played)
		t.BestSeconds = clamp(t.BestSeconds, maxBestSeconds)
		st.Tracks[d] = t
	}
	if sudoku.ValidDate(raw.DailyDone) {
		st.DailyDone = raw.DailyDone
	}
	if sudoku.ValidDate(raw.DailyLastWin) {
		st.DailyLastWin = raw.DailyLastWin
	}
	st.DailyStreak = clamp(raw.DailyStreak, maxStatCount)
	st.BestDailyStreak = max(clamp(raw.BestDailyStreak, maxStatCount), st.DailyStreak)
	// The daily fields must agree with each other. A win sets both
	// DailyDone and DailyLastWin to its day, and only a later win keeps a
	// streak going, so a streak is valid only while DailyLastWin is DailyDone.
	if st.DailyLastWin == "" || st.DailyLastWin > st.DailyDone {
		st.DailyLastWin = ""
	}
	if st.DailyLastWin != st.DailyDone {
		st.DailyStreak = 0
	}
	st.BestDailyStreak = max(st.BestDailyStreak, st.DailyStreak)
	return st
}

// Clone returns a copy that shares no state with st.
func (st Stats) Clone() Stats {
	c := st
	c.Tracks = make(map[string]TrackStats, len(st.Tracks))
	for k, v := range st.Tracks {
		c.Tracks[k] = v
	}
	return c
}

// Bounds on values read from stats.json, so a hand-edited file cannot
// produce absurd numbers in the Stats dialog.
const (
	maxStatCount   = 10_000_000 // games or days
	maxBestSeconds = 100 * 3600 // a best time of 100 hours is already absurd
)

// clamp limits n to the range [0, hi].
func clamp(n, hi int) int {
	return min(max(n, 0), hi)
}

// SaveStats writes the stats atomically.
func SaveStats(st Stats) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("encode stats: %w", err)
	}
	if err := writeAtomic(statsPath(), b); err != nil {
		return fmt.Errorf("save stats: %w", err)
	}
	return nil
}

// RecordGame counts a ranked game on the given track. Unknown tracks are
// ignored. A win also updates the fastest time.
func (st *Stats) RecordGame(track string, won bool, seconds int) {
	t, ok := st.Tracks[track]
	if !ok {
		return
	}
	t.Played++
	if won {
		t.Won++
		if t.BestSeconds == 0 || seconds < t.BestSeconds {
			t.BestSeconds = seconds
		}
	}
	st.Tracks[track] = t
}

// RecordDaily records the outcome of the daily puzzle for a day. It reports
// false, and changes nothing, unless date is later than every day already
// recorded, so each day counts once and an older day can never overwrite
// a newer one. A win extends the streak when the previous day was also won;
// anything else starts it again.
func (st *Stats) RecordDaily(date string, won bool) bool {
	// Dates are YYYY-MM-DD, so string order is calendar order.
	if !sudoku.ValidDate(date) || date <= st.DailyDone {
		return false
	}
	st.DailyDone = date
	if !won {
		st.DailyStreak = 0
		return true
	}
	if st.DailyLastWin != "" && previousDay(date) == st.DailyLastWin {
		st.DailyStreak++
	} else {
		st.DailyStreak = 1
	}
	st.DailyLastWin = date
	st.BestDailyStreak = max(st.BestDailyStreak, st.DailyStreak)
	return true
}

// Summary is the text shown in the Stats dialog.
func (st Stats) Summary() string {
	var b strings.Builder
	for _, d := range Difficulties {
		t := st.Tracks[d]
		fmt.Fprintf(&b, "%s: ", d)
		if t.Played == 0 {
			b.WriteString("no games yet\n")
			continue
		}
		fmt.Fprintf(&b, "%d played, %d won (%d%%)", t.Played, t.Won, t.Won*100/t.Played)
		if t.BestSeconds > 0 {
			fmt.Fprintf(&b, ", best %s", sudoku.FormatClock(t.BestSeconds))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "\nDaily streak: %d (best %d)", st.DailyStreak, st.BestDailyStreak)
	return b.String()
}

// previousDay is the calendar day before date, which must be valid.
func previousDay(date string) string {
	t, err := time.Parse(dayLayout, date)
	if err != nil {
		return ""
	}
	return t.AddDate(0, 0, -1).Format(dayLayout)
}
