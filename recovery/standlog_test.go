package recovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendStandLogWritesStandAndText(t *testing.T) {
	dir := t.TempDir()
	if err := AppendStandLog(dir, 2, 7, 1, 2, "Zeile eins\nZeile zwei"); err != nil {
		t.Fatal(err)
	}
	if err := AppendStandLog(dir, 0, 1, 1, 1, "weg"); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "stand-log.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(body)
	if !strings.Contains(text, "Stand 2 Seq 7 Teil 1/2") || !strings.Contains(text, "Zeile zwei") {
		t.Fatalf("body %q", text)
	}
	if strings.Contains(text, "weg") {
		t.Fatalf("empty stand was written: %q", text)
	}
}
