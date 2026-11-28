package applog

import (
	"compress/gzip"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// restoreLogOutput undoes log.SetOutput after a test that calls Init.
func restoreLogOutput(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
}

func writeFile(t *testing.T, path, content string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	mtime := time.Now().Add(-age)
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func readGzip(t *testing.T, path string) string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatalf("not a valid gzip file: %v", err)
	}
	defer gr.Close()
	b, err := io.ReadAll(gr)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestInit_WritesToTodaysLogFile(t *testing.T) {
	restoreLogOutput(t)
	dir := t.TempDir()

	f, err := Init(dir)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	log.Print("hello from test")
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	name := "sudoku-" + time.Now().Format("2006-01-02") + ".log"
	b, err := os.ReadFile(filepath.Join(dir, "logs", name))
	if err != nil {
		t.Fatalf("expected today's log file: %v", err)
	}
	if !strings.Contains(string(b), "hello from test") {
		t.Fatalf("log file does not contain the message:\n%s", b)
	}
}

func TestInit_AppendsAcrossRuns(t *testing.T) {
	restoreLogOutput(t)
	dir := t.TempDir()

	for _, msg := range []string{"first run", "second run"} {
		f, err := Init(dir)
		if err != nil {
			t.Fatal(err)
		}
		log.Print(msg)
		f.Close()
	}
	name := "sudoku-" + time.Now().Format("2006-01-02") + ".log"
	b, err := os.ReadFile(filepath.Join(dir, "logs", name))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "first run") || !strings.Contains(string(b), "second run") {
		t.Fatalf("second run should append, not overwrite:\n%s", b)
	}
}

func TestMaintainLogs_CompressesOldAndDeletesAncient(t *testing.T) {
	dir := t.TempDir()
	const day = 24 * time.Hour

	writeFile(t, filepath.Join(dir, "recent.log"), "fresh", time.Hour)
	writeFile(t, filepath.Join(dir, "old.log"), "ten days of logs", 10*day)
	writeFile(t, filepath.Join(dir, "ancient.log"), "obsolete", 400*day)
	writeFile(t, filepath.Join(dir, "notes.txt"), "not a log", 10*day)

	if err := maintainLogs(dir, 7*day, 365*day); err != nil {
		t.Fatalf("maintainLogs: %v", err)
	}

	if _, err := os.Stat(filepath.Join(dir, "recent.log")); err != nil {
		t.Error("recent log should be left alone")
	}
	if _, err := os.Stat(filepath.Join(dir, "old.log")); !os.IsNotExist(err) {
		t.Error("old log should be replaced by its archive")
	}
	if got := readGzip(t, filepath.Join(dir, "old.log.gz")); got != "ten days of logs" {
		t.Errorf("archive content = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "ancient.log")); !os.IsNotExist(err) {
		t.Error("log older than the retention limit should be deleted")
	}
	if _, err := os.Stat(filepath.Join(dir, "notes.txt")); err != nil {
		t.Error("non-log files older than compression age should not be compressed")
	}
}

func TestMaintainLogs_MissingDirectoryIsAnError(t *testing.T) {
	if err := maintainLogs(filepath.Join(t.TempDir(), "absent"), time.Hour, time.Hour); err == nil {
		t.Fatal("expected an error for a missing directory")
	}
}

func TestGzipFile_RoundTrip(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "day.log")
	content := strings.Repeat("line of log output\n", 500)
	if err := os.WriteFile(src, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := gzipFile(src); err != nil {
		t.Fatalf("gzipFile: %v", err)
	}
	if got := readGzip(t, src+".gz"); got != content {
		t.Fatal("decompressed archive does not match the original")
	}
}

func TestGzipFile_MissingSourceLeavesNoArchive(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "missing.log")
	if err := gzipFile(src); err == nil {
		t.Fatal("expected an error for a missing source")
	}
	if _, err := os.Stat(src + ".gz"); !os.IsNotExist(err) {
		t.Fatal("no archive should be created for a missing source")
	}
}
