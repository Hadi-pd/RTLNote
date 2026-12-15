//go:build windows

package main

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"

	"unicode/utf16"

	"golang.org/x/sys/windows"
)

var (
	modcomdlg32            = windows.NewLazySystemDLL("comdlg32.dll")
	procGetOpenFileNameW   = modcomdlg32.NewProc("GetOpenFileNameW")
	procGetSaveFileNameW   = modcomdlg32.NewProc("GetSaveFileNameW")
	procCommDlgExtendError = modcomdlg32.NewProc("CommDlgExtendedError")
)

const (
	ofnAllowMultiSelect = 0x200
	ofnPathMustExist    = 0x800
	ofnFileMustExist    = 0x1000
	ofnOverwritePrompt  = 0x2
	ofnHideReadOnly     = 0x4
	ofnExplorer         = 0x80000
)

type openfilename struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       uintptr
	lpstrCustomFilter uintptr
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         uintptr
	nMaxFile          uint32
	lpstrFileTitle    uintptr
	nMaxFileTitle     uint32
	lpstrInitialDir   uintptr
	lpstrTitle        uintptr
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       uintptr
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    uintptr
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

func filterString() string {
	codeExts := "*.js;*.ts;*.jsx;*.tsx;*.py;*.go;*.json;*.html;*.htm;*.css;*.scss;*.xml;*.yaml;*.yml;*.toml;*.ini;*.cfg;*.sh;*.bat;*.cmd;*.ps1;*.sql;*.c;*.h;*.cpp;*.hpp;*.java;*.cs;*.rs;*.rb;*.php;*.kt;*.swift;*.lua;*.md;*.markdown"
	parts := []string{
		"All supported files", "*.txt;*.log;*.md;*.markdown;*.csv;" + codeExts,
		"Text files (*.txt;*.log)", "*.txt;*.log",
		"Markdown (*.md;*.markdown)", "*.md;*.markdown",
		"Code files", codeExts,
		"All files (*.*)", "*.*",
	}
	return strings.Join(parts, "\x00") + "\x00"
}

// utf16FromString encodes a string that may contain embedded NUL characters
// (needed for multi-pattern file filters) to a NUL-terminated UTF-16 pointer.
func utf16FromString(s string) *uint16 {
	u := utf16.Encode([]rune(s))
	u = append(u, 0)
	return &u[0]
}

func wasCancelled() bool {
	ret, _, _ := procCommDlgExtendError.Call()
	return ret == 0
}

func openFileDialog() ([]string, error) {
	ofn := openfilename{}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.lpstrFilter = uintptr(unsafe.Pointer(utf16FromString(filterString())))
	ofn.nFilterIndex = 1
	buf := make([]uint16, 32768)
	ofn.lpstrFile = uintptr(unsafe.Pointer(&buf[0]))
	ofn.nMaxFile = uint32(len(buf))
	ofn.flags = ofnAllowMultiSelect | ofnExplorer | ofnFileMustExist | ofnPathMustExist | ofnHideReadOnly
	ofn.lpstrTitle = uintptr(unsafe.Pointer(utf16FromString("Open")))

	ret, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		if wasCancelled() {
			return nil, nil // user cancelled
		}
		return nil, errors.New("could not open the file dialog")
	}

	// EXPLORER format: directory, then NUL-separated names; a single file
	// appears as one NUL-terminated string.
	parts := utf16BytesToString(buf)
	if len(parts) == 0 {
		return nil, nil
	}
	if len(parts) == 1 {
		return []string{parts[0]}, nil
	}
	dir := parts[0]
	out := make([]string, 0, len(parts)-1)
	for _, name := range parts[1:] {
		out = append(out, dir+"\\"+name)
	}
	return out, nil
}

func saveFileDialog(defaultName string) (string, error) {
	if defaultName == "" {
		defaultName = "untitled.txt"
	}
	ofn := openfilename{}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	ofn.lpstrFilter = uintptr(unsafe.Pointer(utf16FromString(filterString())))
	ofn.nFilterIndex = 1
	buf := make([]uint16, 1024)
	copy(buf, utf16.Encode([]rune(defaultName)))
	ofn.lpstrFile = uintptr(unsafe.Pointer(&buf[0]))
	ofn.nMaxFile = uint32(len(buf))
	ofn.flags = ofnOverwritePrompt | ofnHideReadOnly | ofnPathMustExist
	ofn.lpstrDefExt = uintptr(unsafe.Pointer(utf16FromString("txt")))
	ofn.lpstrTitle = uintptr(unsafe.Pointer(utf16FromString("Save as")))

	ret, _, _ := procGetSaveFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ret == 0 {
		if wasCancelled() {
			return "", nil
		}
		return "", errors.New("could not open the save dialog")
	}
	parts := utf16BytesToString(buf)
	if len(parts) == 0 {
		return "", nil
	}
	return parts[0], nil
}

func utf16BytesToString(buf []uint16) []string {
	end := 0
	for end < len(buf) && !(buf[end] == 0 && (end+1 >= len(buf) || buf[end+1] == 0)) {
		end++
	}
	if end >= len(buf) {
		end = len(buf)
	}
	var out []string
	start := 0
	for i := 0; i < end; i++ {
		if buf[i] == 0 {
			out = append(out, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	out = append(out, syscall.UTF16ToString(buf[start:end]))
	return out
}

func msgBox(title, text string) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	p := user32.NewProc("MessageBoxW")
	tp, _ := windows.UTF16PtrFromString(title)
	tx, _ := windows.UTF16PtrFromString(text)
	p.Call(0, uintptr(unsafe.Pointer(tx)), uintptr(unsafe.Pointer(tp)), 0x30)
}
