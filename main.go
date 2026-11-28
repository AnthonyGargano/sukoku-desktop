package main

import (
	"fmt"
	"log"
	"os"
	"runtime/debug"

	"sudoku/internal/applog"
	"sudoku/internal/store"
)

func main() {
	logFile, err := applog.Init(store.DataDir())
	if err != nil {
		fmt.Println("logging init error:", err)
	}

	code := run()

	// Close explicitly: os.Exit skips deferred calls, so the log would not be closed.
	if logFile != nil {
		_ = logFile.Close()
	}
	os.Exit(code)
}

// run starts the app and turns a panic into exit code 1, after logging it.
func run() (code int) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[panic] main: %v\n%s", r, debug.Stack())
			code = 1
		}
	}()

	BuildAndRun()
	return 0
}
