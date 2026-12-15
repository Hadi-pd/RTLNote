//go:build !windows

package main

import (
	"log"
	"os"
)

// On non-Windows (development/test builds) there is no native window; the
// server keeps running so the UI can be tested with a normal browser.
func openWindow(url string) {
	select {}
}

// Dev builds log the hand-off instead of pushing into a window; the files
// also queue in pendingOpen and appear in /api/info.
func init() {
	dispatchOpen = func(paths []string) {
		log.Println("forwarded files (dev):", paths)
	}
}

func msgBox(title, text string) {
	os.Stderr.WriteString(title + ": " + text + "\n")
}

// Test hooks so the full open/save flow can be exercised in a browser on
// non-Windows development builds.
func openFileDialog() ([]string, error) {
	if p := os.Getenv("RTLNOTE_TEST_OPEN"); p != "" {
		return []string{p}, nil
	}
	return nil, errNoDialog()
}

func saveFileDialog(defaultName string) (string, error) {
	if dir := os.Getenv("RTLNOTE_TEST_SAVE_DIR"); dir != "" {
		name := defaultName
		if name == "" {
			name = "untitled.txt"
		}
		os.MkdirAll(dir, 0o755)
		return dir + "/" + name, nil
	}
	return "", errNoDialog()
}

func errNoDialog() error {
	return errDialog{}
}

type errDialog struct{}

func (errDialog) Error() string {
	return "Native file dialogs require the Windows build. " +
		"Set RTLNOTE_TEST_OPEN / RTLNOTE_TEST_SAVE_DIR in development builds."
}
