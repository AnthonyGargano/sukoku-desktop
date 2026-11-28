package sudoku

import (
	"errors"
	"fmt"
	"math/rand"
)

const (
	// MaxErrors is the number of mistakes that ends a game.
	MaxErrors = 5
	// MaxHints is the number of hints granted per puzzle.
	MaxHints = 3
)

// Difficulty names as shown in the UI and used as leaderboard keys.
const (
	Easy   = "Easy"
	Medium = "Medium"
	Hard   = "Hard"
)

// CluesFor maps a difficulty name to the number of givens. Unknown names
// get the Medium clue count.
func CluesFor(difficulty string) int {
	switch difficulty {
	case Easy:
		return 40
	case Hard:
		return 25
	default:
		return 32
	}
}

// EntryResult describes what Place did.
type EntryResult int

const (
	// EntryIgnored means nothing changed (inactive game, given cell,
	// out-of-range input, or the cell already held that value).
	EntryIgnored EntryResult = iota
	// EntryCorrect means the value matched the solution.
	EntryCorrect
	// EntryWrong means the value was stored but is a mistake and was counted.
	EntryWrong
)

var (
	// ErrInactive is returned when the game is paused, solved or lost.
	ErrInactive = errors.New("game is not active")
	// ErrNoHints is returned when all hints have been used.
	ErrNoHints = errors.New("no hints left")
	// ErrBoardComplete is returned when there is nothing left to hint at.
	ErrBoardComplete = errors.New("board already complete")
)

// Hint is a suggested move. Logical is false for the random-reveal fallback.
type Hint struct {
	Row, Col, Value int
	Reason          string
	Logical         bool
}

// Game is one Sudoku game: the board, pencil notes, mistakes, hints and the
// clock. It is not safe for concurrent use; callers must serialise access.
type Game struct {
	difficulty string
	puzzle     Grid // givens only
	solution   Grid
	cells      Grid // givens plus player entries (wrong ones included)
	notes      [size][size]uint16

	errors    int
	hintsLeft int
	seconds   int

	paused  bool
	over    bool // lost: too many mistakes
	solved  bool
	claimed bool

	// intn picks a random index; replaceable in tests.
	intn func(n int) int
}

// NewGame generates a fresh puzzle for the given difficulty.
func NewGame(difficulty string) *Game {
	puzzle, solution := MakeUniquePuzzleFast(CluesFor(difficulty))
	return NewGameFromPuzzle(difficulty, puzzle, solution)
}

// NewGameFromPuzzle starts a game from a known puzzle and its solution.
func NewGameFromPuzzle(difficulty string, puzzle, solution Grid) *Game {
	return &Game{
		difficulty: difficulty,
		puzzle:     puzzle,
		solution:   solution,
		cells:      puzzle,
		hintsLeft:  MaxHints,
		intn:       rand.Intn,
	}
}

func inBounds(r, c int) bool { return r >= 0 && r < size && c >= 0 && c < size }

// Difficulty is the difficulty this game was started with.
func (g *Game) Difficulty() string { return g.difficulty }

// Value is the digit in a cell, or 0 if empty.
func (g *Game) Value(r, c int) int { return g.cells[r][c] }

// IsGiven reports whether a cell is part of the original puzzle.
func (g *Game) IsGiven(r, c int) bool { return g.puzzle[r][c] != 0 }

// IsWrong reports whether a cell holds a player entry that contradicts the solution.
func (g *Game) IsWrong(r, c int) bool {
	v := g.cells[r][c]
	return v != 0 && g.puzzle[r][c] == 0 && v != g.solution[r][c]
}

// HasNote reports whether pencil mark v is set in a cell.
func (g *Game) HasNote(r, c, v int) bool {
	return v >= 1 && v <= 9 && g.notes[r][c]&(1<<uint(v)) != 0
}

// Errors is the number of mistakes made so far.
func (g *Game) Errors() int { return g.errors }

// HintsLeft is the number of hints still available.
func (g *Game) HintsLeft() int { return g.hintsLeft }

// Seconds is the elapsed play time.
func (g *Game) Seconds() int { return g.seconds }

// Paused reports whether the clock and input are paused.
func (g *Game) Paused() bool { return g.paused }

// Over reports whether the game was lost.
func (g *Game) Over() bool { return g.over }

// Solved reports whether the board matches the solution.
func (g *Game) Solved() bool { return g.solved }

// Active reports whether the clock runs and input is accepted.
func (g *Game) Active() bool { return !g.paused && !g.over && !g.solved }

// Place enters v into a cell. A wrong value is kept on the board (the
// player erases it with Clear) and counts as a mistake.
func (g *Game) Place(r, c, v int) EntryResult {
	if !g.Active() || !inBounds(r, c) || v < 1 || v > 9 || g.IsGiven(r, c) {
		return EntryIgnored
	}
	if g.cells[r][c] == v {
		return EntryIgnored
	}
	g.cells[r][c] = v
	if v != g.solution[r][c] {
		g.errors++
		if g.errors >= MaxErrors {
			g.over = true
		}
		return EntryWrong
	}
	g.notes[r][c] = 0
	g.pruneNotes(r, c, v)
	if g.cells == g.solution {
		g.solved = true
	}
	return EntryCorrect
}

// pruneNotes removes pencil mark v from every peer of (r, c).
func (g *Game) pruneNotes(r, c, v int) {
	bit := uint16(1) << uint(v)
	for i := 0; i < size; i++ {
		g.notes[r][i] &^= bit
		g.notes[i][c] &^= bit
	}
	br, bc := (r/3)*3, (c/3)*3
	for i := br; i < br+3; i++ {
		for j := bc; j < bc+3; j++ {
			g.notes[i][j] &^= bit
		}
	}
}

// Clear erases a player entry. It reports whether anything changed.
func (g *Game) Clear(r, c int) bool {
	if !g.Active() || !inBounds(r, c) || g.IsGiven(r, c) || g.cells[r][c] == 0 {
		return false
	}
	g.cells[r][c] = 0
	return true
}

// ToggleNote flips pencil mark v in an empty player cell. It reports
// whether anything changed.
func (g *Game) ToggleNote(r, c, v int) bool {
	if !g.Active() || !inBounds(r, c) || v < 1 || v > 9 || g.IsGiven(r, c) || g.cells[r][c] != 0 {
		return false
	}
	g.notes[r][c] ^= uint16(1) << uint(v)
	return true
}

// Remaining is how many copies of digit v are still to be placed. Wrong
// entries do not count as placed.
func (g *Game) Remaining(v int) int {
	if v < 1 || v > 9 {
		return 0
	}
	left := 9
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if g.cells[r][c] == v && !g.IsWrong(r, c) {
				left--
			}
		}
	}
	return left
}

// Hint spends one hint. It prefers a logical single computed from the
// correct entries only (wrong entries are ignored), and otherwise points at
// a random unsolved cell and reveals its answer.
func (g *Game) Hint() (Hint, error) {
	if !g.Active() {
		return Hint{}, ErrInactive
	}
	if g.hintsLeft <= 0 {
		return Hint{}, ErrNoHints
	}

	var trusted Grid
	type cell struct{ r, c int }
	var unsolved []cell
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if g.cells[r][c] != 0 && !g.IsWrong(r, c) {
				trusted[r][c] = g.cells[r][c]
			} else {
				unsolved = append(unsolved, cell{r, c})
			}
		}
	}
	if len(unsolved) == 0 {
		return Hint{}, ErrBoardComplete
	}

	if r, c, v, reason, ok := FindHint(trusted); ok && v == g.solution[r][c] {
		g.hintsLeft--
		return Hint{Row: r, Col: c, Value: v, Reason: reason, Logical: true}, nil
	}

	pick := unsolved[g.intn(len(unsolved))]
	g.hintsLeft--
	return Hint{
		Row: pick.r, Col: pick.c, Value: g.solution[pick.r][pick.c],
		Reason: "No simple logical step available.",
	}, nil
}

// TogglePause flips the paused state and returns it. It does nothing once
// the game is solved or lost.
func (g *Game) TogglePause() bool {
	if g.over || g.solved {
		return g.paused
	}
	g.paused = !g.paused
	return g.paused
}

// Tick advances the clock by one second if the game is active and reports
// whether it did.
func (g *Game) Tick() bool {
	if !g.Active() {
		return false
	}
	g.seconds++
	return true
}

// FormatClock renders seconds as MM:SS (minutes keep counting past 59).
func FormatClock(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

// ClaimResult reports the final time and mistakes of a solved game exactly
// once, so a score can be recorded a single time.
func (g *Game) ClaimResult() (seconds, errs int, ok bool) {
	if !g.solved || g.claimed {
		return 0, 0, false
	}
	g.claimed = true
	return g.seconds, g.errors, true
}
