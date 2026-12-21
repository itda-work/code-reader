package lsp

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Log limits: when a server starts and its log file is over LogMax, only the
// last LogKeep bytes are kept. One run writes at most LogMax bytes.
var (
	LogMax  int64 = 4 << 20
	LogKeep int64 = 1 << 20
)

// serverLog is a server's stderr log file, opened anew at every start.
type serverLog struct {
	path string
}

// open trims the file to its end when it is over LogMax and opens it for
// appending. On any error the output is discarded.
func (l *serverLog) open() io.WriteCloser {
	if l == nil || l.path == "" {
		return nopCloser{io.Discard}
	}
	os.MkdirAll(filepath.Dir(l.path), 0o700)
	trimLog(l.path, LogMax, LogKeep)
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nopCloser{io.Discard}
	}
	return &limitWriter{f: f, left: LogMax}
}

// trimLog keeps the last keep bytes of path, from a line start, when the file
// is larger than max.
func trimLog(path string, max, keep int64) {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() <= max {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	buf := make([]byte, keep)
	n, _ := f.ReadAt(buf, fi.Size()-keep)
	f.Close()
	buf = buf[:n]
	if i := bytes.IndexByte(buf, '\n'); i >= 0 {
		buf = buf[i+1:]
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return
	}
	tmp.Write([]byte("[앞부분을 잘라 냈습니다]\n"))
	tmp.Write(buf)
	if tmp.Close() != nil {
		os.Remove(tmp.Name())
		return
	}
	os.Rename(tmp.Name(), path)
}

type limitWriter struct {
	mu   sync.Mutex
	f    *os.File
	left int64
	cut  bool
}

func (w *limitWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.left <= 0 {
		if !w.cut {
			w.cut = true
			w.f.Write([]byte("\n[이번 실행의 기록이 한도를 넘어 뒤는 적지 않습니다]\n"))
		}
		return len(p), nil
	}
	q := p
	if int64(len(q)) > w.left {
		q = q[:w.left]
	}
	n, err := w.f.Write(q)
	w.left -= int64(n)
	if err != nil {
		return n, err
	}
	return len(p), nil
}

func (w *limitWriter) Close() error { return w.f.Close() }

type nopCloser struct{ io.Writer }

func (nopCloser) Close() error { return nil }
