package main

import (
	"errors"
	"image/color"
	"log"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"sudoku/internal/store"
	"sudoku/internal/sudoku"
)

const size = sudoku.Size

/* ===========================
   UI data structures
   =========================== */

// UICell holds the canvas objects for one board cell. All game state lives
// in sudoku.Game; renderBoard copies it onto these objects.
type UICell struct {
	row, col int

	bg  *canvas.Rectangle // white cell background + border
	txt *canvas.Text      // big digit

	// pencil notes: 1..9 (index 0 unused). These are canvas.Text
	// placed in ABSOLUTE board coordinates and added *above* the cell widget.
	nT [10]*canvas.Text
}

type tapCell struct {
	widget.BaseWidget
	cell  *UICell
	onTap func(*UICell)
}

func newTapCell(c *UICell, onTap func(*UICell)) *tapCell {
	t := &tapCell{cell: c, onTap: onTap}
	t.ExtendBaseWidget(t)
	return t
}

func (t *tapCell) CreateRenderer() fyne.WidgetRenderer {
	// Only background + big value here.
	// Notes are added to the board grid as separate canvas objects (above).
	return widget.NewSimpleRenderer(container.NewMax(t.cell.bg, t.cell.txt))
}

func (t *tapCell) Tapped(*fyne.PointEvent) {
	if t.onTap != nil {
		t.onTap(t.cell)
	}
}
func (t *tapCell) TappedSecondary(*fyne.PointEvent) {}

/* ===========================
   App State (UI)
   =========================== */

type AppState struct {
	app fyne.App
	win fyne.Window

	// core board widgets
	grid        *fyne.Container // absolute board layer: cells + note texts
	boardView   *fyne.Container // grid + thick lines
	pausedLayer *fyne.Container // overlay that hides the board while paused

	// data
	game     *sudoku.Game
	cells    [][]*UICell
	selected *UICell

	// clock
	timerLabel *widget.Label
	btnPause   *widget.Button
	ticker     *time.Ticker

	// status, hints, notes, history
	errorsLabel *widget.Label
	btnHint     *widget.Button
	btnNotes    *widget.Button
	btnNew      *widget.Button
	btnUndo     *widget.Button
	btnRedo     *widget.Button
	notesOn     bool
	shiftHeld   bool // Shift+digit enters a note
	generating  bool
	btnDaily    *widget.Button
	dailyStars  *widget.Label
	btnStats    *widget.Button
	btnNumFirst *widget.Button
	numberFirst bool         // palette arms a digit; tapping a cell places it
	armed       int          // digit armed in number-first mode, 0 if none
	abandoning  *sudoku.Game // today's daily being replaced; its loss counts once the new game is ready
	dailyEnded  string       // today's date once its daily has ended this session; blocks a replay even if stats were not saved
	saveWarned  bool         // the user has been told saving failed
	flashTimer  *time.Timer  // pending end-of-flash refresh; replaced on each wrong entry

	// difficulty, checking mode & palette
	diff        *widget.Select
	checkSelect *widget.Select
	paletteBox  *fyne.Container
	paletteBtns []*widget.Button // [1..9]

	// leaderboard
	lbView LabelLike
	lb     store.Leaderboard
	stats  store.Stats

	// theme
	themeSelect *widget.Select

	// rendering constants
	cellPx    float32
	textPt    float32
	notePt    float32
	boardSize fyne.Size

	// Board colors. The board is white in every theme, so these are opaque
	// and theme-independent.
	bgWhite       color.NRGBA
	hlPeer        color.NRGBA // row, column and box of the selected cell
	hlSame        color.NRGBA // other cells holding the selected digit
	hlSelected    color.NRGBA
	wrongFlash    color.NRGBA
	wrongCellBg   color.NRGBA // persistent tint for incorrect entries
	wrongColor    color.NRGBA // digit color for incorrect entries
	userColor     color.NRGBA
	givenColor    color.NRGBA
	revealedColor color.NRGBA // digits filled in by Show solution
	noteColor     color.NRGBA
	noteHiColor   color.NRGBA // notes matching the selected digit
}

// LabelLike lets us swap a label for richer views later.
type LabelLike interface {
	SetText(string)
}

/* ===========================
   Construction & top-level
   =========================== */

func NewAppState(a fyne.App, w fyne.Window) *AppState {
	s := &AppState{
		app:         a,
		win:         w,
		cellPx:      48,
		textPt:      22,
		notePt:      12,
		paletteBtns: make([]*widget.Button, 10), // 1..9 used
		lbView:      widget.NewLabel(""),

		bgWhite:       color.NRGBA{255, 255, 255, 255},
		hlPeer:        color.NRGBA{226, 234, 245, 255},
		hlSame:        color.NRGBA{198, 228, 205, 255},
		hlSelected:    color.NRGBA{168, 204, 245, 255},
		wrongFlash:    color.NRGBA{255, 140, 140, 255},
		wrongCellBg:   color.NRGBA{255, 205, 205, 255},
		wrongColor:    color.NRGBA{176, 30, 30, 255},
		userColor:     color.NRGBA{25, 25, 25, 255},
		givenColor:    color.NRGBA{20, 20, 20, 255},
		revealedColor: color.NRGBA{30, 90, 200, 255},
		noteColor:     color.NRGBA{50, 50, 60, 255},
		noteHiColor:   color.NRGBA{0, 90, 200, 255},
	}
	s.boardSize = fyne.NewSize(s.cellPx*size, s.cellPx*size)
	return s
}

// Build creates the whole UI tree and returns it.
func (s *AppState) Build() fyne.CanvasObject {
	s.lb = store.Load()
	s.stats = store.LoadStats()

	s.buildBoard()
	top := s.makeTopBar()
	palette := s.makePaletteRow()

	// Dark theme handles the bar background; just pad the containers.
	topBar := container.NewPadded(top)
	paletteBar := container.NewPadded(palette)
	modeBar := container.NewPadded(s.makeModeBar())

	centered := container.NewStack(container.NewCenter(s.boardView), s.pausedLayer)
	boardPad := container.NewPadded(container.NewVBox(layout.NewSpacer(), container.NewCenter(centered), layout.NewSpacer()))

	side := container.NewVBox(s.lbView.(fyne.CanvasObject))

	return container.NewBorder(
		container.NewVBox(topBar, paletteBar, modeBar),
		side, nil, nil,
		container.NewPadded(boardPad),
	)
}

/* ===========================
   Bars & helpers
   =========================== */

func (s *AppState) makeTopBar() *fyne.Container {
	// difficulty of the next game; the current game keeps its own
	s.diff = widget.NewSelect([]string{sudoku.Easy, sudoku.Medium, sudoku.Hard}, nil)
	s.diff.SetSelected(sudoku.Medium)
	s.diff.OnChanged = func(v string) {
		s.updateLBView(v)
	}
	s.checkSelect = widget.NewSelect([]string{checkInstantLabel, checkConflictsLabel}, nil)
	s.checkSelect.SetSelected(checkInstantLabel)

	// theme select
	s.themeSelect = widget.NewSelect([]string{"Light", "Medium", "Dark"}, nil)
	s.themeSelect.SetSelected("Medium")
	s.themeSelect.OnChanged = func(v string) { s.setTheme(v) }

	// timer + pause
	s.timerLabel = widget.NewLabel("00:00")
	s.btnPause = widget.NewButton("Pause", func() { s.onPause() })
	s.btnPause.Importance = widget.HighImportance

	s.errorsLabel = widget.NewLabel("Errors: 0/" + strconv.Itoa(sudoku.MaxErrors))

	// hint & notes
	s.btnHint = widget.NewButton("Hint ("+strconv.Itoa(sudoku.MaxHints)+")", func() { s.onHint() })
	s.btnHint.Importance = widget.HighImportance

	s.btnNotes = widget.NewButton("Notes: OFF", func() { s.onNotesToggle() })
	s.btnNotes.Importance = widget.MediumImportance

	// new puzzle
	s.btnNew = widget.NewButton("New", func() { s.onNewGame() })
	s.btnNew.Importance = widget.HighImportance

	// widget.Label naturally renders white text because the app uses DarkTheme.
	return container.NewHBox(
		widget.NewLabel("Next game:"), s.diff, s.checkSelect,
		widget.NewSeparator(),
		widget.NewLabel("Theme:"), s.themeSelect,
		layout.NewSpacer(),
		widget.NewLabel("Time:"), s.timerLabel, s.btnPause,
		widget.NewSeparator(),
		s.errorsLabel,
		layout.NewSpacer(),
		s.btnHint,
		widget.NewSeparator(),
		s.btnNotes,
		widget.NewSeparator(),
		s.btnNew,
	)
}

const (
	checkInstantLabel   = "Instant check"
	checkConflictsLabel = "Conflicts only"
)

func modeLabel(m sudoku.CheckMode) string {
	if m == sudoku.CheckConflicts {
		return checkConflictsLabel
	}
	return checkInstantLabel
}

func (s *AppState) selectedMode() sudoku.CheckMode {
	if s.checkSelect.Selected == checkConflictsLabel {
		return sudoku.CheckConflicts
	}
	return sudoku.CheckInstant
}

func (s *AppState) makePaletteRow() *fyne.Container {
	s.paletteBox = container.NewHBox()
	for v := 1; v <= 9; v++ {
		num := v
		btn := widget.NewButton(strconv.Itoa(v), func() { s.onPalette(num) })
		btn.Importance = widget.MediumImportance
		s.paletteBtns[v] = btn
		s.paletteBox.Add(btn)
	}
	s.btnUndo = widget.NewButton("Undo", func() { s.onUndo() })
	s.btnRedo = widget.NewButton("Redo", func() { s.onRedo() })
	s.paletteBox.Add(layout.NewSpacer())
	s.paletteBox.Add(widget.NewSeparator())
	s.paletteBox.Add(s.btnUndo)
	s.paletteBox.Add(s.btnRedo)
	s.updatePalette()
	return s.paletteBox
}

/* ===========================
   Board construction
   =========================== */

func (s *AppState) buildBoard() {
	s.grid = container.NewWithoutLayout()
	s.grid.Resize(s.boardSize)
	s.cells = make([][]*UICell, size)

	// cells + notes
	for r := 0; r < size; r++ {
		row := make([]*UICell, size)
		for c := 0; c < size; c++ {
			bg := canvas.NewRectangle(s.bgWhite)
			bg.StrokeColor = color.NRGBA{0, 0, 0, 255}
			bg.StrokeWidth = 1

			txt := canvas.NewText("", s.userColor)
			txt.TextSize = s.textPt
			txt.Alignment = fyne.TextAlignCenter

			cl := &UICell{row: r, col: c, bg: bg, txt: txt}

			// absolute placement
			x0 := float32(c) * s.cellPx
			y0 := float32(r) * s.cellPx
			wc := s.cellPx
			hc := s.cellPx

			tc := newTapCell(cl, func(sel *UICell) {
				if s.game == nil || s.game.Paused() {
					return
				}
				s.selected = sel
				if s.numberFirst && s.armed != 0 {
					s.onDigit(s.armed)
				}
				s.renderBoard()
			})
			tc.Resize(fyne.NewSize(wc, hc))
			tc.Move(fyne.NewPos(x0, y0))

			bg.Resize(fyne.NewSize(wc, hc))
			bg.Move(fyne.NewPos(x0, y0))
			txt.Resize(fyne.NewSize(wc, hc))
			txt.Move(fyne.NewPos(x0, y0))

			s.grid.Add(tc) // add cell first (under notes)

			// notes (reading order: 1-3 top row, 4-6 middle, 7-9 bottom, 5=center)
			nw := wc / 3
			nh := hc / 3
			cx := x0 + wc/2 - nw/2
			cy := y0 + hc/2 - nh/2

			makeNote := func(i int, X, Y float32) {
				t := canvas.NewText("", s.noteColor)
				t.TextSize = s.notePt
				t.Alignment = fyne.TextAlignCenter
				t.TextStyle = fyne.TextStyle{Monospace: true}
				t.Resize(fyne.NewSize(nw, nh))
				t.Move(fyne.NewPos(X, Y))
				cl.nT[i] = t
				s.grid.Add(t) // above cell
			}
			makeNote(1, x0, y0)
			makeNote(2, x0+wc/2-nw/2, y0)
			makeNote(3, x0+wc-nw, y0)
			makeNote(4, x0, y0+hc/2-nh/2)
			makeNote(5, cx, cy)
			makeNote(6, x0+wc-nw, y0+hc/2-nh/2)
			makeNote(7, x0, y0+hc-nh)
			makeNote(8, x0+wc/2-nw/2, y0+hc-nh)
			makeNote(9, x0+wc-nw, y0+hc-nh)

			row[c] = cl
		}
		s.cells[r] = row
	}

	// thick 3×3 lines
	lines := container.NewWithoutLayout()
	makeV := func(x float32, thick bool) {
		ln := canvas.NewLine(color.NRGBA{0, 0, 0, 255})
		if thick {
			ln.StrokeWidth = 4
		} else {
			ln.StrokeWidth = 2
		}
		ln.Position1 = fyne.NewPos(x, 0)
		ln.Position2 = fyne.NewPos(x, s.boardSize.Height)
		lines.Add(ln)
	}
	makeH := func(y float32, thick bool) {
		ln := canvas.NewLine(color.NRGBA{0, 0, 0, 255})
		if thick {
			ln.StrokeWidth = 4
		} else {
			ln.StrokeWidth = 2
		}
		ln.Position1 = fyne.NewPos(0, y)
		ln.Position2 = fyne.NewPos(s.boardSize.Width, y)
		lines.Add(ln)
	}
	makeV(0, true)
	makeV(s.boardSize.Width, true)
	makeH(0, true)
	makeH(s.boardSize.Height, true)
	for i := 1; i <= 2; i++ {
		x := float32(3*i) * s.cellPx
		y := float32(3*i) * s.cellPx
		makeV(x, true)
		makeH(y, true)
	}

	// Opaque white backing so the app background never shows through the board.
	backing := canvas.NewRectangle(s.bgWhite)
	backing.SetMinSize(s.boardSize)
	s.boardView = container.NewMax(backing, s.grid, lines)
	s.boardView.Resize(s.boardSize)

	// paused overlay: opaque, so the board cannot be read while the clock is stopped
	shade := canvas.NewRectangle(color.NRGBA{235, 235, 235, 255})
	shade.SetMinSize(s.boardSize)
	overlay := canvas.NewText("PAUSED", color.NRGBA{60, 60, 60, 255})
	overlay.TextSize = 28
	overlay.Alignment = fyne.TextAlignCenter
	sub := canvas.NewText("Press Resume or P to continue", color.NRGBA{90, 90, 90, 255})
	sub.TextSize = 14
	sub.Alignment = fyne.TextAlignCenter
	s.pausedLayer = container.NewStack(shade, container.NewCenter(container.NewVBox(overlay, sub)))
	s.pausedLayer.Hide()
}

/* ===========================
   Theme switching
   =========================== */

// setTheme changes the app chrome. The board keeps its own colors.
func (s *AppState) setTheme(name string) {
	switch name {
	case "Dark":
		s.app.Settings().SetTheme(theme.DarkTheme())
	case "Light":
		s.app.Settings().SetTheme(theme.LightTheme())
	default: // Medium
		if nt := NewMediumTheme(); nt != nil {
			s.app.Settings().SetTheme(nt)
		} else {
			s.app.Settings().SetTheme(theme.LightTheme())
		}
	}
	s.renderBoard()
}

/* ===========================
   Game control
   =========================== */

// Start applies the default theme, resumes a saved game or generates a new
// one, and starts the clock. main.go calls this after creating the window.
func (s *AppState) Start() {
	s.setTheme("Medium")
	g, err := store.LoadGame()
	if err != nil {
		log.Printf("%v", err)
		if derr := store.DeleteGame(); derr != nil {
			log.Printf("%v", derr)
		}
	}
	if g != nil {
		if g.Difficulty() != sudoku.Daily { // daily games have no entry in the dropdown
			s.diff.SetSelected(g.Difficulty())
		}
		s.checkSelect.SetSelected(modeLabel(g.Mode()))
		s.startGame(g) // games in play come back paused; lost ones ask in onStarted
	} else {
		s.generateGame() // generates the first puzzle off the UI thread
	}
	s.startClock()
}

// onStarted runs once the window is up, so dialogs can be shown reliably.
func (s *AppState) onStarted() {
	if s.game != nil && s.game.Over() {
		// A lost daily is recorded again here: if its loss never reached the
		// stats file, this stops a replay. A daily already counted is refused
		// by recordResult, so nothing is counted twice.
		if s.game.DailyDate() != "" {
			s.recordResult(s.game, false, 0)
		}
		s.showGameOver()
	}
}

// startGame makes g the current game and resets all per-game UI state.
func (s *AppState) startGame(g *sudoku.Game) {
	if s.flashTimer != nil {
		s.flashTimer.Stop()
	}
	s.game = g
	s.selected = nil
	title := "Sudoku — " + g.Difficulty()
	if day := g.DailyDate(); day != "" {
		stars := starText(g.Stars())
		title += " " + day + "  " + stars
		if s.dailyStars != nil {
			s.dailyStars.SetText("Difficulty " + stars)
		}
	} else if s.dailyStars != nil {
		s.dailyStars.SetText("")
	}
	if g.Mode() == sudoku.CheckConflicts {
		title += " (conflicts only)"
	}
	s.win.SetTitle(title)
	s.syncPauseUI()
	s.renderBoard()
	s.updateLBView(g.Difficulty())
	s.saveGame()
}

// onNewGame starts a new game at the chosen difficulty.
func (s *AppState) onNewGame() {
	s.guardAbandon(s.generateGame)
}

// guardAbandon runs next once the current game may be abandoned. A game in
// progress is paused while the player decides, and resumed if they cancel.
// Abandoning today's daily after making progress counts as a loss, so a
// daily cannot be restarted until it is solved.
func (s *AppState) guardAbandon(next func()) {
	if s.generating {
		return
	}
	if g := s.game; g != nil && !g.Finished() && g.HasProgress() {
		// Pause (hiding the board) while the player decides, so the decision
		// costs no play time; resume on cancel only if we paused it.
		pausedHere := g.Active()
		if pausedHere {
			s.onPause()
		}
		msg := "Abandon the current game and start a new one?"
		if g.DailyDate() == todayDate() {
			msg = "Abandon today's daily puzzle? Abandoning it counts as a loss, and you can't play it again today."
		}
		dialog.ShowConfirm("New game", msg,
			func(ok bool) {
				if ok {
					if g.DailyDate() == todayDate() {
						s.abandoning = g // recorded as a loss when the new game is ready
					}
					next()
					return
				}
				if pausedHere && s.game == g && g.Paused() {
					s.onPause()
				}
			}, s.win)
		return
	}
	next()
}

// generateGame builds a puzzle at the chosen difficulty and mode.
func (s *AppState) generateGame() {
	diff, mode := s.diff.Selected, s.selectedMode()
	s.generate(func() (*sudoku.Game, error) { return sudoku.NewGame(diff, mode), nil })
}

// onDaily starts today's puzzle. It is the same for everyone, and each day
// can be finished once.
func (s *AppState) onDaily() {
	today := todayDate()
	if g := s.game; g != nil && g.DailyDate() == today {
		if !g.Finished() {
			return // today's puzzle is already on screen
		}
		// A finished daily still on screen, such as a lost game restored at
		// startup, has used up today's puzzle even if the stats were not saved.
		dialog.ShowInformation("Daily puzzle", "You've already played today's puzzle. The next one is tomorrow.", s.win)
		return
	}
	if s.stats.DailyDone == today || s.dailyEnded == today {
		dialog.ShowInformation("Daily puzzle", "You've already finished today's puzzle. The next one is tomorrow.", s.win)
		return
	}
	mode := s.selectedMode()
	s.guardAbandon(func() {
		s.generate(func() (*sudoku.Game, error) { return sudoku.NewDailyGame(today, mode) })
	})
}

// generate builds a game off the UI thread (Hard can take a while) and swaps
// it in when ready.
func (s *AppState) generate(build func() (*sudoku.Game, error)) {
	if s.generating {
		return
	}
	s.generating = true
	s.btnNew.Disable()
	s.btnDaily.Disable()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[panic] new game: %v", r)
				fyne.Do(func() {
					s.generating = false
					s.abandoning = nil
					s.btnNew.Enable()
					s.btnDaily.Enable()
					// The previous puzzle is still on screen, so say so.
					dialog.ShowError(errors.New("Could not create a new puzzle. The current game is still active; please try again."), s.win)
				})
			}
		}()
		g, err := build()
		fyne.Do(func() {
			s.generating = false
			s.btnNew.Enable()
			s.btnDaily.Enable()
			abandoned := s.abandoning
			s.abandoning = nil
			if err != nil {
				dialog.ShowError(err, s.win)
				return
			}
			// An abandoned daily counts as a loss only once it is really
			// replaced, so a failed generation leaves it playable and uncounted.
			if abandoned != nil {
				s.recordResult(abandoned, false, 0)
			}
			s.startGame(g)
		})
	}()
}

// errNotCounted means a result is outside the rules for counting: an unranked
// game, or a daily that is not for today or was already counted.
var errNotCounted = errors.New("result not counted")

// recordResult counts a finished ranked game in the stats. A daily counts only
// when finished on its own day, and once per day. The stats change only if
// they were saved, so memory and disk agree. It returns nil if the result
// counted, errNotCounted if the rules refuse it, or the save error. Callers
// decide what the leaderboard does with the answer.
func (s *AppState) recordResult(g *sudoku.Game, won bool, seconds int) error {
	if g.Unranked() {
		return errNotCounted
	}
	next := s.stats.Clone()
	if day := g.DailyDate(); day != "" {
		if day != todayDate() {
			return errNotCounted
		}
		s.dailyEnded = day // set even if the save fails, so this session cannot replay it
		if !next.RecordDaily(day, won) {
			return errNotCounted
		}
	}
	next.RecordGame(g.Difficulty(), won, seconds)
	if err := store.SaveStats(next); err != nil {
		log.Printf("%v", err)
		return err
	}
	s.stats = next
	return nil
}

// todayDate is the local calendar day in the saved-date format.
func todayDate() string { return time.Now().Format("2006-01-02") }

func (s *AppState) onStats() {
	dialog.ShowInformation("Stats", s.stats.Summary(), s.win)
}

// onNumberFirst toggles number-first mode: pick a digit on the palette, then
// tap the cells it should go in.
func (s *AppState) onNumberFirst() {
	s.numberFirst = !s.numberFirst
	s.armed = 0
	if s.numberFirst {
		s.btnNumFirst.SetText("Number first: ON")
	} else {
		s.btnNumFirst.SetText("Number first: OFF")
	}
	s.updatePalette()
}

// onPalette handles a palette click. In number-first mode it arms the digit
// (clicking it again disarms it); otherwise it enters the digit or a note.
func (s *AppState) onPalette(v int) {
	if s.numberFirst {
		if s.armed == v {
			s.armed = 0
		} else {
			s.armed = v
		}
		s.updatePalette()
		return
	}
	s.onDigit(v)
}

func (s *AppState) makeModeBar() *fyne.Container {
	s.btnDaily = widget.NewButton("Daily puzzle", func() { s.onDaily() })
	s.btnDaily.Importance = widget.HighImportance
	s.dailyStars = widget.NewLabel("")
	s.btnStats = widget.NewButton("Stats", func() { s.onStats() })
	s.btnNumFirst = widget.NewButton("Number first: OFF", func() { s.onNumberFirst() })
	s.btnNumFirst.Importance = widget.MediumImportance
	return container.NewHBox(s.btnDaily, s.dailyStars, s.btnStats, widget.NewSeparator(), s.btnNumFirst, layout.NewSpacer())
}

// starText draws a 1-to-5 rating. Five filled stars is the hardest puzzle.
func starText(n int) string {
	if n < 1 {
		n = 1
	}
	if n > 5 {
		n = 5
	}
	return strings.Repeat("★", n) + strings.Repeat("☆", 5-n)
}

// startClock refreshes the clock label for the life of the app. The model
// measures real elapsed time, so the ticker only drives the display; all
// model access happens on the UI thread via fyne.Do.
func (s *AppState) startClock() {
	s.ticker = time.NewTicker(250 * time.Millisecond)
	go func(t *time.Ticker) {
		for range t.C {
			fyne.Do(func() {
				if s.game == nil {
					return
				}
				if txt := sudoku.FormatClock(s.game.Seconds()); s.timerLabel.Text != txt {
					s.timerLabel.SetText(txt)
				}
			})
		}
	}(s.ticker)
}

// saveGame keeps the on-disk copy in step with the current game. Games in
// play with progress are saved, and so are lost games until the player picks
// what to do next; solved, revealed or untouched games remove the saved copy.
func (s *AppState) saveGame() {
	if s.game == nil {
		return
	}
	var err error
	if s.game.Solved() || s.game.Revealed() || !s.game.HasProgress() {
		err = store.DeleteGame()
	} else {
		err = store.SaveGame(s.game.State())
	}
	if err == nil {
		return
	}
	log.Printf("%v", err)
	if !s.saveWarned {
		s.saveWarned = true
		dialog.ShowInformation("Save failed",
			"Your game could not be saved to disk, so it may not be restored after closing the app.", s.win)
	}
}

// onDigit handles a digit from the palette or keyboard: a note in notes
// mode or while Shift is held, otherwise an entry.
func (s *AppState) onDigit(v int) {
	if s.notesOn || s.shiftHeld {
		s.toggleNote(v)
	} else {
		s.applyNumber(v)
	}
}

func (s *AppState) applyNumber(v int) {
	if s.game == nil || s.selected == nil {
		return
	}
	cl := s.selected
	switch s.game.Place(cl.row, cl.col, v) {
	case sudoku.EntryIgnored:
		return
	case sudoku.EntryWrong:
		s.renderBoard()
		// flashWrong sets the cell red and schedules refreshHighlights after the delay.
		s.flashWrong(cl)
		s.saveGame()
		if s.game.Over() {
			s.recordResult(s.game, false, 0)
			s.showGameOver()
		}
	case sudoku.EntryCorrect, sudoku.EntryPlaced:
		s.renderBoard()
		// Record the score before saveGame drops the autosave of a solved game.
		if s.game.Solved() {
			s.onSolved()
		}
		s.saveGame()
	}
}

func (s *AppState) clearSelected() {
	if s.game == nil || s.selected == nil {
		return
	}
	if s.game.Clear(s.selected.row, s.selected.col) {
		s.renderBoard()
		s.saveGame()
	}
}

func (s *AppState) toggleNote(v int) {
	if s.game == nil || s.selected == nil {
		return
	}
	if s.game.ToggleNote(s.selected.row, s.selected.col, v) {
		s.renderBoard()
		s.saveGame()
	}
}

func (s *AppState) onUndo() {
	if s.game != nil && s.game.Undo() {
		s.renderBoard()
		s.saveGame()
	}
}

func (s *AppState) onRedo() {
	if s.game != nil && s.game.Redo() {
		s.renderBoard()
		s.saveGame()
	}
}

// moveSelection moves the selected cell, starting at the top-left corner.
func (s *AppState) moveSelection(dr, dc int) {
	if s.game == nil || s.game.Paused() {
		return
	}
	if s.selected == nil {
		s.selected = s.cells[0][0]
	} else {
		r := min(max(s.selected.row+dr, 0), size-1)
		c := min(max(s.selected.col+dc, 0), size-1)
		s.selected = s.cells[r][c]
	}
	s.renderBoard()
}

func (s *AppState) onSolved() {
	g := s.game
	if g.Unranked() {
		dialog.ShowInformation("Solved!",
			"Nicely done. This game was unranked, so it is not on the leaderboard.\nTime: "+sudoku.FormatClock(g.Seconds()), s.win)
		return
	}
	res, ok := g.ClaimResult()
	if !ok {
		return
	}
	msg := "Time: " + sudoku.FormatClock(res.Seconds) + "\nErrors: " + strconv.Itoa(res.Errors) + "\nHints: " + strconv.Itoa(res.Hints)
	// The claim above is spent even if the result cannot be saved: a solved
	// board cannot be solved again, so the warning below is the only recourse.
	switch err := s.recordResult(g, true, res.Seconds); {
	case err == nil:
		store.Add(s.lb, g.Difficulty(), store.Score{Seconds: res.Seconds, Errors: res.Errors, Hints: res.Hints, FinishedAt: time.Now()})
		if err := store.Save(s.lb); err != nil {
			log.Printf("%v", err)
			msg += "\n\nWarning: this score could not be saved to disk and will be lost when the app closes."
		}
	case errors.Is(err, errNotCounted):
		msg += "\n\nThis daily isn't counted: each daily counts once, on the day it is for."
	default:
		msg += "\n\nWarning: this result could not be saved to disk, so it is not on the stats or the leaderboard."
	}
	// Show the board the score went to, which may differ from the dropdown.
	s.updateLBView(g.Difficulty())
	dialog.ShowInformation("Solved!", msg, s.win)
}

// showGameOver offers to keep playing unranked, show the solution, or start over.
func (s *AppState) showGameOver() {
	g := s.game
	var d *dialog.CustomDialog
	keep := widget.NewButton("Keep playing (unranked)", func() {
		d.Hide()
		if s.game == g && g.ContinueUnranked() {
			s.renderBoard()
			s.saveGame()
		}
	})
	show := widget.NewButton("Show solution", func() {
		d.Hide()
		if s.game == g && g.RevealSolution() {
			s.selected = nil
			s.renderBoard()
			s.saveGame()
		}
	})
	again := widget.NewButton("New game", func() {
		d.Hide()
		s.onNewGame()
	})
	keep.Importance = widget.HighImportance
	msg := widget.NewLabel("You made " + strconv.Itoa(sudoku.MaxErrors) + " mistakes, so this game won't count on the leaderboard.\n" +
		"You can keep playing for practice, see the solution, or start a new game.")
	d = dialog.NewCustomWithoutButtons("Game over", msg, s.win)
	d.SetButtons([]fyne.CanvasObject{keep, show, again})
	d.Show()
}

// syncPauseUI shows or hides the paused overlay to match the game.
func (s *AppState) syncPauseUI() {
	if s.game != nil && s.game.Paused() {
		s.pausedLayer.Show()
		s.btnPause.SetText("Resume")
	} else {
		s.pausedLayer.Hide()
		s.btnPause.SetText("Pause")
	}
}

func (s *AppState) onPause() {
	if s.game == nil {
		return
	}
	s.game.TogglePause()
	s.syncPauseUI()
	s.updateStatus()
	s.saveGame()
}

// autoPause pauses when the window loses focus or is minimised.
func (s *AppState) autoPause() {
	s.shiftHeld = false
	if s.game != nil && s.game.Active() {
		s.onPause()
	}
}

func (s *AppState) onNotesToggle() {
	s.notesOn = !s.notesOn
	if s.notesOn {
		s.btnNotes.SetText("Notes: ON")
	} else {
		s.btnNotes.SetText("Notes: OFF")
	}
}

func (s *AppState) onHint() {
	if s.game == nil {
		return
	}
	h, err := s.game.Hint()
	switch {
	case errors.Is(err, sudoku.ErrNoHints):
		dialog.ShowInformation("Hint", "No hints left.", s.win)
		return
	case errors.Is(err, sudoku.ErrBoardComplete):
		dialog.ShowInformation("Hint", "Board already complete.", s.win)
		return
	case errors.Is(err, sudoku.ErrInactive):
		dialog.ShowInformation("Hint", "Hints are unavailable while the game is paused or finished.", s.win)
		return
	case err != nil:
		dialog.ShowError(err, s.win)
		return
	}
	s.selected = s.cells[h.Row][h.Col]
	s.renderBoard()
	s.saveGame()
	answer := "\n\nAnswer: " + strconv.Itoa(h.Value) + " at row " + strconv.Itoa(h.Row+1) + ", col " + strconv.Itoa(h.Col+1) + "."
	dialog.ShowInformation("Hint", wrapText(h.Reason, 70)+answer, s.win)
}

// onKey handles keyboard input.
func (s *AppState) onKey(ev *fyne.KeyEvent) {
	switch ev.Name {
	case fyne.KeyH:
		s.onHint()
		return
	case fyne.KeyN:
		s.onNotesToggle()
		return
	case fyne.KeyP:
		s.onPause()
		return
	case fyne.KeyDelete, fyne.KeyBackspace, fyne.Key0:
		s.clearSelected()
		return
	case fyne.KeyUp:
		s.moveSelection(-1, 0)
		return
	case fyne.KeyDown:
		s.moveSelection(1, 0)
		return
	case fyne.KeyLeft:
		s.moveSelection(0, -1)
		return
	case fyne.KeyRight:
		s.moveSelection(0, 1)
		return
	}
	// Numpad digits arrive as the same key names as the top-row digits.
	k := string(ev.Name)
	if len(k) != 1 {
		return
	}
	v, err := strconv.Atoi(k)
	if err != nil || v < 1 || v > 9 {
		return
	}
	s.onDigit(v)
}

func isShift(k fyne.KeyName) bool { return k == desktop.KeyShiftLeft || k == desktop.KeyShiftRight }

/* ===========================
   Render/utility
   =========================== */

// wrapText breaks lines at word boundaries so long hints fit in a dialog.
func wrapText(text string, width int) string {
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			switch {
			case line == "":
				line = w
			case len([]rune(line))+1+len([]rune(w)) > width:
				out = append(out, line)
				line = w
			default:
				line += " " + w
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n")
}

// setText updates a canvas.Text and only refreshes it if something changed.
func setText(t *canvas.Text, text string, col color.Color, style fyne.TextStyle) {
	if t.Text == text && t.Color == col && t.TextStyle == style {
		return
	}
	t.Text, t.Color, t.TextStyle = text, col, style
	t.Refresh()
}

// flagged reports whether a cell gets the red tint: a mistake under instant
// checking, or a rule clash under conflicts-only checking.
func (s *AppState) flagged(r, c int) bool {
	g := s.game
	if g.Mode() == sudoku.CheckConflicts {
		return g.IsConflict(r, c)
	}
	return g.IsWrong(r, c)
}

// selectedValue is the digit in the selected cell, or 0.
func (s *AppState) selectedValue() int {
	if s.game == nil || s.selected == nil {
		return 0
	}
	return s.game.Value(s.selected.row, s.selected.col)
}

// renderBoard copies the model onto the canvas objects.
func (s *AppState) renderBoard() {
	if s.game == nil {
		return
	}
	g := s.game
	selValue := s.selectedValue()
	for r := 0; r < size; r++ {
		for c := 0; c < size; c++ {
			cl := s.cells[r][c]
			v := g.Value(r, c)
			text := ""
			if v != 0 {
				text = strconv.Itoa(v)
			}
			switch {
			case g.IsGiven(r, c):
				setText(cl.txt, text, s.givenColor, fyne.TextStyle{Bold: true})
			case s.flagged(r, c):
				setText(cl.txt, text, s.wrongColor, fyne.TextStyle{})
			case g.IsRevealed(r, c):
				setText(cl.txt, text, s.revealedColor, fyne.TextStyle{Italic: true})
			default:
				setText(cl.txt, text, s.userColor, fyne.TextStyle{})
			}
			for i := 1; i <= 9; i++ {
				if cl.nT[i] == nil {
					continue
				}
				note := ""
				if v == 0 && g.HasNote(r, c, i) {
					note = strconv.Itoa(i)
				}
				if i == selValue {
					setText(cl.nT[i], note, s.noteHiColor, fyne.TextStyle{Monospace: true, Bold: true})
				} else {
					setText(cl.nT[i], note, s.noteColor, fyne.TextStyle{Monospace: true})
				}
			}
		}
	}
	s.refreshHighlights()
	s.updatePalette()
	s.updateStatus()
}

func (s *AppState) updateStatus() {
	g := s.game
	switch {
	case g.Revealed():
		s.errorsLabel.SetText("Solution shown")
	case g.Unranked():
		s.errorsLabel.SetText("Errors: " + strconv.Itoa(g.Errors()) + " (unranked)")
	case g.Mode() == sudoku.CheckConflicts:
		s.errorsLabel.SetText("Conflicts only")
	default:
		s.errorsLabel.SetText("Errors: " + strconv.Itoa(g.Errors()) + "/" + strconv.Itoa(sudoku.MaxErrors))
	}
	s.btnHint.SetText("Hint (" + strconv.Itoa(g.HintsLeft()) + ")")
	s.timerLabel.SetText(sudoku.FormatClock(g.Seconds()))
	setEnabled(s.btnUndo, g.CanUndo())
	setEnabled(s.btnRedo, g.CanRedo())
	setEnabled(s.btnPause, !g.Finished())
}

func setEnabled(b *widget.Button, on bool) {
	if on {
		b.Enable()
	} else {
		b.Disable()
	}
}

func (s *AppState) refreshHighlights() {
	if s.game == nil {
		return
	}
	g := s.game
	wrong := func(cl *UICell) bool { return s.flagged(cl.row, cl.col) }

	for _, row := range s.cells {
		for _, cl := range row {
			// Base: white; persistent red tint for mistakes or conflicts.
			if wrong(cl) {
				cl.bg.FillColor = s.wrongCellBg
			} else {
				cl.bg.FillColor = s.bgWhite
			}
			cl.bg.StrokeColor = color.NRGBA{0, 0, 0, 255}
			cl.bg.StrokeWidth = 1
		}
	}
	if s.selected != nil {
		sel := s.selected
		selValue := g.Value(sel.row, sel.col)
		for _, row := range s.cells {
			for _, cl := range row {
				if wrong(cl) {
					continue
				}
				peer := cl.row == sel.row || cl.col == sel.col ||
					(cl.row/3 == sel.row/3 && cl.col/3 == sel.col/3)
				if peer {
					cl.bg.FillColor = s.hlPeer
				}
				if v := g.Value(cl.row, cl.col); selValue != 0 && v == selValue {
					cl.bg.FillColor = s.hlSame
				}
			}
		}
		// If the selected cell itself contains a wrong value, keep it red rather
		// than overriding it with the blue selection color.
		if wrong(sel) {
			sel.bg.FillColor = s.wrongCellBg
			sel.bg.StrokeColor = color.NRGBA{200, 50, 50, 255}
		} else {
			sel.bg.FillColor = s.hlSelected
			sel.bg.StrokeColor = color.NRGBA{0, 114, 206, 255}
		}
		sel.bg.StrokeWidth = 3
	}
	canvas.Refresh(s.grid)
}

func (s *AppState) flashWrong(cl *UICell) {
	cl.bg.FillColor = s.wrongFlash
	cl.bg.StrokeColor = color.NRGBA{200, 50, 50, 255}
	cl.bg.StrokeWidth = 3
	canvas.Refresh(s.grid)
	// Only one flash timer is pending at a time, so rapid mistakes don't stack.
	if s.flashTimer != nil {
		s.flashTimer.Stop()
	}
	// Only refresh if this is still the same game; a new game may have started.
	g := s.game
	s.flashTimer = time.AfterFunc(600*time.Millisecond, func() {
		fyne.Do(func() {
			if s.game == g {
				s.refreshHighlights()
			}
		})
	})
}

func (s *AppState) updatePalette() {
	for v := 1; v <= 9; v++ {
		btn := s.paletteBtns[v]
		if btn == nil {
			continue
		}
		left := 0
		if s.game != nil {
			left = s.game.Remaining(v)
		} else {
			left = size
		}
		btn.SetText(strconv.Itoa(v) + " (" + strconv.Itoa(left) + ")")
		setEnabled(btn, left > 0)
		if s.numberFirst && s.armed == v {
			btn.Importance = widget.HighImportance
		} else {
			btn.Importance = widget.MediumImportance
		}
		btn.Refresh()
	}
}

// updateLBView shows the scores for one difficulty.
func (s *AppState) updateLBView(diff string) {
	arr := s.lb[diff]
	if len(arr) == 0 {
		s.lbView.SetText("Leaderboard (" + diff + "): —")
		return
	}
	out := "Leaderboard (" + diff + "):\n"
	for i, v := range arr {
		out += strconv.Itoa(i+1) + ". " + strconv.Itoa(v.Seconds/60) + "m " + strconv.Itoa(v.Seconds%60) + "s"
		var extras []string
		if v.Hints > 0 {
			extras = append(extras, plural(v.Hints, "hint"))
		}
		if v.Errors > 0 {
			extras = append(extras, plural(v.Errors, "err"))
		}
		if len(extras) > 0 {
			out += " (" + strings.Join(extras, ", ") + ")"
		}
		out += "\n"
	}
	s.lbView.SetText(out)
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

/* ===========================
   main wiring helper
   =========================== */

func BuildAndRun() {
	a := app.New()
	a.SetIcon(resourceIconPng) // sets taskbar / dock icon
	w := a.NewWindow("Sudoku")
	w.SetIcon(resourceIconPng) // sets window title-bar icon

	state := NewAppState(a, w)
	content := state.Build()
	w.SetContent(content)

	c := w.Canvas()
	c.SetOnTypedKey(state.onKey)
	c.AddShortcut(&fyne.ShortcutUndo{}, func(fyne.Shortcut) { state.onUndo() })
	c.AddShortcut(&fyne.ShortcutRedo{}, func(fyne.Shortcut) { state.onRedo() })
	c.AddShortcut(&desktop.CustomShortcut{KeyName: fyne.KeyZ, Modifier: fyne.KeyModifierShortcutDefault | fyne.KeyModifierShift},
		func(fyne.Shortcut) { state.onRedo() })
	if dc, ok := c.(desktop.Canvas); ok {
		dc.SetOnKeyDown(func(ev *fyne.KeyEvent) {
			if isShift(ev.Name) {
				state.shiftHeld = true
			}
		})
		dc.SetOnKeyUp(func(ev *fyne.KeyEvent) {
			if isShift(ev.Name) {
				state.shiftHeld = false
			}
		})
	}

	a.Lifecycle().SetOnStarted(state.onStarted)
	a.Lifecycle().SetOnExitedForeground(state.autoPause)
	a.Lifecycle().SetOnStopped(state.saveGame)

	// Start() calls setTheme("Medium") internally — no need to call it twice.
	state.Start()

	// reasonable default size
	w.Resize(fyne.NewSize(state.cellPx*size+320, state.cellPx*size+320))
	w.ShowAndRun()
}
