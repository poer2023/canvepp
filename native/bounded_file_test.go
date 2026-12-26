package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestReadBoundedFileLimitsAndOffset(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "asset")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{dir, path} {
		if _, err := readBounded(invalid, 64); err == nil {
			t.Fatalf("accepted directory or empty file %q", invalid)
		}
	}
	data := bytes.Repeat([]byte("abcd"), 1024)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	limit := int64(len(data))
	if got, err := readBounded(path, limit-1); err == nil || got != nil {
		t.Fatal("accepted an oversized file")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, offset := range []int64{0, 17, limit} {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		got, err := readBoundedFile(f, limit)
		if err != nil || !bytes.Equal(got, data[offset:]) {
			t.Fatalf("offset %d: read %d bytes, error %v", offset, len(got), err)
		}
	}
}

func BenchmarkReadBoundedAsset(b *testing.B) {
	for _, size := range []int{8, 32} {
		b.Run(fmt.Sprintf("%dMiB", size), func(b *testing.B) {
			path := filepath.Join(b.TempDir(), "asset")
			n := size << 20
			if err := os.WriteFile(path, bytes.Repeat([]byte{0x42}, n), 0600); err != nil {
				b.Fatal(err)
			}
			b.SetBytes(int64(n))
			b.ReportAllocs()
			for b.Loop() {
				data, err := readBounded(path, maxStoredImageBytes)
				if err != nil || len(data) != n || data[n-1] != 0x42 {
					b.Fatalf("read %d bytes, error %v", len(data), err)
				}
			}
		})
	}
}
