//go:build (!darwin || !cgo) && !windows

package main

import "image"

func noteThumbnail(data []byte, asset NoteAsset, tier int) (image.Image, error) {
	return decodeAndScaleNoteThumbnail(data, asset, tier)
}
