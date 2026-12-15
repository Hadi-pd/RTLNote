package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Explorer integration registers RTLNote for the *current user only* (HKCU),
// so no administrator rights are needed. Two things are written:
//  1. a ProgID "RTLNote.Document" with open command + icon, which also
//     lands RTLNote in the "Open with" list of .md/.markdown/.txt files;
//  2. a direct "Open with RTLNote" verb on those extensions.
//
// Re-running the command after moving the exe refreshes the stored path.

const (
	progID     = "RTLNote.Document"
	progIDDesc = "RTLNote Document"
	ctxVerb    = "RTLNote.Open"
	ctxLabel   = "Open with RTLNote"
)

var ctxExts = []string{".md", ".markdown", ".txt"}

func windowsOnly() error {
	if runtime.GOOS != "windows" {
		return fmt.Errorf("Explorer integration works only on Windows")
	}
	return nil
}

func integrateAdd() error {
	if err := windowsOnly(); err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe = filepath.Clean(exe)
	cmdVal := `"` + exe + `" "%1"`
	iconVal := `"` + exe + `",0`
	steps := [][]string{
		{`HKCU\Software\Classes\` + progID, "/ve", "/d", progIDDesc, "/f"},
		{`HKCU\Software\Classes\` + progID + `\DefaultIcon`, "/ve", "/d", iconVal, "/f"},
		{`HKCU\Software\Classes\` + progID + `\shell\open\command`, "/ve", "/d", cmdVal, "/f"},
	}
	for _, ext := range ctxExts {
		base := `HKCU\Software\Classes\` + ext
		steps = append(steps,
			[]string{base + `\OpenWithProgids`, "/v", progID, "/t", "REG_SZ", "/d", "", "/f"},
			[]string{base + `\shell\` + ctxVerb, "/ve", "/d", ctxLabel, "/f"},
			[]string{base + `\shell\` + ctxVerb + `\command`, "/ve", "/d", cmdVal, "/f"},
		)
	}
	for _, s := range steps {
		if err := runReg("add", s...); err != nil {
			return err
		}
	}
	return nil
}

func integrateRemove() error {
	if err := windowsOnly(); err != nil {
		return err
	}
	// Best-effort: remove everything we may have written.
	runReg("delete", `HKCU\Software\Classes\`+progID, "/f")
	for _, ext := range ctxExts {
		base := `HKCU\Software\Classes\` + ext
		runReg("delete", base+`\shell\`+ctxVerb, "/f")
		runReg("delete", base+`\OpenWithProgids", "/v", progID, "/f")
	}
	return nil
}
