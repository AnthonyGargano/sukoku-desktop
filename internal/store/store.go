// Package store persists per-user data: the leaderboard and the location of
// the app data directory (also used for logs).
package store

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// MaxScores is how many scores are kept per difficulty.
const MaxScores = 5

// maxFileBytes caps how much of the leaderboard file is read. A real file is
// a few hundred bytes; anything larger is treated as corrupt.
const maxFileBytes = 1 << 20

// Difficulties are the leaderboard keys, in display order.
var Difficulties = []string{"Easy", "Medium", "Hard"}

// Replaceable in tests.
var (
	userConfigDir  = os.UserConfigDir
	executablePath = os.Executable
)

type Score struct {
	Seconds    int       `json:"seconds"`
	Errors     int       `json:"errors"`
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
		scores := raw[d]
		if len(scores) > MaxScores {
			scores = scores[:MaxScores]
		}
		kept := make([]Score, 0, len(scores))
		lb[d] = append(kept, scores...)
	}
	return lb
}

// Save writes the leaderboard atomically (temp file + rename) so a crash
// mid-write cannot destroy existing scores.
func Save(lb Leaderboard) error {
	b, err := json.MarshalIndent(lb, "", "  ")
	if err != nil {
		return fmt.Errorf("encode leaderboard: %w", err)
	}
	path := Path()
	tmp, err := os.CreateTemp(filepath.Dir(path), "sudoku_scores-*.tmp")
	if err != nil {
		return fmt.Errorf("save leaderboard: %w", err)
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(b)
	cerr := tmp.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		if werr != nil {
			return fmt.Errorf("save leaderboard: %w", werr)
		}
		return fmt.Errorf("save leaderboard: %w", cerr)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("save leaderboard: %w", err)
	}
	return nil
}

// Add inserts a score, keeping the best MaxScores (fastest first, then
// fewest errors, then earliest).
func Add(lb Leaderboard, diff string, s Score) {
	arr := append(append([]Score(nil), lb[diff]...), s)
	sort.SliceStable(arr, func(i, j int) bool {
		if arr[i].Seconds == arr[j].Seconds {
			return arr[i].Errors < arr[j].Errors
		}
		return arr[i].Seconds < arr[j].Seconds
	})
	if len(arr) > MaxScores {
		arr = arr[:MaxScores]
	}
	lb[diff] = arr
}
