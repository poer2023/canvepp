package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
)

// rotatingLog appends to one file in the data directory's logs/ folder and
// rolls it at the size limit, keeping a few older generations. Logs stay
// local; nothing is sent anywhere.
type rotatingLog struct {
	dir   string
	limit int64
	keep  int
	mu    sync.Mutex
	file  *os.File
	size  int64
}

func openRotatingLog(dir string) (*rotatingLog, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	l := &rotatingLog{dir: dir, limit: 1 << 20, keep: 3}
	f, err := os.OpenFile(l.name(0), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return nil, err
	}
	if info, err := f.Stat(); err == nil {
		l.size = info.Size()
	}
	l.file = f
	return l, nil
}

func (l *rotatingLog) name(generation int) string {
	if generation == 0 {
		return filepath.Join(l.dir, "canvepp.log")
	}
	return filepath.Join(l.dir, "canvepp-"+itoa(generation)+".log")
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [8]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return len(p), nil
	}
	if l.size+int64(len(p)) > l.limit {
		l.rotate()
	}
	n, err := l.file.Write(p)
	l.size += int64(n)
	return n, err
}

func (l *rotatingLog) rotate() {
	_ = l.file.Close()
	for i := l.keep - 1; i >= 1; i-- {
		_ = os.Rename(l.name(i-1), l.name(i))
	}
	f, err := os.OpenFile(l.name(0), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	l.size = 0
	l.file = f
	if err != nil {
		l.file = nil
	}
}

func (l *rotatingLog) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
}

var appLog atomic.Pointer[rotatingLog]

// installAppLog sends the standard logger and Codex diagnostics to the data
// directory's logs/ folder while keeping any console output.
func installAppLog(dir string, console io.Writer) {
	if l, err := openRotatingLog(filepath.Join(dir, "logs")); err == nil {
		appLog.Store(l)
		// A Windows GUI launch may have no usable stderr handle.
		log.SetOutput(io.MultiWriter(l, console))
	}
}

func appLogWriter() io.Writer {
	if l := appLog.Load(); l != nil {
		return l
	}
	return io.Discard
}

// tailBuffer keeps the trailing bytes of a stream for diagnostics.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	const keep = 16 << 10
	t.mu.Lock()
	t.buf = append(t.buf, p...)
	if len(t.buf) > keep {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-keep:]...)
	}
	t.mu.Unlock()
	return len(p), nil
}

// lastLines returns the tail's final lines, trimmed for an operation Detail.
func (t *tailBuffer) lastLines(maxLines, maxBytes int) string {
	t.mu.Lock()
	buf := string(t.buf)
	t.mu.Unlock()
	for len(buf) > 0 && buf[len(buf)-1] == '\n' {
		buf = buf[:len(buf)-1]
	}
	if buf == "" {
		return ""
	}
	lines := 0
	for i := len(buf) - 1; i >= 0; i-- {
		if buf[i] == '\n' {
			lines++
			if lines >= maxLines {
				buf = buf[i+1:]
				break
			}
		}
	}
	if len(buf) > maxBytes {
		buf = buf[len(buf)-maxBytes:]
	}
	return buf
}
