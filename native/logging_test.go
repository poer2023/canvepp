package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTailBufferKeepsLastLines(t *testing.T) {
	b := &tailBuffer{}
	for i := 0; i < 40; i++ {
		fmt.Fprintf(b, "line %d %s\n", i, strings.Repeat("x", 32))
	}
	tail := b.lastLines(6, 600)
	if !strings.Contains(tail, "line 39") {
		t.Fatalf("尾部缺少最后一行: %q", tail)
	}
	if strings.Count(tail, "\n") > 5 {
		t.Fatalf("行数超出上限: %q", tail)
	}
	if len(tail) > 600 {
		t.Fatalf("字节数超出上限: %d", len(tail))
	}
}

func TestRotatingLogRolls(t *testing.T) {
	dir := t.TempDir()
	l, err := openRotatingLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.limit = 128
	for i := 0; i < 40; i++ {
		fmt.Fprintf(l, "entry %d\n", i)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 || len(entries) > 3 {
		t.Fatalf("滚动文件数量 %d", len(entries))
	}
	for _, e := range entries {
		info, _ := e.Info()
		if info.Size() > 256 {
			t.Fatalf("%s 超限: %d", e.Name(), info.Size())
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("%s 权限 %v", e.Name(), info.Mode())
		}
	}
	current, _ := os.ReadFile(filepath.Join(dir, "canvepp.log"))
	if !strings.Contains(string(current), "entry 39") {
		t.Fatalf("最新内容不在当前文件: %q", current)
	}
	if !strings.Contains(filepath.Join(dir, "logs"), filepath.Dir(dir)) {
		_ = current
	}
}

func TestCompanionLogWithUnavailableStderr(t *testing.T) {
	dir := t.TempDir()
	stderr, err := os.CreateTemp(dir, "stderr")
	if err != nil {
		t.Fatal(err)
	}
	if err := stderr.Close(); err != nil {
		t.Fatal(err)
	}
	previousWriter, previousLog := log.Writer(), appLog.Load()
	installAppLog(dir, stderr)
	t.Cleanup(func() {
		log.SetOutput(previousWriter)
		if installed := appLog.Swap(previousLog); installed != nil && installed != previousLog {
			installed.Close()
		}
	})
	companionLog("host started")
	data, err := os.ReadFile(filepath.Join(dir, "logs", "canvepp.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "[companion] host started") {
		t.Fatal("stderr failure prevented writing to the app log")
	}
}
