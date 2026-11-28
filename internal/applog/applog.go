// Package applog sets up the daily log file and its retention policy.
package applog

import (
	"compress/gzip"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"time"
)

const (
	compressAfter = 7 * 24 * time.Hour
	deleteAfter   = 365 * 24 * time.Hour
)

// Init directs the standard logger to today's file in <dir>/logs and starts
// a daily retention sweep. The caller closes the returned file.
func Init(dir string) (*os.File, error) {
	logDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		return nil, fmt.Errorf("make log dir: %w", err)
	}
	logPath := filepath.Join(logDir, fmt.Sprintf("sudoku-%s.log", time.Now().Format("2006-01-02")))
	// Logs can contain stack traces and file paths, so keep them owner-only.
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open log file: %w", err)
	}
	log.SetOutput(f)
	log.SetFlags(log.LstdFlags | log.Lmicroseconds | log.Lshortfile)

	go func() {
		_ = maintainLogs(logDir, compressAfter, deleteAfter)
		t := time.NewTicker(24 * time.Hour)
		defer t.Stop()
		for range t.C {
			_ = maintainLogs(logDir, compressAfter, deleteAfter)
		}
	}()
	return f, nil
}

// maintainLogs gzips .log files older than compressAfter and deletes any
// file older than deleteAfter.
func maintainLogs(dir string, compressAfter, deleteAfter time.Duration) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		age := now.Sub(info.ModTime())
		if age > deleteAfter {
			_ = os.Remove(p)
			continue
		}
		if filepath.Ext(p) == ".log" && age > compressAfter {
			if err := gzipFile(p); err == nil {
				_ = os.Remove(p)
			}
		}
	}
	return nil
}

// gzipFile writes path+".gz". On any failure the partial archive is removed
// so the original is never deleted on the strength of a broken copy.
func gzipFile(path string) (err error) {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	// Archives hold the same content as the logs, so they are owner-only too.
	out, err := os.OpenFile(path+".gz", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(path + ".gz")
		}
	}()
	gw, err := gzip.NewWriterLevel(out, gzip.BestCompression)
	if err != nil {
		out.Close()
		return err
	}
	gw.Name = filepath.Base(path)
	if _, err = io.Copy(gw, in); err != nil {
		gw.Close()
		out.Close()
		return err
	}
	if err = gw.Close(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
