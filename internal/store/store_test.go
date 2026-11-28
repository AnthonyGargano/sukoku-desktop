package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// useDirs points the store at temporary directories for the duration of the test.
// userDir is the per-user config dir; exeDirPath is where the executable lives.
func useDirs(t *testing.T) (userDir, exeDirPath string) {
	t.Helper()
	userDir = t.TempDir()
	exeDirPath = t.TempDir()

	origCfg, origExe := userConfigDir, executablePath
	userConfigDir = func() (string, error) { return userDir, nil }
	executablePath = func() (string, error) { return filepath.Join(exeDirPath, "Sudoku.exe"), nil }
	t.Cleanup(func() {
		userConfigDir, executablePath = origCfg, origExe
	})
	return userDir, exeDirPath
}

func TestDataDir_CreatesSudokuFolderUnderUserConfig(t *testing.T) {
	userDir, _ := useDirs(t)
	want := filepath.Join(userDir, "Sudoku")
	if got := DataDir(); got != want {
		t.Fatalf("DataDir = %q, want %q", got, want)
	}
	if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
		t.Fatalf("DataDir should create %q: %v", want, err)
	}
}

func TestDataDir_FallsBackToExeDirWhenNoUserConfig(t *testing.T) {
	_, exeDirPath := useDirs(t)
	userConfigDir = func() (string, error) { return "", os.ErrNotExist }
	if got := DataDir(); got != exeDirPath {
		t.Fatalf("DataDir = %q, want exe dir %q", got, exeDirPath)
	}
}

func TestLoad_EmptyWhenNoFile(t *testing.T) {
	useDirs(t)
	lb := Load()
	for _, d := range Difficulties {
		if lb[d] == nil || len(lb[d]) != 0 {
			t.Fatalf("%s should be an empty, non-nil slice", d)
		}
	}
}

func TestLoad_NullJSONDoesNotPanic(t *testing.T) {
	useDirs(t)
	if err := os.WriteFile(Path(), []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	lb := Load() // used to panic: assignment to a nil map
	for _, d := range Difficulties {
		if lb[d] == nil {
			t.Fatalf("%s should be present after loading null", d)
		}
	}
}

func TestLoad_CorruptJSONIsEmpty(t *testing.T) {
	useDirs(t)
	if err := os.WriteFile(Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	lb := Load()
	if len(lb["Easy"]) != 0 || len(lb["Medium"]) != 0 || len(lb["Hard"]) != 0 {
		t.Fatal("corrupt file should load as an empty leaderboard")
	}
}

func TestLoad_FillsMissingDifficulties(t *testing.T) {
	useDirs(t)
	if err := os.WriteFile(Path(), []byte(`{"Hard":[{"seconds":90,"errors":1}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	lb := Load()
	if len(lb["Hard"]) != 1 || lb["Hard"][0].Seconds != 90 {
		t.Fatalf("Hard scores not loaded: %+v", lb["Hard"])
	}
	for _, d := range []string{"Easy", "Medium"} {
		if lb[d] == nil {
			t.Errorf("%s should be a non-nil slice", d)
		}
	}
}

func TestLoad_FallsBackToLegacyLocation(t *testing.T) {
	_, exeDirPath := useDirs(t)
	legacy := Leaderboard{"Easy": {{Seconds: 42, Errors: 0}}}
	b, _ := json.Marshal(legacy)
	if err := os.WriteFile(filepath.Join(exeDirPath, "sudoku_scores.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	lb := Load()
	if len(lb["Easy"]) != 1 || lb["Easy"][0].Seconds != 42 {
		t.Fatalf("legacy scores not read: %+v", lb["Easy"])
	}
}

func TestSave_RoundTrip(t *testing.T) {
	useDirs(t)
	lb := Load()
	stamp := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	Add(lb, "Medium", Score{Seconds: 120, Errors: 2, FinishedAt: stamp})
	if err := Save(lb); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got := Load()
	if len(got["Medium"]) != 1 {
		t.Fatalf("Medium has %d scores after reload, want 1", len(got["Medium"]))
	}
	s := got["Medium"][0]
	if s.Seconds != 120 || s.Errors != 2 || !s.FinishedAt.Equal(stamp) {
		t.Fatalf("reloaded score = %+v", s)
	}
}

func TestSave_LeavesNoTempFiles(t *testing.T) {
	useDirs(t)
	lb := Load()
	Add(lb, "Easy", Score{Seconds: 10})
	if err := Save(lb); err != nil {
		t.Fatal(err)
	}
	if err := Save(lb); err != nil { // overwrite an existing file
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Dir(Path()))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "sudoku_scores.json" {
			t.Errorf("unexpected file left behind: %s", e.Name())
		}
	}
}

func TestAdd_SortsAndTrims(t *testing.T) {
	lb := Leaderboard{}
	times := []int{50, 10, 40, 30, 20, 60, 5}
	for _, sec := range times {
		Add(lb, "Easy", Score{Seconds: sec})
	}
	got := lb["Easy"]
	if len(got) != MaxScores {
		t.Fatalf("kept %d scores, want %d", len(got), MaxScores)
	}
	want := []int{5, 10, 20, 30, 40}
	for i := range want {
		if got[i].Seconds != want[i] {
			t.Fatalf("scores = %v, want %v", seconds(got), want)
		}
	}
}

func TestAdd_TieBreaksByErrors(t *testing.T) {
	lb := Leaderboard{}
	Add(lb, "Hard", Score{Seconds: 100, Errors: 3})
	Add(lb, "Hard", Score{Seconds: 100, Errors: 0})
	if lb["Hard"][0].Errors != 0 {
		t.Fatalf("with equal time, fewer errors should rank first: %+v", lb["Hard"])
	}
}

func TestAdd_DoesNotAliasCallerSlice(t *testing.T) {
	lb := Leaderboard{}
	for i := 1; i <= MaxScores; i++ {
		Add(lb, "Easy", Score{Seconds: i * 10})
	}
	snapshot := lb["Easy"]
	before := seconds(snapshot)

	Add(lb, "Easy", Score{Seconds: 1}) // pushes the slowest out

	if got := seconds(snapshot); !equalInts(got, before) {
		t.Fatalf("Add mutated a previously returned slice: %v -> %v", before, got)
	}
}

func TestAdd_KeepsDifficultiesSeparate(t *testing.T) {
	lb := Leaderboard{}
	Add(lb, "Easy", Score{Seconds: 1})
	Add(lb, "Hard", Score{Seconds: 2})
	if len(lb["Easy"]) != 1 || len(lb["Hard"]) != 1 || len(lb["Medium"]) != 0 {
		t.Fatalf("scores leaked between difficulties: %+v", lb)
	}
}

func TestLoad_CapsScoresAndDropsUnknownDifficulties(t *testing.T) {
	useDirs(t)
	big := Leaderboard{"Easy": {}, "Expert": {{Seconds: 1}}}
	for i := 0; i < 50; i++ {
		big["Easy"] = append(big["Easy"], Score{Seconds: i})
	}
	b, _ := json.Marshal(big)
	if err := os.WriteFile(Path(), b, 0o600); err != nil {
		t.Fatal(err)
	}

	lb := Load()
	if len(lb["Easy"]) != MaxScores {
		t.Fatalf("Easy has %d scores, want at most %d", len(lb["Easy"]), MaxScores)
	}
	if _, ok := lb["Expert"]; ok {
		t.Fatal("unknown difficulty should be dropped")
	}
	if len(lb) != len(Difficulties) {
		t.Fatalf("leaderboard has %d keys, want %d", len(lb), len(Difficulties))
	}
}

func TestLoad_RejectsOversizedFile(t *testing.T) {
	useDirs(t)
	huge := make([]byte, maxFileBytes+10)
	for i := range huge {
		huge[i] = ' '
	}
	if err := os.WriteFile(Path(), huge, 0o600); err != nil {
		t.Fatal(err)
	}
	lb := Load()
	if len(lb["Easy"]) != 0 {
		t.Fatal("oversized file should be ignored")
	}
}

func seconds(s []Score) []int {
	out := make([]int, len(s))
	for i, v := range s {
		out[i] = v.Seconds
	}
	return out
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
