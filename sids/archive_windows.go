//go:build windows

package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"srdashboard/scattfile"
)

func (r *reader) markFullBreak() {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.full.markBreak()
	r.scattN++
	r.mu.Unlock()
}

func (r *reader) scattSession(rangeN int) (scattfile.Session, bool) {
	if r == nil {
		return scattfile.Session{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return buildScattSession(scattfile.KindBasic, rangeN, r.saved, r.full)
}

func (r *reader) scattGen() uint64 {
	if r == nil {
		return 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.scattN
}

type scattArch struct {
	proc    *reader
	path    string
	body    []byte
	pending bool
	tried   time.Time
	gen     uint64
}

func flushScatt(proc *reader, rangeN int, udpAddr string, arch *scattArch) {
	if proc == nil || arch == nil {
		return
	}
	if arch.proc != proc {
		*arch = scattArch{proc: proc}
	}
	gen := proc.scattGen()
	if gen != arch.gen {
		sess, ok := proc.scattSession(rangeN)
		if ok {
			body, err := scattfile.Marshal(sess)
			if err == nil {
				dir := filepath.Join(filepath.Dir(configPath()), "sids-traces")
				if err := os.MkdirAll(dir, 0o755); err == nil {
					if arch.path == "" {
						arch.path = filepath.Join(dir, scattfile.FileName(time.UnixMilli(sess.StartedMs), rangeN, sess.Kind))
					}
					if err := os.WriteFile(arch.path, body, 0o644); err != nil {
						traceLog.printf("scatt datei: %s", errText(err))
					}
				}
				arch.body = body
				arch.pending = true
				arch.gen = gen
			}
		}
	}
	if !arch.pending || len(arch.body) == 0 || time.Since(arch.tried) < 2*time.Second {
		return
	}
	arch.tried = time.Now()
	name := filepath.Base(arch.path)
	if err := postScatt(udpAddr, rangeN, name, arch.body); err != nil {
		traceLog.printf("scatt senden: %s", errText(err))
		return
	}
	arch.pending = false
	traceLog.printf("scatt gesendet %s", name)
}

func postScatt(udpAddr string, rangeN int, name string, body []byte) error {
	host, _, err := net.SplitHostPort(udpAddr)
	if err != nil || host == "" {
		return fmt.Errorf("dashboard-host")
	}
	q := url.Values{}
	q.Set("range", strconv.Itoa(rangeN))
	if name != "" {
		q.Set("name", name)
	}
	u := "http://" + host + ":8080/api/scatt?" + q.Encode()
	req, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	return nil
}
