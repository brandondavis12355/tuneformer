package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Troubleshooting log: every run writes logs/tuneformer-YYYYMMDD-HHMMSS.log next to the tuneformer binary (or, if
// that folder can't be written, in the user's cache folder). It records the steps, every MS Graph request (method,
// path, status, time, retries), each terraform command (arguments, exit code, time, errors) and the user's menu and
// folder choices. It never records the client secret, the access token, query strings or Intune values; terraform's
// full output only goes to the output folder with -debug.

const keepLogs = 20 // older logs are deleted

var (
	runLog  = log.New(discard{}, "", 0)
	logPath string
	ansiRe  = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
)

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// openLog starts this run's log and returns its path ("" if no folder could be written).
func openLog(now time.Time) string {
	name := "tuneformer-" + now.Format("20060102-150405") + ".log"
	for _, dir := range logDirs() {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			continue
		}
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			continue
		}
		runLog = log.New(f, "", log.Ldate|log.Ltime|log.Lmicroseconds)
		logPath = f.Name()
		pruneLogs(dir)
		return logPath
	}
	return ""
}

// logDirs lists where logs may go: logs/ next to the binary first, then the user's cache folder.
func logDirs() []string {
	var dirs []string
	if exe, err := os.Executable(); err == nil {
		if real, err := filepath.EvalSymlinks(exe); err == nil {
			exe = real
		}
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), "logs"))
	}
	if cache, err := os.UserCacheDir(); err == nil {
		dirs = append(dirs, filepath.Join(cache, "tuneformer", "logs"))
	}
	return dirs
}

// pruneLogs keeps the newest keepLogs logs in dir.
func pruneLogs(dir string) {
	matches, _ := filepath.Glob(filepath.Join(dir, "tuneformer-*.log"))
	sort.Strings(matches) // the timestamp in the name sorts by age
	for len(matches) > keepLogs {
		_ = os.Remove(matches[0])
		matches = matches[1:]
	}
}

// logf writes one line to the run's log, without terminal colours.
func logf(format string, args ...any) {
	runLog.Print(ansiRe.ReplaceAllString(fmt.Sprintf(format, args...), ""))
}

// logStart records what this run is.
func logStart(args []string) {
	logf("tuneformer %s on %s/%s, Go %s", version, runtime.GOOS, runtime.GOARCH, runtime.Version())
	logf("arguments: %s", strings.Join(args, " "))
}

// logPathOnly drops a URL's query string, which can carry access signatures or filters with names in them.
func logPathOnly(rawURL string) string {
	if i := strings.IndexByte(rawURL, '?'); i >= 0 {
		return rawURL[:i] + "?…"
	}
	return rawURL
}
