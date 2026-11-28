// Package store persists per-user data: the leaderboard, the game in
// progress, and the location of the app data directory (also used for logs).
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"sudoku/internal/sudoku"
)

// MaxScores is how many scores are kept per difficulty.
const MaxScores = 5

// maxFileBytes caps how much of the leaderboard file is read. A real file is
// a few hundred bytes; anything larger is treated as corrupt.
const maxFileBytes = 1 << 20

// Difficulties are the leaderboard keys, in display order.
var Difficulties = []string{sudoku.Easy, sudoku.Medium, sudoku.Hard, sudoku.Daily}

// Replaceable in tests.
var (
	userConfigDir  = os.UserConfigDir
	executablePath = os.Executable
)

type Score struct {
	Seconds    int       `json:"seconds"`
	Errors     int       `json:"errors"`
	Hints      int       `json:"hints"`
	FinishedAt time.Time `json:"finished_at"`
}

type Leaderboard map[string][]Score // "Easy", "Medium", "Hard"

func exeDir() string {
	exe, err := executablePath()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// DataDir is the per-user directory for scores and logs. The executable's
// directory can be read-only (Program Files) or temporary (go run), so it is
// only a last resort.
func DataDir() string {
	base, err := userConfigDir()
	if err != nil {
		return exeDir()
	}
	dir := filepath.Join(base, "Sudoku")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return exeDir()
	}
	return dir
}

// Path is where the leaderboard is stored.
func Path() string {
	return filepath.Join(DataDir(), "sudoku_scores.json")
}

// legacyPath is where versions before 1.0.1 stored scores.
func legacyPath() string {
	return filepath.Join(exeDir(), "sudoku_scores.json")
}

func empty() Leaderboard {
	lb := Leaderboard{}
	for _, d := range Difficulties {
		lb[d] = []Score{}
	}
	return lb
}

// readCapped reads a file, refusing anything larger than maxFileBytes.
func readCapped(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFileBytes {
		return nil, fmt.Errorf("%s is larger than %d bytes", path, maxFileBytes)
	}
	return data, nil
}

// Load reads the leaderboard, falling back to the pre-1.0.1 location. A
// missing, oversized or corrupt file yields an empty leaderboard. Only the
// known difficulties are kept, and each keeps at most MaxScores entries, so a
// tampered file cannot grow the leaderboard without bound.
func Load() Leaderboard {
	data, err := readCapped(Path())
	if err != nil {
		data, err = readCapped(legacyPath())
	}
	if err != nil {
		return empty()
	}
	var raw map[string][]Score
	if err := json.Unmarshal(data, &raw); err != nil {
		log.Printf("ignoring unreadable leaderboard: %v", err)
		return empty()
	}
	lb := empty()
	for _, d := range Difficulties {
		kept := make([]Score, 0, MaxScores)
		for _, sc := range raw[d] {
			if len(kept) == MaxScores {
				break
			}
			if plausibleScore(sc) {
				kept = append(kept, sc)
			}
		}
		lb[d] = kept
	}
	return lb
}

// plausibleScore rejects entries no real game can produce, such as negative
// or absurd times, so a tampered file cannot show or sort them.
func plausibleScore(sc Score) bool {
	return sc.Seconds >= 0 && sc.Seconds <= maxScoreSeconds &&
		sc.Errors >= 0 && sc.Errors <= sudoku.MaxErrors &&
		sc.Hints >= 0 && sc.Hints <= sudoku.MaxHints
}

// maxScoreSeconds is the longest game the app accepts as a score. It matches
// the longest saved game the app will restore.
const maxScoreSeconds = 1000 * 3600

// writeAtomic writes data via a temp file + rename so a crash mid-write
// cannot destroy the previous contents.
func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		if werr != nil {
			return werr
		}
		return cerr
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// Save writes the leaderboard atomically.
func Save(lb Leaderboard) error {
	b, err := json.MarshalIndent(lb, "", "  ")
	if err != nil {
		return fmt.Errorf("encode leaderboard: %w", err)
	}
	if err := writeAtomic(Path(), b); err != nil {
		return fmt.Errorf("save leaderboard: %w", err)
	}
	return nil
}

// Add inserts a score, keeping the best MaxScores (fastest first, then
// fewest hints, then fewest errors, then earliest).
func Add(lb Leaderboard, diff string, s Score) {
	arr := append(append([]Score(nil), lb[diff]...), s)
	sort.SliceStable(arr, func(i, j int) bool {
		a, b := arr[i], arr[j]
		if a.Seconds != b.Seconds {
			return a.Seconds < b.Seconds
		}
		if a.Hints != b.Hints {
			return a.Hints < b.Hints
		}
		return a.Errors < b.Errors
	})
	if len(arr) > MaxScores {
		arr = arr[:MaxScores]
	}
	lb[diff] = arr
}

// GamePath is where the game in progress is saved.
func GamePath() string {
	return filepath.Join(DataDir(), "current_game.json")
}

// SaveGame writes the game in progress atomically.
func SaveGame(s sudoku.State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("encode game: %w", err)
	}
	if err := writeAtomic(GamePath(), b); err != nil {
		return fmt.Errorf("save game: %w", err)
	}
	return nil
}

// LoadGame restores the saved game in progress. It returns (nil, nil) when
// there is none, and an error when the file is unreadable or invalid.
func LoadGame() (*sudoku.Game, error) {
	data, err := readCapped(GamePath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load game: %w", err)
	}
	var s sudoku.State
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, fmt.Errorf("load game: %w", err)
	}
	g, err := sudoku.Restore(s)
	if err != nil {
		return nil, fmt.Errorf("load game: %w", err)
	}
	return g, nil
}

// DeleteGame removes the saved game, if any.
func DeleteGame() error {
	if err := os.Remove(GamePath()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete saved game: %w", err)
	}
	return nil
}
