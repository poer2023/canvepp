package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifyImageReference(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "original")
	data := bytes.Repeat([]byte("unchanged"), 9000)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var staged bytes.Buffer
	if err := verifyImageReference(path, digest(data), &staged); err != nil || !bytes.Equal(staged.Bytes(), data) {
		t.Fatalf("staging changed the input: %v", err)
	}
	if err := verifyImageReference(path, digest(data), nil); err != nil {
		t.Fatal(err)
	}
	if err := verifyImageReference(path, digest(nil), nil); err == nil {
		t.Fatal("accepted a mismatched subscription reference")
	}
	if err := verifyImageReference(dir, digest(nil), nil); err == nil {
		t.Fatal("accepted a directory")
	}
	for _, size := range []int64{0, maxImageBytes + 1} {
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		if err := verifyImageReference(path, digest(nil), nil); err == nil || err.Error() != "文件为空或超过大小限制" {
			t.Fatalf("size %d: %v", size, err)
		}
	}
}

func TestPrepareAPIImageDiscardsUnverifiedParts(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	dir := filepath.Join(s.Dir, "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	data := tinyPNG()
	first := Asset{File: "first.png", Mime: "image/png", SHA: digest(data)}
	last := Asset{File: "last.png", Mime: "image/png", SHA: digest([]byte("different"))}
	for _, ref := range []Asset{first, last} {
		if err := os.WriteFile(filepath.Join(dir, ref.File), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp)
	_, _, body, cleanup, err := prepareAPIImage(s, NativeRun{Sources: []Asset{first, last}})
	if cleanup != nil {
		defer cleanup()
	}
	if err == nil || err.Error() != "参考图片校验失败" || body != nil || cleanup != nil {
		t.Fatalf("invalid edit returned a usable request or wrong error: %v", err)
	}
	if files, err := os.ReadDir(tmp); err != nil || len(files) != 0 {
		t.Fatalf("temporary edit body survived: %v, %v", files, err)
	}
}

func BenchmarkPrepareAPIImageReferences(b *testing.B) {
	s := &Store{Dir: b.TempDir()}
	dir := filepath.Join(s.Dir, "assets")
	if err := os.Mkdir(dir, 0700); err != nil {
		b.Fatal(err)
	}
	var run NativeRun
	const size = 4 << 20
	for i := range 4 {
		data := bytes.Repeat([]byte{byte(i)}, size)
		ref := Asset{File: fmt.Sprintf("%d.png", i), Mime: "image/png", SHA: digest(data)}
		if err := os.WriteFile(filepath.Join(dir, ref.File), data, 0600); err != nil {
			b.Fatal(err)
		}
		run.Sources = append(run.Sources, ref)
	}
	b.SetBytes(int64(len(run.Sources) * size))
	b.ReportAllocs()
	for b.Loop() {
		_, _, _, cleanup, err := prepareAPIImage(s, run)
		if err != nil {
			b.Fatal(err)
		}
		cleanup()
	}
}
