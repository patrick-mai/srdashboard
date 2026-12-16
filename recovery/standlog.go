package recovery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const standLogName = "stand-log.txt"

var standLogMu sync.Mutex

// StandLogPath is log/stand-log.txt (or dir/stand-log.txt). The directory is
// the same log folder as the session log.
func StandLogPath(dir string) string {
	if dir == "" {
		dir = "log"
	}
	return filepath.Join(dir, standLogName)
}

// AppendStandLog writes one tablet log chunk. Empty text is ignored.
// Operators open log/stand-log.txt next to the working directory.
func AppendStandLog(dir string, stand, seq, part, parts int, text string) error {
	if stand < 1 || seq < 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	if part < 1 {
		part = 1
	}
	if parts < 1 {
		parts = 1
	}
	path := StandLogPath(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create stand log dir: %w", err)
	}
	standLogMu.Lock()
	defer standLogMu.Unlock()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("open stand log: %w", err)
	}
	defer f.Close()
	_, err = fmt.Fprintf(f, "%s Stand %d Seq %d Teil %d/%d\n%s\n",
		time.Now().Format("2006-01-02 15:04:05"), stand, seq, part, parts, text)
	if err != nil {
		return fmt.Errorf("write stand log: %w", err)
	}
	return nil
}
