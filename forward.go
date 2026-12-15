package main

import (
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"runtime"
	"time"
)

// fwdPort is a fixed loopback port used to detect an already-running
// RTLNote window and hand newly opened files over to it, so "Open with"
// never piles up several windows.
const fwdPort = "41713"

func fwdPortForOS() string {
	if runtime.GOOS == "windows" {
		return fwdPort
	}
	// Development builds: forwarding runs only when explicitly enabled.
	return os.Getenv("RTLNOTE_FWD_PORT")
}

// forwardToRunning delivers paths to a running instance; it returns true
// when the files were delivered and this process can exit.
func forwardToRunning(paths []string) bool {
	port := fwdPortForOS()
	if port == "" || len(paths) == 0 {
		return false
	}
	body, _ := json.Marshal(map[string]any{"paths": paths})
	client := &http.Client{Timeout: 700 * time.Millisecond}
	resp, err := client.Post("http://127.0.0.1:"+port+"/forward", "application/json", bytes.NewReader(body))
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// startForwardListener listens on the fixed port in the primary instance;
// when a second process delivers files, apply() opens them in the window.
func startForwardListener(apply func([]string)) {
	port := fwdPortForOS()
	if port == "" {
		return
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		// Another primary instance is likely bound already — the new
		// process just opens as a second window in that rare case.
		log.Println("forward listener:", err)
		return
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/forward", func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var req struct {
			Paths []string `json:"paths"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil || len(req.Paths) == 0 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		apply(req.Paths)
		w.WriteHeader(http.StatusOK)
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go srv.Serve(ln)
}
