package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"canvepp/native/internal/companion"
)

const companionLogLimit = 256 << 10

type phoneDiagLog struct {
	mu   sync.Mutex
	dir  string
	file *os.File
	size int64
}

func openPhoneDiagLog(dir string) (*phoneDiagLog, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	d := &phoneDiagLog{dir: dir}
	if err := d.open(); err != nil {
		return nil, err
	}
	return d, nil
}

func (d *phoneDiagLog) open() error {
	file, err := os.OpenFile(filepath.Join(d.dir, "companion.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	info, err := file.Stat()
	if err == nil {
		err = file.Chmod(0600)
	}
	if err != nil {
		_ = file.Close()
		return err
	}
	d.file, d.size = file, info.Size()
	return nil
}

func (d *phoneDiagLog) printf(format string, args ...any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file == nil {
		return
	}
	line := time.Now().Format("2006-01-02 15:04:05.000") + " " + fmt.Sprintf(format, args...) + "\n"
	if d.size+int64(len(line)) > companionLogLimit {
		_ = d.file.Close()
		d.file = nil
		_ = os.Rename(filepath.Join(d.dir, "companion.log"), filepath.Join(d.dir, "companion-1.log"))
		if d.open() != nil || d.size+int64(len(line)) > companionLogLimit {
			return
		}
	}
	n, _ := d.file.WriteString(line)
	d.size += int64(n)
}

func (d *phoneDiagLog) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.file != nil {
		_ = d.file.Close()
		d.file = nil
	}
}

func (a *phone) diagf(format string, args ...any) {
	if a.diag != nil {
		a.diag.printf(format, args...)
	}
}

var keychainStatus = regexp.MustCompile(`\(OSStatus (-?\d{1,10})\)$`)

func credentialErrorReason(err error) string {
	if err != nil {
		if match := keychainStatus.FindStringSubmatch(err.Error()); match != nil {
			return "OSStatus=" + match[1]
		}
	}
	return companion.ErrorReason(err)
}
