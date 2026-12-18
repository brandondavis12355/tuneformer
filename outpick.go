package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// errCancelled is returned when the user cancels the folder choice.
var errCancelled = errors.New("No folder chosen, so nothing was exported")

// pickFolder asks for a folder and returns its path, or "" when the user cancels. It is a variable for tests.
var pickFolder = defaultPickFolder

// chooseOutDir returns the folder the export will be saved to, and whether saving replaces an earlier export there.
// With -out it uses that folder; otherwise it asks the user to choose one before anything is read, and only in a
// terminal. The folder is checked but not created or changed: that happens only when the export is saved.
func chooseOutDir(u *UI, o options, now time.Time) (target string, replacing bool, err error) {
	if o.out != "" {
		dir, _, err := checkOutDir(o.out, o.force)
		return dir, o.force, err
	}
	if !u.tty || !stdinIsTerminal() {
		return "", false, errors.New("No output folder: pass -out <folder> (tuneformer only asks for one in a terminal)")
	}
	for {
		picked := pickFolder(o.noGUI)
		logf("folder chosen: %q", picked)
		if picked == "" {
			return "", false, errCancelled
		}
		target, replacing, err := resolveTarget(picked, now)
		if err != nil {
			u.Step(false, err.Error())
			continue
		}
		question := "Save the export to " + u.bold(target) + "?"
		if replacing {
			question = "Replace the earlier tuneformer export in " + u.bold(target) + "?"
		}
		if !confirm(question, !replacing) {
			continue
		}
		dir, _, err := checkOutDir(target, replacing)
		if err != nil {
			u.Step(false, err.Error())
			continue
		}
		u.Step(true, "Output folder: "+dir+" (nothing is saved until you confirm at the end)")
		return dir, replacing, nil
	}
}

// confirmSave lists what is about to be saved and asks Save or Cancel; an empty answer saves.
func confirmSave(u *UI, names []string, target string, replacing bool) bool {
	fmt.Println()
	shown := names
	if len(shown) > 8 {
		shown = shown[:8]
	}
	for _, n := range shown {
		fmt.Printf("    %s %s\n", u.fg(skyBlue, "▪"), n)
	}
	if len(names) > len(shown) {
		fmt.Printf("    %s\n", u.fg(dimGray, fmt.Sprintf("… and %d more", len(names)-len(shown))))
	}
	verb := "Save"
	if replacing {
		verb = "Replace the earlier export with"
	}
	return confirm(fmt.Sprintf("%s these %d files in %s?", verb, len(names), u.bold(target)), true)
}

// resolveTarget decides where inside the chosen folder the export goes: straight into it when it is empty or an
// earlier tuneformer export (replacing is then true for the latter), otherwise into a new timestamped subfolder, so
// an export never mixes with files that are already there.
func resolveTarget(picked string, now time.Time) (target string, replacing bool, err error) {
	dir, err := filepath.Abs(expandHome(picked))
	if err != nil {
		return "", false, err
	}
	entries, err := os.ReadDir(dir)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return dir, false, nil
	case err != nil:
		return "", false, fmt.Errorf("cannot read %s: %w", dir, err)
	case len(entries) == 0:
		return dir, false, nil
	case isEarlierExport(dir, entries):
		return dir, true, nil
	}
	return filepath.Join(dir, "intune-export-"+now.Format("20060102-150405")), false, nil
}

// isEarlierExport is true for a folder tuneformer exported to before (its report is there and nothing else is in
// the way).
func isEarlierExport(dir string, entries []os.DirEntry) bool {
	if _, err := os.Stat(filepath.Join(dir, reportFile)); err != nil {
		return false
	}
	return notOurs(dir, entries) == ""
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// defaultPickFolder opens the macOS folder picker when there is a desktop session, and otherwise asks in the
// terminal.
func defaultPickFolder(noGUI bool) string {
	if !noGUI && canUseFolderDialog() {
		path, ok := macFolderDialog()
		if ok {
			return path // "" when the user pressed Cancel
		}
	}
	return promptFolder()
}

func canUseFolderDialog() bool {
	if runtime.GOOS != "darwin" || os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "" {
		return false
	}
	_, err := exec.LookPath("osascript")
	return err == nil
}

// macFolderDialog shows the standard "choose folder" dialog. ok is false when the dialog could not be shown (the
// caller then asks in the terminal); a cancelled dialog returns "", true.
func macFolderDialog() (path string, ok bool) {
	fmt.Println("  A folder dialog has opened: choose where to save the export.")
	script := `try
	POSIX path of (choose folder with prompt "Choose the folder to save the tuneformer export to" default location (path to documents folder))
on error number -128
	return ""
end try`
	out, err := exec.Command("osascript", "-e", script).Output()
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(out)), true
}

func promptFolder() string {
	return prompt("Folder to save the export to (leave empty to cancel): ")
}

// confirm asks a yes/no question; an empty answer means def.
func confirm(question string, def bool) bool {
	hint := "[y/N]"
	if def {
		hint = "[Y/n]"
	}
	answer := strings.ToLower(prompt(question + " " + hint + " "))
	logf("asked: %s %s -> %q", question, hint, answer)
	if answer == "" {
		return def
	}
	return answer == "y" || answer == "yes"
}
