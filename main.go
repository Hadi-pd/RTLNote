// RTLNote — a lightweight tabbed notepad for Windows 11 with full Persian
// (RTL) support, Markdown preview and code highlighting. Built on WebView2.
package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const appVersion = "1.2.0"

func main() {
	files := cliFiles()
	if forwardToRunning(files) {
		return // a running RTLNote window took the files; nothing to do
	}
	addr, err := startServer(files)
	if err != nil {
		log.Println("fatal:", err)
		if runtime.GOOS == "windows" {
			msgBox("RTLNote — startup error", err.Error())
		}
		os.Exit(1)
	}
	if runtime.GOOS == "windows" {
		openWindow(addr) // blocks until the window is closed
		return
	}
	// Development/test build on non-Windows: serve the UI and print the URL.
	fmt.Println("RTLNOTE_URL=" + addr)
	select {}
}

// cliFiles collects file paths given on the command line — Explorer's
// "Open with RTLNote" starts RTLNote.exe with the selected files as args.
func cliFiles() []string {
	var out []string
	for _, a := range os.Args[1:] {
		a = strings.TrimSpace(a)
		a = strings.Trim(a, `"`)
		if a == "" || strings.HasPrefix(a, "-") {
			continue
		}
		if abs, err := filepath.Abs(a); err == nil {
			a = abs
		}
		out = append(out, a)
	}
	return out
}
