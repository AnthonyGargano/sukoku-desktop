package sudoku

import (
	"errors"
	"fmt"
	"hash/fnv"
	"math/bits"
	"math/rand"
	"time"
)

const (
	// MaxErrors is the number of mistakes that ends a game.
	MaxErrors = 5
	// MaxHints is the number of hints granted per puzzle.
	MaxHints = 3
	// maxHistory caps the undo stack; older moves are forgotten.
	maxHistory = 1000
)

// Difficulty names as shown in the UI and used as leaderboard keys. Daily is
// the shared puzzle for each calendar day; it is graded like Medium.
const (
	Easy   = "Easy"
	Medium = "Medium"
	Hard   = "Hard"
	Daily  = "Daily"
)

// dateLayout is the calendar-day format used for daily puzzles.
const dateLayout = "2006-01-02"

// ValidDate reports whether s is a calendar day in YYYY-MM-DD form.
func ValidDate(s string) bool {
	_, err := time.Parse(dateLayout, s)
	return err == nil
}

// DailySeed maps a calendar day to the seed of that day's puzzle. FNV-1a is
// fixed by its definition, so every machine gets the same puzzle for a day.
func DailySeed(date string) int64 {
	h := fnv.New64a()
	h.Write([]byte("sudoku-daily:" + date))
	return int64(h.Sum64() >> 1) // keep it non-negative
}

// CluesFor maps a difficulty name to the maximum number of givens. Unknown
// names get the Medium clue count.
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

// CheckMode controls what feedback the player gets on entries. It is fixed
// for the life of a game, so it cannot be switched to peek at correctness.
type CheckMode int

const (
	// CheckInstant checks entries against the solution: mistakes are marked
	// and counted, and correct entries are locked.
	CheckInstant CheckMode = iota
	// CheckConflicts never consults the solution while playing: only rule
	// clashes are shown, nothing is counted, and entries stay editable.
	CheckConflicts
)

func (m CheckMode) String() string {
	if m == CheckConflicts {
		return "conflicts"
	}
	return "instant"
}

// ParseCheckMode is the inverse of CheckMode.String.
func ParseCheckMode(s string) (CheckMode, error) {
	switch s {
	case "instant":
		return CheckInstant, nil
	case "conflicts":
		return CheckConflicts, nil
	default:
		return 0, fmt.Errorf("unknown check mode %q", s)
	}
}

// EntryResult describes what Place did.
type EntryResult int

const (
	// EntryIgnored means nothing changed (inactive game, given or locked
	// cell, out-of-range input, or the cell already held that value).
	EntryIgnored EntryResult = iota
	// EntryCorrect means the value matched the solution (instant checking).
	EntryCorrect
	// EntryWrong means the value was stored but is a mistake and was counted
	// (instant checking).
	EntryWrong
	// EntryPlaced means the value was stored without being checked
	// (conflicts-only checking).
	EntryPlaced
)

var (
	// ErrInactive is returned when the game is paused, solved or lost.
	ErrInactive = errors.New("game is not active")
	// ErrNoHints is returned when all hints have been used.
	ErrNoHints = errors.New("no hints left")
	// ErrBoardComplete is returned when there is nothing left to hint at.
	ErrBoardComplete = errors.New("board already complete")
)

// Hint is a suggested move. Logical is false for the reveal fallback.
type Hint struct {
	Row, Col, Value int
	Reason          string
	Logical         bool
	Technique       Technique
}

// Result is the outcome of a solved, ranked game.
type Result struct {
	Seconds, Errors, Hints int
}

type snapshot struct {
	cells Grid
	notes [size][size]uint16
}

// Game is one Sudoku game: the board, pencil notes, mistakes, hints, undo
// history and the clock. It is not safe for concurrent use; callers must
// serialise access.
type Game struct {
	difficulty string
	daily      string // calendar day for a daily game, else ""
	mode       CheckMode
	puzzle     Grid // givens only
	solution   Grid
	cells      Grid // givens plus player entries (wrong ones included)
	notes      [size][size]uint16

	errors    int
	hintsLeft int
	hintsUsed int

	// Play time is elapsed plus, while the clock runs, now() - runningSince.
	// Wall-clock time is used so a slow or stalled UI ticker cannot skew it.
	elapsed      time.Duration
	runningSince time.Time // zero while the clock is stopped
	now          func() time.Time

	paused   bool
	over     bool // lost: too many mistakes
	solved   bool
	claimed  bool
	unranked bool // kept playing after a loss; never reaches the leaderboard
	revealed bool // solution shown after a loss
	shown    [size][size]bool

	undo, redo []snapshot

	// intn picks a random index; replaceable in tests.
	intn func(n int) int
}

// NewGame generates a fresh puzzle for the given difficulty.
func NewGame(difficulty string, mode CheckMode) *Game {
	puzzle, solution := MakePuzzle(difficulty)
	return NewGameFromPuzzle(difficulty, mode, puzzle, solution)
}

// NewDailyGame returns the puzzle for a calendar day (YYYY-MM-DD). Everyone
// who plays a given day gets the same puzzle.
func NewDailyGame(date string, mode CheckMode) (*Game, error) {
	if !ValidDate(date) {
		return nil, fmt.Errorf("invalid date %q", date)
	}
	puzzle, solution := MakePuzzleSeeded(Medium, DailySeed(date))
	g := newGame(Daily, mode, puzzle, solution, time.Now)
	g.daily = date
	g.syncClock()
	return g, nil
}

// DailyDate is the calendar day of a daily game, or "" for other games.
func (g *Game) DailyDate() string { return g.daily }

// NewGameFromPuzzle starts a game from a known puzzle and its solution. The
// clock starts immediately.
func NewGameFromPuzzle(difficulty string, mode CheckMode, puzzle, solution Grid) *Game {
	g := newGame(difficulty, mode, puzzle, solution, time.Now)
	g.syncClock()
	return g
}

func newGame(difficulty string, mode CheckMode, puzzle, solution Grid, now func() time.Time) *Game {
	return &Game{
		difficulty: difficulty,
		mode:       mode,
		puzzle:     puzzle,
		solution:   solution,
		cells:      puzzle,
		hintsLeft:  MaxHints,
		now:        now,
		intn:       rand.Intn,
	}
}

func inBounds(r, c int) bool { return r >= 0 && r < size && c >= 0 && c < size }

// Difficulty is the difficulty this game was started with.
func (g *Game) Difficulty() string { return g.difficulty }

// Stars rates the original puzzle from 1 to 5 by the hardest technique it
// needs. Five is the hardest.
func (g *Game) Stars() int { return Grade(g.puzzle).Stars() }

// Mode is the checking mode this game was started with.
func (g *Game) Mode() CheckMode { return g.mode }

// Value is the digit in a cell, or 0 if empty.
func (g *Game) Value(r, c int) int { return g.cells[r][c] }

// IsGiven reports whether a cell is part of the original puzzle.
func (g *Game) IsGiven(r, c int) bool { return g.puzzle[r][c] != 0 }

// wrong reports whether a cell holds a player entry that contradicts the
// solution, whatever the checking mode.
func (g *Game) wrong(r, c int) bool {
	v := g.cells[r][c]
	return v != 0 && g.puzzle[r][c] == 0 && v != g.solution[r][c]
}

// IsWrong reports whether a cell is marked as a mistake. Only instant
// checking marks mistakes.
func (g *Game) IsWrong(r, c int) bool { return g.mode == CheckInstant && g.wrong(r, c) }

// IsConflict reports whether a filled cell shares its digit with another
// cell in the same row, column or box.
func (g *Game) IsConflict(r, c int) bool {
	v := g.cells[r][c]
	if v == 0 {
		return false
	}
	for i := 0; i < size; i++ {
		if (i != c && g.cells[r][i] == v) || (i != r && g.cells[i][c] == v) {
			return true
		}
	}
	br, bc := (r/3)*3, (c/3)*3
	for i := br; i < br+3; i++ {
		for j := bc; j < bc+3; j++ {
			if (i != r || j != c) && g.cells[i][j] == v {
				return true
			}
		}
	}
	return false
}

// isLocked reports whether a cell can no longer change: a given, or (with
// instant checking) a player entry that matches the solution.
func (g *Game) isLocked(r, c int) bool {
	if g.IsGiven(r, c) {
		return true
	}
	return g.mode == CheckInstant && g.cells[r][c] != 0 && g.cells[r][c] == g.solution[r][c]
}

// IsRevealed reports whether a cell's digit was filled in by RevealSolution.
func (g *Game) IsRevealed(r, c int) bool { return g.shown[r][c] }

// HasNote reports whether pencil mark v is set in a cell.
func (g *Game) HasNote(r, c, v int) bool {
	return v >= 1 && v <= 9 && g.notes[r][c]&(1<<uint(v)) != 0
}

// Errors is the number of mistakes made so far.
func (g *Game) Errors() int { return g.errors }

// HintsLeft is the number of hints still available.
func (g *Game) HintsLeft() int { return g.hintsLeft }

// HintsUsed is the number of hints spent.
func (g *Game) HintsUsed() int { return g.hintsUsed }

// Elapsed is the play time so far.
func (g *Game) Elapsed() time.Duration {
	d := g.elapsed
	if !g.runningSince.IsZero() {
		d += g.now().Sub(g.runningSince)
	}
	if d < 0 {
		return 0
	}
	return d
}

// Seconds is the elapsed play time in whole seconds.
func (g *Game) Seconds() int { return int(g.Elapsed() / time.Second) }

// Paused reports whether the clock and input are paused.
func (g *Game) Paused() bool { return g.paused }

// Over reports whether the game was lost and the player has not chosen to
// keep playing.
func (g *Game) Over() bool { return g.over }

// Solved reports whether the board matches the solution.
func (g *Game) Solved() bool { return g.solved }

// Unranked reports whether the player kept playing after a loss.
func (g *Game) Unranked() bool { return g.unranked }

// Revealed reports whether the solution was shown.
func (g *Game) Revealed() bool { return g.revealed }

// Finished reports whether the game has ended (solved, lost or revealed).
func (g *Game) Finished() bool { return g.over || g.solved || g.revealed }

// Active reports whether the clock runs and input is accepted.
func (g *Game) Active() bool { return !g.paused && !g.Finished() }

// HasProgress reports whether the player has done anything worth keeping:
// an entry, a note, a mistake or a hint.
func (g *Game) HasProgress() bool {
	return g.cells != g.puzzle || g.notes != [size][size]uint16{} || g.errors > 0 || g.hintsUsed > 0
}

// syncClock starts or stops the clock to match Active.
func (g *Game) syncClock() {
	running := !g.runningSince.IsZero()
	switch {
	case g.Active() && !running:
		g.runningSince = g.now()
	case !g.Active() && running:
		g.elapsed += g.now().Sub(g.runningSince)
		g.runningSince = time.Time{}
	}
}

// remember pushes the current board onto the undo stack and clears redo.
func (g *Game) remember() {
	g.undo = append(g.undo, snapshot{g.cells, g.notes})
	if len(g.undo) > maxHistory {
		g.undo = append(g.undo[:0], g.undo[len(g.undo)-maxHistory:]...)
	}
	g.redo = g.redo[:0]
}

// Place enters v into a cell. With instant checking, a wrong value is kept
// on the board (the player erases it with Clear) and counts as a mistake,
// and correct entries are locked. With conflicts-only checking every entry
// is accepted unchecked and clears the digit from peer notes.
func (g *Game) Place(r, c, v int) EntryResult {
	if !g.Active() || !inBounds(r, c) || v < 1 || v > 9 || g.isLocked(r, c) {
		return EntryIgnored
	}
	if g.cells[r][c] == v {
		return EntryIgnored
	}
	g.remember()
	g.cells[r][c] = v
	if g.mode == CheckConflicts {
		g.notes[r][c] = 0
		g.pruneNotes(r, c, v)
		g.checkSolved()
		return EntryPlaced
	}
	if v != g.solution[r][c] {
		g.errors++
		if g.errors >= MaxErrors && !g.unranked {
			g.over = true
			g.syncClock()
		}
		return EntryWrong
	}
	g.notes[r][c] = 0
	g.pruneNotes(r, c, v)
	g.checkSolved()
	return EntryCorrect
}

func (g *Game) checkSolved() {
	if g.cells == g.solution {
		g.solved = true
		g.syncClock()
	}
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

// Clear erases a player entry. Givens, and correct entries under instant
// checking, are locked. It reports whether anything changed.
func (g *Game) Clear(r, c int) bool {
	if !g.Active() || !inBounds(r, c) || g.isLocked(r, c) || g.cells[r][c] == 0 {
		return false
	}
	g.remember()
	g.cells[r][c] = 0
	return true
}

// ToggleNote flips pencil mark v in an empty player cell. It reports
// whether anything changed.
func (g *Game) ToggleNote(r, c, v int) bool {
	if !g.Active() || !inBounds(r, c) || v < 1 || v > 9 || g.IsGiven(r, c) || g.cells[r][c] != 0 {
		return false
	}
	g.remember()
	g.notes[r][c] ^= uint16(1) << uint(v)
	return true
}

// CanUndo reports whether Undo would change anything.
func (g *Game) CanUndo() bool { return g.Active() && len(g.undo) > 0 }

// CanRedo reports whether Redo would change anything.
func (g *Game) CanRedo() bool { return g.Active() && len(g.redo) > 0 }

// Undo restores the board and notes from before the last move. Mistakes
// already made stay counted.
func (g *Game) Undo() bool {
	if !g.CanUndo() {
		return false
	}
	g.redo = append(g.redo, snapshot{g.cells, g.notes})
	last := g.undo[len(g.undo)-1]
	g.undo = g.undo[:len(g.undo)-1]
	g.cells, g.notes = last.cells, last.notes
	return true
}

// Redo reapplies the last undone move.
func (g *Game) Redo() bool {
	if !g.CanRedo() {
		return false
	}
	g.undo = append(g.undo, snapshot{g.cells, g.notes})
	next := g.redo[len(g.redo)-1]
	g.redo = g.redo[:len(g.redo)-1]
	g.cells, g.notes = next.cells, next.notes
	return true
}

// Remaining is how many copies of digit v are still to be placed. Under
// instant checking wrong entries do not count as placed; under
// conflicts-only checking every entry does, so the count reveals nothing.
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
	return max(left, 0)
}

// Hint spends one hint. It works from the correct entries only (wrong
// entries are ignored) and prefers a logical step, explaining any
// eliminations that lead to it. Otherwise it reveals the answer of the
// unsolved cell with the fewest candidates.
func (g *Game) Hint() (Hint, error) {
	if !g.Active() {
		return Hint{}, ErrInactive
	}
	if g.hintsLeft <= 0 {
		return Hint{}, ErrNoHints
	}

	var trusted Grid
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if !g.wrong(r, c) {
				trusted[r][c] = g.cells[r][c]
			}
		}
	}
	if trusted == g.solution {
		return Hint{}, ErrBoardComplete
	}

	p, v, tech, reason, ok, b := logicalHint(trusted)
	if ok && v == g.solution[p.r][p.c] {
		g.spendHint()
		return Hint{Row: p.r, Col: p.c, Value: v, Reason: reason, Logical: true, Technique: tech}, nil
	}

	var fewest []cellPos
	best := 10
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if trusted[r][c] != 0 {
				continue
			}
			n := bits.OnesCount16(b.cand[r][c])
			if n < best {
				best, fewest = n, fewest[:0]
			}
			if n == best {
				fewest = append(fewest, cellPos{r, c})
			}
		}
	}
	pick := fewest[g.intn(len(fewest))]
	g.spendHint()
	return Hint{
		Row: pick.r, Col: pick.c, Value: g.solution[pick.r][pick.c],
		Reason: fmt.Sprintf("No step found with the techniques I know. %s has the fewest options (%d), so here is its answer.",
			cellName(pick), best),
	}, nil
}

func (g *Game) spendHint() {
	g.hintsLeft--
	g.hintsUsed++
}

// TogglePause flips the paused state and returns it. It does nothing once
// the game has finished.
func (g *Game) TogglePause() bool {
	if g.Finished() {
		return g.paused
	}
	g.paused = !g.paused
	g.syncClock()
	return g.paused
}

// ContinueUnranked lets the player keep going after a loss. Mistakes keep
// counting but no longer end the game, and the result is never ranked.
func (g *Game) ContinueUnranked() bool {
	if !g.over || g.revealed {
		return false
	}
	g.over = false
	g.unranked = true
	g.syncClock()
	return true
}

// RevealSolution fills in every cell that is not already correct and ends
// the game. It is only available after a loss.
func (g *Game) RevealSolution() bool {
	if !g.over || g.revealed {
		return false
	}
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			if g.cells[r][c] != g.solution[r][c] {
				g.shown[r][c] = true
			}
		}
	}
	g.cells = g.solution
	g.notes = [size][size]uint16{}
	g.revealed = true
	g.syncClock()
	return true
}

// FormatClock renders seconds as MM:SS (minutes keep counting past 59).
func FormatClock(seconds int) string {
	if seconds < 0 {
		seconds = 0
	}
	return fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)
}

// ClaimResult reports the result of a solved, ranked game exactly once, so a
// score can be recorded a single time.
func (g *Game) ClaimResult() (Result, bool) {
	if !g.solved || g.claimed || g.unranked {
		return Result{}, false
	}
	g.claimed = true
	return Result{Seconds: g.Seconds(), Errors: g.errors, Hints: g.hintsUsed}, true
}
