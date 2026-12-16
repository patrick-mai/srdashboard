package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const usbLogMax = 4 << 20

var traceLog *usbLog

type usbLog struct {
	mu   sync.Mutex
	f    *os.File
	path string
	size int
	full bool
}

func startUSBLog(path string) error {
	if path == "" {
		exe, err := os.Executable()
		if err != nil {
			path = "sids-usb.log"
		} else {
			path = filepath.Join(filepath.Dir(exe), "sids-usb.log")
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	traceLog = &usbLog{f: f, path: path}
	traceLog.printf("sids USB-Diagnose %s", time.Now().Format(time.RFC3339))
	traceLog.printf("Datei %s", path)
	return nil
}

func stopUSBLog() {
	if traceLog == nil {
		return
	}
	traceLog.printf("ende")
	traceLog.mu.Lock()
	defer traceLog.mu.Unlock()
	if traceLog.f != nil {
		traceLog.f.Close()
		traceLog.f = nil
	}
}

func (l *usbLog) printf(format string, args ...any) {
	if l == nil || l.f == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil || l.full {
		return
	}
	line := time.Now().Format("15:04:05.000 ") + fmt.Sprintf(format, args...) + "\n"
	n, _ := l.f.WriteString(line)
	l.size += n
	if l.size >= usbLogMax {
		_, _ = l.f.WriteString("Log bei 4 MB abgeschnitten\n")
		l.full = true
	}
	_ = l.f.Sync()
}

func errText(err error) string {
	if err == nil {
		return "ok"
	}
	var en syscall.Errno
	if errors.As(err, &en) && en != 0 {
		return fmt.Sprintf("%v (win32 %d)", err, uint32(en))
	}
	return err.Error()
}

func hexSpaced(b []byte, max int) string {
	extra := 0
	if max > 0 && len(b) > max {
		extra = len(b) - max
		b = b[:max]
	}
	var sb strings.Builder
	for i, v := range b {
		if i > 0 {
			sb.WriteByte(' ')
		}
		fmt.Fprintf(&sb, "%02x", v)
	}
	if extra > 0 {
		fmt.Fprintf(&sb, " …+%d", extra)
	}
	return sb.String()
}
