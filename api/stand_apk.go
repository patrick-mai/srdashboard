package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Stand-App download. Static files are embedded at compile time, so the APK is
// not embedded. The handler reads the newest of:
//   - android/app/build/outputs/apk/debug/app-debug.apk under the working
//     directory, the executable directory, or up to three parents (so a binary
//     started from dist/ still sees a repo build)
//   - stand.apk beside the executable or in those same directories
//
// Run srdashboard from the repo after assembleDebug, or copy the APK to
// stand.apk next to the executable.

const standAPKRel = "android/app/build/outputs/apk/debug/app-debug.apk"

const standAPKMissing = "Stand-App (Beta) nicht gefunden. Erwartet wird android/app/build/outputs/apk/debug/app-debug.apk oder stand.apk neben dem Programm.\n"

var standAPKCandidates = defaultStandAPKCandidates

// ServeStandAPK sends the debug stand APK as stand.apk.
func ServeStandAPK(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path := newestStandAPK(standAPKCandidates())
	if path == "" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, standAPKMissing)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, standAPKMissing)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, standAPKMissing)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.android.package-archive")
	w.Header().Set("Content-Disposition", `attachment; filename="stand.apk"`)
	http.ServeContent(w, r, "stand.apk", info.ModTime(), f)
}

func defaultStandAPKCandidates() []string {
	var roots []string
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		roots = append(roots, cwd)
	}
	exeDir := ""
	if exe, err := os.Executable(); err == nil {
		exeDir = filepath.Dir(exe)
		roots = append(roots, exeDir)
	}
	seen := map[string]struct{}{}
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if _, ok := seen[p]; ok {
			return
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	if exeDir != "" {
		add(filepath.Join(exeDir, "stand.apk"))
	}
	for _, root := range roots {
		dir := root
		for i := 0; i < 4; i++ {
			add(filepath.Join(dir, filepath.FromSlash(standAPKRel)))
			add(filepath.Join(dir, "stand.apk"))
			parent := filepath.Dir(dir)
			if parent == dir {
				break
			}
			dir = parent
		}
	}
	return out
}

func newestStandAPK(cands []string) string {
	var best string
	var bestTime time.Time
	var bestSize int64
	for _, p := range cands {
		info, err := os.Stat(p)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			continue
		}
		if best == "" || info.ModTime().After(bestTime) || (info.ModTime().Equal(bestTime) && info.Size() > bestSize) {
			best = p
			bestTime = info.ModTime()
			bestSize = info.Size()
		}
	}
	return best
}
