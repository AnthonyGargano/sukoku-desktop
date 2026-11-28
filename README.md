# Sudoku Desktop

A native desktop Sudoku game built with [Go](https://go.dev/) and [Fyne v2](https://fyne.io/). Featuring a fast puzzle generator with guaranteed unique solutions, pencil notes, smart hints, a game timer, leaderboards, and a polished dark-mode UI.

---

## Features

- **Uniquely-solvable puzzles** — every generated puzzle has exactly one valid solution, verified with a bitmask backtracking solver using Minimum Remaining Values (MRV) heuristic
- **Graded difficulty levels** — puzzles are graded by the techniques needed to solve them, not just clue count:
  - Easy (up to 40 clues): singles only
  - Medium (up to 32): needs pointing pairs, box/line reduction or naked pairs, and is always solvable with them
  - Hard (up to 25): needs at least those techniques, often more
- **Three themes** — Light, Medium (dark), Dark; the board keeps the same high-contrast colors in all of them
- **Pencil notes** — toggle note mode or hold `Shift`, and mark candidate digits in standard reading order (1–9)
- **Smart hints** — explains naked/hidden singles, pointing pairs, box/line reduction and naked pairs; otherwise reveals the cell with the fewest candidates; 3 hints per puzzle
- **Two checking modes** (chosen per game):
  - Instant check: wrong entries flash red and stay marked; after 5 mistakes you can keep playing (unranked), show the solution, or start over. Correct entries are locked so they can't be overwritten or erased by accident.
  - Conflicts only: entries aren't checked against the solution; only cells that clash with another in the same row, column or box are tinted red. No mistakes are counted and every entry stays editable.
- **Undo / Redo** — every entry, erase and note can be undone (mistakes stay counted)
- **Highlights** — the selected cell's row, column and box, other cells with the same digit, and matching pencil notes
- **Number palette** — shows remaining count per digit; completed digits are disabled
- **Accurate game timer** — measures real play time; pauses when you pause, minimise or switch windows
- **Autosave** — the game in progress is saved after every move and restored (paused) at the next launch
- **Leaderboard** — top 5 times per difficulty saved locally, sorted by time, then hints used, then errors
- **Daily puzzle** — one Medium puzzle per calendar day, the same for everyone; finish it once per day and build a streak
- **Stats** — games played, win rate and best time per difficulty, plus your daily streak
- **Number-first mode** — pick a digit on the palette, then tap the cells it belongs in
- **Keyboard support** — digits (top row or numpad), arrow keys to move, `Shift`+digit for notes, `Ctrl+Z`/`Ctrl+Y` for undo/redo
- **Rotating log files** — daily logs auto-compressed after 7 days, deleted after 1 year

---

## Requirements

| Tool | Version |
|---|---|
| Go | 1.23+ |
| Fyne | v2.7.0 (fetched automatically) |

**Platform dependencies for Fyne** (needed to compile from source):

- **Windows**: No extra dependencies
- **macOS**: Xcode command-line tools (`xcode-select --install`)
- **Linux**: `gcc`, `libgl1-mesa-dev`, `xorg-dev`

See the [Fyne Getting Started](https://docs.fyne.io/started/) guide for full details.

---

## Building from Source

```bash
# Clone the repo
git clone https://github.com/AnthonyGargano/sukoku-desktop.git
cd sukoku-desktop

# Fetch dependencies
go mod download

# Build a native executable (no console window on Windows)
go build -ldflags="-H windowsgui" -o Sudoku.exe    # Windows
go build -o sudoku                                  # macOS / Linux

# Run tests
go test ./...
```

---

## Running

Simply double-click the built executable, or run it from a terminal:

```bash
./Sudoku.exe   # Windows
./sudoku       # macOS / Linux
```

The leaderboard is saved as `sudoku_scores.json`, your stats as `stats.json`, the game in progress as `current_game.json`, and logs are written to a `logs/` folder, all under `%APPDATA%\Sudoku` on Windows (your OS user config directory elsewhere). If that location is unavailable, the app falls back to the folder containing the executable. Scores from older versions stored next to the executable are still read.

---

## How to Play

1. Choose the **Next game** difficulty and checking mode, then press **New** to generate a puzzle. If a game is in progress you'll be asked first. The window title shows the current game's difficulty.
2. Click any empty cell (or use the arrow keys) to select it, then press a number key **1–9** (or click a palette button) to fill it in.
3. With **Instant check**, correct entries are accepted and locked, and wrong entries **flash red** and stay marked until you erase them. After **5 mistakes** you can keep playing unranked, show the solution, or start a new game. With **Conflicts only**, nothing is checked until the board is complete; clashing digits are tinted red.
4. Use **Notes: ON** (or press `N`) to toggle pencil-mark mode, or hold `Shift` while typing a digit. Notes appear as small candidates in the cell.
5. Press **Hint** (or `H`) to get a logical hint with an explanation. If no logical step is available, the cell with the fewest candidates is revealed. You get 3 hints per puzzle, and hints used are shown on the leaderboard.
6. Press **Pause** (or `P`) to hide the board and stop the timer. The game also pauses when the window loses focus.
7. Complete the board correctly to stop the clock and record your score on the leaderboard.
8. Press **Daily puzzle** to play today's puzzle. It is the same for everyone and counts once per day, on the day it is for. Finishing it, losing it, or abandoning it after making progress uses up that day's puzzle. Daily games appear on the leaderboard under Daily. Puzzles from an earlier day can still be played, but they don't count.
9. Press **Stats** to see your results per difficulty and your daily streak.
10. With **Number first** turned on, click a digit on the palette to arm it (click it again to disarm), then click the cells it should go in. Clicking a digit when no cell is selected arms it; the armed digit is highlighted.

### Keyboard Shortcuts

| Key | Action |
|---|---|
| `1` – `9` (top row or numpad) | Enter digit (or toggle note in note mode) |
| `Shift` + `1` – `9` | Toggle note |
| Arrow keys | Move the selection |
| `Del` / `Backspace` / `0` | Clear selected cell (locked cells excepted) |
| `Ctrl+Z` | Undo |
| `Ctrl+Y` / `Ctrl+Shift+Z` | Redo |
| `H` | Hint |
| `N` | Toggle Notes mode |
| `P` | Pause / Resume |

---

## Project Structure

```
.
├── main.go                         # Entry point; initialises logging and panic recovery
├── ui.go                           # Fyne UI: renders the Game model, handles input and timer
├── theme_custom.go                 # Custom Fyne theme (Medium dark variant)
└── internal/
    ├── sudoku/
    │   ├── game.go                 # Game model: entries, notes, mistakes, hints, undo, clock, scoring
    │   ├── state.go                # Saved-game format and validated restore
    │   ├── engine.go               # Core Grid type, basic backtracking solver & generator
    │   ├── engine_opt.go           # Optimised bitmask solver (MRV) + graded puzzle generator
    │   ├── logic.go                # Human-style techniques: hints and difficulty grading
    │   └── *_test.go               # Unit, property and benchmark tests
    ├── store/store.go              # Leaderboard and saved game (atomic JSON save, bounded load)
    ├── store/stats.go              # Player stats: per-difficulty results and daily streak
    └── applog/applog.go            # Daily log file with gzip archiving and retention
```

---

## License

This project is open source. Feel free to fork, modify, and distribute.
