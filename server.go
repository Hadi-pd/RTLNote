package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed ui
var uiFS embed.FS

var (
	storeMu     sync.Mutex // guards session/recent files and pendingOpen
	quitCh      chan struct{}
	srv         *http.Server
	openFn      func() ([]string, error)
	saveFn      func(string) (string, error)
	maxStored   = 24 << 20 // 24 MB cap for session persistence
	pendingOpen []string   // files to open on startup (command line)
	// dispatchOpen is the platform hook that pushes handed-over files into
	// the running window (webview Eval); nil until the window exists.
	dispatchOpen func([]string)
)

func dataDir() string {
	if runtime.GOOS == "windows" {
		return migrateDir(filepath.Join(os.Getenv("LOCALAPPDATA"), "RTLNote"))
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		base = filepath.Join(os.Getenv("HOME"), ".config")
	}
	return migrateDir(filepath.Join(base, "RTLNote"))
}

// migrateDir moves the pre-rename "ParsNote" folder (session, recent list,
// WebView2 data) to the new name on first run after the rename, so users
// keep their session and settings.
func migrateDir(newPath string) string {
	if _, err := os.Stat(newPath); err == nil {
		return newPath
	}
	oldPath := filepath.Join(filepath.Dir(newPath), "ParsNote")
	if _, err := os.Stat(oldPath); err != nil {
		return newPath
	}
	if err := os.Rename(oldPath, newPath); err != nil {
		log.Println("migrate config dir:", err)
	} else {
		log.Println("migrated config dir:", oldPath, "->", newPath)
	}
	return newPath
}

func initDataDir() {
	if err := os.MkdirAll(dataDir(), 0o755); err != nil {
		log.Println("data dir:", err)
	}
}

func startServer(openFiles []string) (string, error) {
	initDataDir()
	initLogFile()
	quitCh = make(chan struct{})
	openFn = openFileDialog
	saveFn = saveFileDialog
	storeMu.Lock()
	pendingOpen = append([]string{}, openFiles...)
	if p := strings.TrimSpace(os.Getenv("RTLNOTE_TEST_OPEN")); p != "" {
		pendingOpen = append(pendingOpen, p)
	}
	storeMu.Unlock()

	sub, err := fs.Sub(uiFS, "ui")
	if err != nil {
		return "", err
	}

	mux := http.NewServeMux()
	mux.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.FS(sub))))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := fs.ReadFile(sub, "index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	mux.HandleFunc("/api/info", handleInfo)
	mux.HandleFunc("/api/read", handleRead)
	mux.HandleFunc("/api/write", handleWrite)
	mux.HandleFunc("/api/open-dialog", handleOpenDialog)
	mux.HandleFunc("/api/save-dialog", handleSaveDialog)
	mux.HandleFunc("/api/recent", handleRecent)
	mux.HandleFunc("/api/session", handleSession)
	mux.HandleFunc("/api/quit", handleQuit)
	mux.HandleFunc("/api/integrate", handleIntegrate)

	// Receive files handed over by a second RTLNote process ("Open with"
	// while a window already runs). If the window is not up yet, the files
	// queue in pendingOpen and the UI opens them at boot.
	startForwardListener(func(paths []string) {
		if dispatchOpen != nil {
			dispatchOpen(paths)
			return
		}
		storeMu.Lock()
		pendingOpen = append(pendingOpen, paths...)
		storeMu.Unlock()
	})

	// Bind to loopback only — the UI is local.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second, MaxHeaderBytes: 1 << 20}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Println("http:", err)
		}
	}()
	return fmt.Sprintf("http://127.0.0.1:%d", ln.Addr().(*net.TCPAddr).Port), nil
}

func initLogFile() {
	f, err := os.OpenFile(filepath.Join(dataDir(), "log.txt"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(f, os.Stderr))
}

func readBody(w http.ResponseWriter, r *http.Request, v any) bool {
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<20))
	if err := dec.Decode(v); err != nil {
		writeErr(w, "invalid request body")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, msg string) {
	writeJSON(w, map[string]any{"ok": false, "error": msg})
}

func handleInfo(w http.ResponseWriter, r *http.Request) {
	storeMu.Lock()
	op := pendingOpen
	storeMu.Unlock()
	writeJSON(w, map[string]any{
		"ok":        true,
		"app":       "RTLNote",
		"version":   appVersion,
		"platform":  runtime.GOOS,
		"openPaths": op,
	})
}

func handleIntegrate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"`
	}
	if !readBody(w, r, &req) {
		return
	}
	var err error
	switch req.Action {
	case "add":
		err = integrateAdd()
	case "remove":
		err = integrateRemove()
	default:
		writeErr(w, "unknown action")
		return
	}
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true})
}

func handleRead(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !readBody(w, r, &req) || strings.TrimSpace(req.Path) == "" {
		writeErr(w, "missing path")
		return
	}
	res, err := readFileText(req.Path)
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	res["ok"] = true
	writeJSON(w, res)
	addRecent(req.Path)
}

func handleWrite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		EOL     string `json:"eol"`
		BOM     bool   `json:"bom"`
	}
	if !readBody(w, r, &req) || strings.TrimSpace(req.Path) == "" {
		writeErr(w, "missing path")
		return
	}
	if err := writeFileText(req.Path, req.Content, req.EOL, req.BOM); err != nil {
		writeErr(w, err.Error())
		return
	}
	addRecent(req.Path)
	writeJSON(w, map[string]any{"ok": true})
}

func handleOpenDialog(w http.ResponseWriter, r *http.Request) {
	paths, err := openFn()
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "paths": paths})
}

func handleSaveDialog(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	readBody(w, r, &req)
	path, err := saveFn(req.Name)
	if err != nil {
		writeErr(w, err.Error())
		return
	}
	writeJSON(w, map[string]any{"ok": true, "path": path})
}

func handleRecent(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req struct {
			Add   string `json:"add"`
			Clear bool   `json:"clear"`
		}
		readBody(w, r, &req)
		if req.Clear {
			clearRecent()
		} else if req.Add != "" {
			addRecent(req.Add)
		}
	}
	writeJSON(w, map[string]any{"ok": true, "items": listRecent()})
}

func handleSession(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		r.Body.Close()
		storeSession(body)
		writeJSON(w, map[string]any{"ok": true})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "session": loadSession()})
}

func handleQuit(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true})
	go func() {
		time.Sleep(300 * time.Millisecond)
		close(quitCh)
		srv.Close()
		os.Exit(0)
	}()
}

// ---------- session / recent persistence ----------

func loadSession() json.RawMessage {
	storeMu.Lock()
	defer storeMu.Unlock()
	b, err := os.ReadFile(filepath.Join(dataDir(), "session.json"))
	if err != nil || len(b) == 0 {
		return nil
	}
	return json.RawMessage(b)
}

func storeSession(body []byte) {
	storeMu.Lock()
	defer storeMu.Unlock()
	if len(body) > maxStored {
		// Keep metadata only; contents are dropped to avoid unbounded growth.
		var s map[string]any
		if json.Unmarshal(body, &s) == nil {
			if tabs, ok := s["tabs"].([]any); ok {
				for _, t := range tabs {
					if m, ok := t.(map[string]any); ok {
						delete(m, "content")
					}
				}
			}
			if b2, err := json.Marshal(s); err == nil {
				body = b2
			}
		}
	}
	tmp := filepath.Join(dataDir(), "session.json.tmp")
	if os.WriteFile(tmp, body, 0o644) == nil {
		os.Rename(tmp, filepath.Join(dataDir(), "session.json"))
	}
}

func recentPath() string { return filepath.Join(dataDir(), "recent.json") }

func listRecent() []string {
	storeMu.Lock()
	defer storeMu.Unlock()
	b, err := os.ReadFile(recentPath())
	if err != nil {
		return []string{}
	}
	var items []string
	if json.Unmarshal(b, &items) != nil {
		return []string{}
	}
	return items
}

func addRecent(path string) {
	storeMu.Lock()
	defer storeMu.Unlock()
	b, _ := os.ReadFile(recentPath())
	var items []string
	json.Unmarshal(b, &items)
	out := []string{path}
	for _, it := range items {
		if !strings.EqualFold(it, path) {
			out = append(out, it)
		}
	}
	if len(out) > 15 {
		out = out[:15]
	}
	if b2, err := json.Marshal(out); err == nil {
		os.WriteFile(recentPath(), b2, 0o644)
	}
}

func clearRecent() {
	storeMu.Lock()
	defer storeMu.Unlock()
	os.Remove(recentPath())
}
