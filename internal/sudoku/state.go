package sudoku

import (
	"errors"
	"fmt"
	"time"
)

// StateVersion is the current saved-game format.
const StateVersion = 1

// Bounds on values accepted from a saved game.
const (
	maxSavedElapsed = 1000 * time.Hour
	maxSavedErrors  = 1 << 20
)

// State is the saved form of a game that is still in play, or lost but
// awaiting the player's choice to continue or reveal. Undo history is not
// saved.
type State struct {
	Version    int                `json:"version"`
	Difficulty string             `json:"difficulty"`
	Checking   string             `json:"checking"`
	Daily      string             `json:"daily,omitempty"`
	Puzzle     Grid               `json:"puzzle"`
	Solution   Grid               `json:"solution"`
	Cells      Grid               `json:"cells"`
	Notes      [size][size]uint16 `json:"notes"`
	Errors     int                `json:"errors"`
	HintsLeft  int                `json:"hints_left"`
	HintsUsed  int                `json:"hints_used"`
	ElapsedMS  int64              `json:"elapsed_ms"`
	Unranked   bool               `json:"unranked"`
	Lost       bool               `json:"lost"`
}

// State captures the game for saving. It is not meaningful once the game is
// solved or revealed; callers should discard saved state then.
func (g *Game) State() State {
	return State{
		Version:    StateVersion,
		Difficulty: g.difficulty,
		Checking:   g.mode.String(),
		Daily:      g.daily,
		Puzzle:     g.puzzle,
		Solution:   g.solution,
		Cells:      g.cells,
		Notes:      g.notes,
		Errors:     g.errors,
		HintsLeft:  g.hintsLeft,
		HintsUsed:  g.hintsUsed,
		ElapsedMS:  g.Elapsed().Milliseconds(),
		Unranked:   g.unranked,
		Lost:       g.over,
	}
}

// Restore rebuilds a game from saved state. A game in play comes back
// paused so the clock does not run until the player resumes; a lost game
// comes back lost. Saved files can be corrupt or hand-edited, so everything
// is validated first.
func Restore(s State) (*Game, error) {
	if err := s.validate(); err != nil {
		return nil, fmt.Errorf("saved game rejected: %w", err)
	}
	mode, _ := ParseCheckMode(s.Checking) // checked by validate
	g := newGame(s.Difficulty, mode, s.Puzzle, s.Solution, time.Now)
	g.daily = s.Daily
	g.cells = s.Cells
	g.notes = s.Notes
	g.errors = s.Errors
	g.hintsLeft = s.HintsLeft
	g.hintsUsed = s.HintsUsed
	g.elapsed = time.Duration(s.ElapsedMS) * time.Millisecond
	g.unranked = s.Unranked
	g.over = s.Lost
	g.paused = !s.Lost
	return g, nil
}

func (s State) validate() error {
	if s.Version != StateVersion {
		return fmt.Errorf("unsupported version %d", s.Version)
	}
	switch s.Difficulty {
	case Easy, Medium, Hard:
		if s.Daily != "" {
			return errors.New("only daily games have a date")
		}
	case Daily:
		if !ValidDate(s.Daily) {
			return fmt.Errorf("invalid daily date %q", s.Daily)
		}
		// The puzzle must be the one this date produces, so an edited save
		// cannot swap in an easier puzzle and still count as the daily.
		puzzle, solution := MakePuzzleSeeded(Medium, DailySeed(s.Daily))
		if s.Puzzle != puzzle || s.Solution != solution {
			return fmt.Errorf("puzzle does not match the daily for %s", s.Daily)
		}
	default:
		return fmt.Errorf("unknown difficulty %q", s.Difficulty)
	}
	mode, err := ParseCheckMode(s.Checking)
	if err != nil {
		return err
	}
	if mode == CheckConflicts && (s.Errors != 0 || s.Lost || s.Unranked) {
		return errors.New("conflicts-only games have no mistakes")
	}
	if !isCompleteSolution(s.Solution) {
		return errors.New("solution is not a valid completed grid")
	}
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			p, v := s.Puzzle[r][c], s.Cells[r][c]
			if p != 0 && p != s.Solution[r][c] {
				return errors.New("puzzle does not match solution")
			}
			if v < 0 || v > 9 || (p != 0 && v != p) {
				return errors.New("cells do not match puzzle")
			}
			if s.Notes[r][c]&^fullMask != 0 {
				return errors.New("invalid notes")
			}
		}
	}
	test := s.Puzzle
	if SolveCountMasked(&test, 2) != 1 {
		return errors.New("puzzle does not have a unique solution")
	}
	if s.Cells == s.Solution {
		return errors.New("game is already solved")
	}
	if s.Errors < 0 || s.Errors > maxSavedErrors {
		return fmt.Errorf("invalid error count %d", s.Errors)
	}
	// A ranked game is lost exactly when it reaches MaxErrors; an unranked
	// game is never lost.
	if s.Lost && s.Unranked {
		return errors.New("an unranked game cannot be lost")
	}
	if !s.Unranked && (s.Errors >= MaxErrors) != s.Lost {
		return fmt.Errorf("error count %d does not match lost=%v", s.Errors, s.Lost)
	}
	if s.HintsLeft < 0 || s.HintsUsed < 0 || s.HintsLeft+s.HintsUsed != MaxHints {
		return errors.New("invalid hint counts")
	}
	if s.ElapsedMS < 0 || s.ElapsedMS > maxSavedElapsed.Milliseconds() {
		return errors.New("invalid elapsed time")
	}
	return nil
}

// isCompleteSolution reports whether every row, column and box holds 1..9.
func isCompleteSolution(g Grid) bool {
	var rows, cols, boxes [size]uint16
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			v := g[r][c]
			if v < 1 || v > 9 {
				return false
			}
			bit := uint16(1) << uint(v)
			b := boxIndex(r, c)
			if rows[r]&bit != 0 || cols[c]&bit != 0 || boxes[b]&bit != 0 {
				return false
			}
			rows[r] |= bit
			cols[c] |= bit
			boxes[b] |= bit
		}
	}
	return true
}
