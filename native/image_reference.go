package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
)

// verifyImageReference hashes the same bytes it stages for an edit. A non-nil
// dst must be private scratch space that the caller discards on any error.
// Subscription runs only need verification before passing the local path.
func verifyImageReference(path, wantSHA string, dst io.Writer) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > maxImageBytes {
		return errors.New("文件为空或超过大小限制")
	}

	hash := sha256.New()
	var out io.Writer = hash
	if dst != nil {
		out = io.MultiWriter(hash, dst)
	}
	n, err := io.Copy(out, io.LimitReader(f, maxImageBytes+1))
	if err != nil {
		return err
	}
	if n > maxImageBytes {
		return errors.New("文件超过大小限制")
	}
	if n == 0 || hex.EncodeToString(hash.Sum(nil)) != wantSHA {
		return errors.New("参考图片校验失败")
	}
	return nil
}
