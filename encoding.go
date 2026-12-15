package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

const maxFileSize = 32 << 20 // 32 MB

// readFileText reads a text file, auto-detecting UTF-8 (with/without BOM),
// UTF-16 LE/BE and legacy ANSI (CP1256 Persian, falling back to CP1252).
// Content is normalized to LF line endings; the original EOL is reported.
func readFileText(path string) (map[string]any, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return nil, errors.New("path is a folder, not a file")
	}
	if st.Size() > maxFileSize {
		return nil, fmt.Errorf("file is too large (max %d MB)", maxFileSize>>20)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	var content string
	enc := "utf8"
	bom := false

	switch {
	case len(data) >= 3 && data[0] == 0xEF && data[1] == 0xBB && data[2] == 0xBF:
		content = string(data[3:])
		bom = true
		if !utf8.ValidString(content) {
			content = decodeCP1256(data[3:], &enc)
		}
	case len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE:
		content = decodeUTF16(data[2:], true)
		enc = "utf16le"
	case len(data) >= 2 && data[0] == 0xFE && data[1] == 0xFF:
		content = decodeUTF16(data[2:], false)
		enc = "utf16be"
	case containsNUL(data):
		// UTF-16 without BOM: guess endianness from NUL positions.
		le := guessUTF16Endian(data)
		content = decodeUTF16(data, le)
		enc = "utf16le"
		if !le {
			enc = "utf16be"
		}
	case utf8.Valid(data):
		content = string(data)
	default:
		content = decodeCP1256(data, &enc)
	}

	if strings.ContainsRune(content, 0) {
		return nil, errors.New("this looks like a binary file and cannot be opened as text")
	}

	eol := "lf"
	crlf := strings.Count(content, "\r\n")
	lf := strings.Count(content, "\n") - crlf
	cr := strings.Count(content, "\r") - crlf
	if crlf > 0 && crlf >= lf && crlf >= cr {
		eol = "crlf"
	} else if cr > 0 {
		eol = "cr"
	}
	content = strings.ReplaceAll(content, "\r\n", "\n")
	content = strings.ReplaceAll(content, "\r", "\n")

	return map[string]any{
		"content":  content,
		"eol":      eol,
		"bom":      bom,
		"encoding": enc,
		"size":     st.Size(),
		"modified": st.ModTime().UnixMilli(),
	}, nil
}

func decodeUTF16(data []byte, little bool) string {
	u := make([]uint16, 0, len(data)/2)
	for i := 0; i+1 < len(data); i += 2 {
		var v uint16
		if little {
			v = uint16(data[i]) | uint16(data[i+1])<<8
		} else {
			v = uint16(data[i])<<8 | uint16(data[i+1])
		}
		u = append(u, v)
	}
	return string(utf16.Decode(u))
}

func guessUTF16Endian(data []byte) bool {
	odd, even := 0, 0
	for i, b := range data {
		if b == 0 {
			if i%2 == 0 {
				even++
			} else {
				odd++
			}
		}
	}
	return even >= odd // NULs in high byte => little endian
}

func containsNUL(data []byte) bool {
	for _, b := range data {
		if b == 0 {
			return true
		}
	}
	return false
}

func decodeCP1256(data []byte, enc *string) string {
	out, _ := charmap.Windows1256.NewDecoder().Bytes(data)
	s := string(out)
	if looksLikeText(s) {
		*enc = "cp1256"
		return s
	}
	out2, _ := charmap.Windows1252.NewDecoder().Bytes(data)
	s2 := string(out2)
	*enc = "cp1252"
	if looksLikeText(s2) {
		return s2
	}
	return s // best effort
}

func looksLikeText(s string) bool {
	if s == "" {
		return false
	}
	bad := 0
	for _, r := range s {
		if r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		if r < 0x20 || r == 0x7F {
			bad++
		}
	}
	return bad*20 < len([]rune(s)) // <5% control characters
}

// writeFileText writes content as UTF-8, restoring the original EOL style
// and BOM if the file had one.
func writeFileText(path, content, eol string, bom bool) error {
	switch eol {
	case "crlf":
		content = strings.ReplaceAll(content, "\n", "\r\n")
	case "cr":
		content = strings.ReplaceAll(content, "\n", "\r")
	}
	if bom {
		content = "\uFEFF" + content
	}
	if dir := filepath.Dir(path); dir != "" {
		os.MkdirAll(dir, 0o755)
	}
	return os.WriteFile(path, []byte(content), 0o644)
}
