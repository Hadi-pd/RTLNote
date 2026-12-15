//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

// setDPIAware enables per-monitor DPI awareness so the UI is crisp on
// high-DPI displays.
func setDPIAware() {
	shcore := windows.NewLazySystemDLL("shcore.dll")
	shcore.NewProc("SetProcessDpiAwareness").Call(2) // PROCESS_PER_MONITOR_DPI_AWARE
}

func openWindow(url string) {
	setDPIAware()

	// Keep the WebView2 user-data folder under LOCALAPPDATA so the app works
	// even when the exe is in a read-only location.
	udf := filepath.Join(dataDir(), "WebView2")
	os.MkdirAll(udf, 0o755)

	w := webview.NewWithOptions(webview.WebViewOptions{
		Debug:     false,
		DataPath:  udf,
		AutoFocus: true,
		WindowOptions: webview.WindowOptions{
			Title:  "RTLNote",
			Width:  1150,
			Height: 780,
			Center: true,
			IconId: 1,
		},
	})
	if w == nil {
		msgBox("RTLNote",
			"Microsoft Edge WebView2 runtime was not found.\n\n"+
				"RTLNote needs WebView2, which is preinstalled on Windows 11.\n"+
				"If it was removed, install \"Evergreen WebView2 Runtime\" from Microsoft.")
		os.Exit(1)
	}
	w.SetTitle("RTLNote")

	// Files handed over by a second process are opened here; Eval must run
	// on the UI thread, hence Dispatch.
	dispatchOpen = func(paths []string) {
		args, _ := json.Marshal(paths)
		w.Dispatch(func() {
			w.Eval("openPaths(" + string(args) + ")")
		})
	}

	w.Navigate(url)
	w.Run()
	os.Exit(0)
}
