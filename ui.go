package main

import (
	"errors"
	"image/color"
	"log"
	"strconv"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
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

	// status, hints, notes
	errorsLabel *widget.Label
	btnHint     *widget.Button
	btnNotes    *widget.Button
	btnNew      *widget.Button
	notesOn     bool
	generating  bool
	flashTimer  *time.Timer // pending end-of-flash refresh; replaced on each wrong entry

	// difficulty & palette
	diff        *widget.Select
	paletteBox  *fyne.Container
	paletteBtns []*widget.Button // [1..9]

	// leaderboard
	lbView LabelLike
	lb     store.Leaderboard

	// theme
	themeSelect *widget.Select

	// rendering constants
	cellPx    float32
	textPt    float32
	notePt    float32
	boardSize fyne.Size

	// colors (re-applied in setTheme)
	bgWhite     color.NRGBA
	hlRowCol    color.NRGBA
	hlSame      color.NRGBA
	hlSelected  color.NRGBA
	wrongFlash  color.NRGBA
	wrongCellBg color.NRGBA // persistent tint for incorrect entries
	wrongColor  color.NRGBA // digit color for incorrect entries
	userColor   color.NRGBA
	givenColor  color.NRGBA
	noteColor   color.NRGBA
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
	}
	s.boardSize = fyne.NewSize(s.cellPx*size, s.cellPx*size)

	// defaults before theme selection
	s.bgWhite = color.NRGBA{255, 255, 255, 255}
	s.hlRowCol = color.NRGBA{220, 230, 245, 255}
	s.hlSame = color.NRGBA{220, 240, 228, 255}
	s.hlSelected = color.NRGBA{0, 114, 206, 80}
	s.wrongFlash = color.NRGBA{230, 90, 90, 150}
	s.wrongCellBg = color.NRGBA{255, 205, 205, 255}
	s.wrongColor = color.NRGBA{176, 30, 30, 255}
	s.userColor = color.NRGBA{25, 25, 25, 255}
	s.givenColor = color.NRGBA{20, 20, 20, 255}
	s.noteColor = color.NRGBA{50, 50, 60, 255}

	return s
}

// Build creates the whole UI tree and returns it.
func (s *AppState) Build() fyne.CanvasObject {
	s.lb = store.Load()

	s.buildBoard()
	top := s.makeTopBar()
	palette := s.makePaletteRow()

	// Dark theme handles the bar background; just pad the containers.
	topBar := container.NewPadded(top)
	paletteBar := container.NewPadded(palette)

	centered := container.NewStack(container.NewCenter(s.boardView), s.pausedLayer)
	boardPad := container.NewPadded(container.NewVBox(layout.NewSpacer(), container.NewCenter(centered), layout.NewSpacer()))

	side := container.NewVBox(s.lbView.(fyne.CanvasObject))

	return container.NewBorder(
		container.NewVBox(topBar, paletteBar),
		side, nil, nil,
		container.NewPadded(boardPad),
	)
}

/* ===========================
   Bars & helpers
   =========================== */

func (s *AppState) makeTopBar() *fyne.Container {
	// difficulty
	s.diff = widget.NewSelect([]string{sudoku.Easy, sudoku.Medium, sudoku.Hard}, nil)
	s.diff.SetSelected(sudoku.Medium)
	s.diff.OnChanged = func(v string) {
		s.updateLBView(v)
	}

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
		widget.NewLabel("Difficulty:"), s.diff,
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

func (s *AppState) makePaletteRow() *fyne.Container {
	s.paletteBox = container.NewHBox()
	for v := 1; v <= 9; v++ {
		num := v
		btn := widget.NewButton(strconv.Itoa(v), func() { s.applyNumber(num) })
		btn.Importance = widget.MediumImportance
		s.paletteBtns[v] = btn
		s.paletteBox.Add(btn)
	}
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
				s.refreshHighlights()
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

	spacer := canvas.NewRectangle(color.NRGBA{0, 0, 0, 0})
	spacer.SetMinSize(s.boardSize)
	s.boardView = container.NewMax(spacer, s.grid, lines)
	s.boardView.Resize(s.boardSize)

	// paused overlay: opaque, so the board cannot be read while the clock is stopped
	shade := canvas.NewRectangle(color.NRGBA{235, 235, 235, 255})
	shade.SetMinSize(s.boardSize)
	overlay := canvas.NewText("PAUSED", color.NRGBA{60, 60, 60, 255})
	overlay.TextSize = 28
	overlay.Alignment = fyne.TextAlignCenter
	s.pausedLayer = container.NewStack(shade, container.NewCenter(overlay))
	s.pausedLayer.Hide()
}

/* ===========================
   Theme switching
   =========================== */

func (s *AppState) setTheme(name string) {
	switch name {
	case "Dark":
		s.app.Settings().SetTheme(theme.DarkTheme())
		s.hlRowCol = color.NRGBA{45, 55, 70, 255}
		s.hlSame = color.NRGBA{48, 70, 55, 255}
		s.hlSelected = color.NRGBA{0, 114, 206, 90}
		s.wrongFlash = color.NRGBA{180, 60, 60, 160}
		s.userColor = color.NRGBA{30, 30, 35, 255}
		s.givenColor = color.NRGBA{10, 10, 10, 255}
		s.noteColor = color.NRGBA{40, 40, 45, 255}
	case "Light":
		s.app.Settings().SetTheme(theme.LightTheme())
		s.hlRowCol = color.NRGBA{230, 242, 255, 255}
		s.hlSame = color.NRGBA{225, 245, 230, 255}
		s.hlSelected = color.NRGBA{0, 114, 206, 70}
		s.wrongFlash = color.NRGBA{255, 120, 120, 160}
		s.userColor = color.NRGBA{0, 0, 0, 255}
		s.givenColor = color.NRGBA{30, 30, 30, 255}
		s.noteColor = color.NRGBA{50, 50, 60, 255}
	default: // Medium
		if nt := NewMediumTheme(); nt != nil {
			s.app.Settings().SetTheme(nt)
		} else {
			s.app.Settings().SetTheme(theme.LightTheme())
		}
		s.hlRowCol = color.NRGBA{220, 230, 245, 255}
		s.hlSame = color.NRGBA{220, 240, 228, 255}
		s.hlSelected = color.NRGBA{0, 114, 206, 80}
		s.wrongFlash = color.NRGBA{230, 90, 90, 150}
		s.userColor = color.NRGBA{25, 25, 25, 255}
		s.givenColor = color.NRGBA{20, 20, 20, 255}
		s.noteColor = color.NRGBA{50, 50, 60, 255}
	}
	// The board is white in every theme, so the wrong-entry tint is light red
	// with a dark red digit everywhere (readable in all three themes).
	s.bgWhite = color.NRGBA{255, 255, 255, 255}
	s.wrongCellBg = color.NRGBA{255, 205, 205, 255}
	s.wrongColor = color.NRGBA{176, 30, 30, 255}

	// Re-apply colors on existing objects
	s.renderBoard()
}

/* ===========================
   Game control
   =========================== */

// Start builds the first game, applies the default theme and starts the clock.
// main.go calls this after creating the window.
func (s *AppState) Start() {
	s.setTheme("Medium")
	s.onNewGame() // generates the first puzzle off the UI thread
	s.startClock()
}

// startGame makes g the current game and resets all per-game UI state.
func (s *AppState) startGame(g *sudoku.Game) {
	s.game = g
	s.selected = nil
	s.pausedLayer.Hide()
	s.btnPause.SetText("Pause")
	s.renderBoard()
	s.updateLBView(g.Difficulty())
}

// onNewGame generates a puzzle off the UI thread (Hard can take a while) and
// swaps it in when ready.
func (s *AppState) onNewGame() {
	if s.generating {
		return
	}
	s.generating = true
	s.btnNew.Disable()
	diff := s.diff.Selected
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("[panic] new game: %v", r)
				fyne.Do(func() {
					s.generating = false
					s.btnNew.Enable()
					// The previous puzzle is still on screen, so say so.
					dialog.ShowError(errors.New("Could not create a new puzzle. The current game is still active; please try again."), s.win)
				})
			}
		}()
		g := sudoku.NewGame(diff)
		fyne.Do(func() {
			s.generating = false
			s.btnNew.Enable()
			s.startGame(g)
		})
	}()
}

// startClock runs a one-second ticker for the life of the app. The model
// decides whether a tick counts (not paused, solved or lost), and all model
// access happens on the UI thread via fyne.Do.
func (s *AppState) startClock() {
	s.ticker = time.NewTicker(time.Second)
	go func(t *time.Ticker) {
		for range t.C {
			fyne.Do(func() {
				if s.game != nil && s.game.Tick() {
					s.timerLabel.SetText(sudoku.FormatClock(s.game.Seconds()))
				}
			})
		}
	}(s.ticker)
}

// applyNumber is called by the number palette or keyboard.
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
		if s.game.Over() {
			dialog.ShowInformation("Game Over",
				"You made "+strconv.Itoa(sudoku.MaxErrors)+" mistakes — game over!\nPress New to start again.", s.win)
		}
	case sudoku.EntryCorrect:
		s.renderBoard()
		if s.game.Solved() {
			s.onSolved()
		}
	}
}

func (s *AppState) clearSelected() {
	if s.game == nil || s.selected == nil {
		return
	}
	if s.game.Clear(s.selected.row, s.selected.col) {
		s.renderBoard()
	}
}

func (s *AppState) toggleNote(v int) {
	if s.game == nil || s.selected == nil {
		return
	}
	if s.game.ToggleNote(s.selected.row, s.selected.col, v) {
		s.renderBoard()
	}
}

func (s *AppState) onSolved() {
	secs, errs, ok := s.game.ClaimResult()
	if !ok {
		return
	}
	store.Add(s.lb, s.game.Difficulty(), store.Score{Seconds: secs, Errors: errs, FinishedAt: time.Now()})
	msg := "Time: " + sudoku.FormatClock(secs) + "\nErrors: " + strconv.Itoa(errs)
	if err := store.Save(s.lb); err != nil {
		log.Printf("%v", err)
		msg += "\n\nWarning: this score could not be saved to disk and will be lost when the app closes."
	}
	// Show the board the score went to, which may differ from the dropdown.
	s.updateLBView(s.game.Difficulty())
	dialog.ShowInformation("Solved!", msg, s.win)
}

func (s *AppState) onPause() {
	if s.game == nil {
		return
	}
	paused := s.game.TogglePause()
	if paused {
		s.pausedLayer.Show()
		s.btnPause.SetText("Resume")
	} else {
		s.pausedLayer.Hide()
		s.btnPause.SetText("Pause")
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
	if h.Logical {
		dialog.ShowInformation("Hint", h.Reason+"\nSuggested value: "+strconv.Itoa(h.Value), s.win)
		return
	}
	dialog.ShowInformation("Hint",
		"Consider row "+strconv.Itoa(h.Row+1)+", col "+strconv.Itoa(h.Col+1)+
			".\nThe correct number here is "+strconv.Itoa(h.Value)+".", s.win)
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
	}
	k := string(ev.Name)
	if len(k) != 1 {
		return
	}
	v, err := strconv.Atoi(k)
	if err != nil || v < 1 || v > 9 {
		return
	}
	if s.notesOn {
		s.toggleNote(v)
	} else {
		s.applyNumber(v)
	}
}

/* ===========================
   Render/utility
   =========================== */

// setText updates a canvas.Text and only refreshes it if something changed.
func setText(t *canvas.Text, text string, col color.Color, style fyne.TextStyle) {
	if t.Text == text && t.Color == col && t.TextStyle == style {
		return
	}
	t.Text, t.Color, t.TextStyle = text, col, style
	t.Refresh()
}

// renderBoard copies the model onto the canvas objects.
func (s *AppState) renderBoard() {
	if s.game == nil {
		return
	}
	g := s.game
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
			case g.IsWrong(r, c):
				setText(cl.txt, text, s.wrongColor, fyne.TextStyle{})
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
				setText(cl.nT[i], note, s.noteColor, fyne.TextStyle{Monospace: true})
			}
		}
	}
	s.refreshHighlights()
	s.updatePalette()
	s.updateStatus()
}

func (s *AppState) updateStatus() {
	s.errorsLabel.SetText("Errors: " + strconv.Itoa(s.game.Errors()) + "/" + strconv.Itoa(sudoku.MaxErrors))
	s.btnHint.SetText("Hint (" + strconv.Itoa(s.game.HintsLeft()) + ")")
	s.timerLabel.SetText(sudoku.FormatClock(s.game.Seconds()))
}

func (s *AppState) refreshHighlights() {
	if s.game == nil {
		return
	}
	g := s.game
	wrong := func(cl *UICell) bool { return g.IsWrong(cl.row, cl.col) }

	for _, row := range s.cells {
		for _, cl := range row {
			// Base: white; persistent red tint for incorrect entries.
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
		for i := 0; i < size; i++ {
			if rc := s.cells[sel.row][i]; !wrong(rc) {
				rc.bg.FillColor = s.hlRowCol
			}
			if cc := s.cells[i][sel.col]; !wrong(cc) {
				cc.bg.FillColor = s.hlRowCol
			}
		}
		for _, row := range s.cells {
			for _, cl := range row {
				if v := g.Value(cl.row, cl.col); v != 0 && selValue != 0 && v == selValue && !wrong(cl) {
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
		if left <= 0 {
			btn.Disable()
		} else {
			btn.Enable()
		}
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
		if v.Errors > 0 {
			out += " (" + strconv.Itoa(v.Errors) + " errs)"
		}
		out += "\n"
	}
	s.lbView.SetText(out)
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

	w.Canvas().SetOnTypedKey(state.onKey)

	// Start() calls setTheme("Medium") internally — no need to call it twice.
	state.Start()

	// reasonable default size
	w.Resize(fyne.NewSize(state.cellPx*size+320, state.cellPx*size+320))
	w.ShowAndRun()
}
