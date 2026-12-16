package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStandAPKMissingIsGerman(t *testing.T) {
	prev := standAPKCandidates
	t.Cleanup(func() { standAPKCandidates = prev })
	standAPKCandidates = func() []string {
		return []string{filepath.Join(t.TempDir(), "missing.apk")}
	}
	req := httptest.NewRequest(http.MethodGet, "/stand.apk", nil)
	rec := httptest.NewRecorder()
	ServeStandAPK(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "nicht gefunden") || !strings.Contains(body, "Beta") {
		t.Fatalf("body %q", body)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/plain") {
		t.Fatalf("content-type %q", ct)
	}
}

func TestStandAPKServesNewestAsStandApk(t *testing.T) {
	dir := t.TempDir()
	older := filepath.Join(dir, "stand.apk")
	newer := filepath.Join(dir, "app-debug.apk")
	if err := os.WriteFile(older, []byte("old-apk"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if err := os.WriteFile(newer, []byte("new-apk-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(older, past, past); err != nil {
		t.Fatal(err)
	}
	prev := standAPKCandidates
	t.Cleanup(func() { standAPKCandidates = prev })
	standAPKCandidates = func() []string { return []string{older, newer} }

	req := httptest.NewRequest(http.MethodGet, "/stand.apk", nil)
	rec := httptest.NewRecorder()
	ServeStandAPK(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	if got := rec.Body.String(); got != "new-apk-bytes" {
		t.Fatalf("body %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/vnd.android.package-archive" {
		t.Fatalf("content-type %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, `filename="stand.apk"`) {
		t.Fatalf("disposition %q", cd)
	}
}

func TestPublicAndAdminServeStandAPK(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "app-debug.apk")
	if err := os.WriteFile(path, []byte("apk-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	prev := standAPKCandidates
	t.Cleanup(func() { standAPKCandidates = prev })
	standAPKCandidates = func() []string { return []string{path} }

	h := portTestHandlers(t)
	for _, reg := range []func(*http.ServeMux){
		func(mux *http.ServeMux) {
			RegisterAdminRoutes(mux, h, h.Hub, StaticOptions{AllowConfig: true})
		},
		func(mux *http.ServeMux) {
			RegisterPublicRoutes(mux, h, h.Hub, StaticOptions{})
		},
	} {
		mux := http.NewServeMux()
		reg(mux)
		req := httptest.NewRequest(http.MethodGet, "/stand.apk", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || rec.Body.String() != "apk-bytes" {
			t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
		}
		post := httptest.NewRequest(http.MethodPost, "/stand.apk", nil)
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, post)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("POST status %d", rec.Code)
		}
	}
}
