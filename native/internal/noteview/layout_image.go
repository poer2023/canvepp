package noteview

import (
	"canvepp/native/internal/notedoc"
	ui "canvepp/native/internal/nsview"
)

// ImageContent holds an optional ready bitmap and the original pixel
// dimensions. The bitmap may be a thumbnail. Use positive dimensions to
// reserve the final aspect ratio before the bitmap is ready.
type ImageContent struct {
	Bitmap        *ui.Bitmap
	Width, Height int
}

// ImageResolver supplies cached image content for a note-asset source.
// Style holds a pointer to it so Style remains comparable.
type ImageResolver func(src string) ImageContent

// ImageThumbnailEdge caps the longest default image edge in logical points.
const ImageThumbnailEdge = 240

// ImageDisplayWidth is shared by layout and the bitmap tier selection.
func ImageDisplayWidth(attrs notedoc.ImageAttrs, available float32, width, height int) float32 {
	if attrs.Width > 0 {
		if attrs.Align == notedoc.AlignFull {
			return available
		}
		return min(available, float32(attrs.Width))
	}
	if width <= 0 || height <= 0 {
		return min(available, ImageThumbnailEdge)
	}
	return min(available, float32(width)*ImageThumbnailEdge/float32(max(ImageThumbnailEdge, width, height)))
}

type imageKey struct {
	width          int
	align          notedoc.ImageAlign
	pixelW, pixelH int
}

func layoutImage(attrs notedoc.ImageAttrs, settings layoutSettings, resolve *ImageResolver, old, images map[imageKey]*blockLayout) (*blockLayout, *ui.Bitmap) {
	var content ImageContent
	if resolve != nil && *resolve != nil {
		content = (*resolve)(attrs.Src)
	}
	if content.Width <= 0 || content.Height <= 0 {
		content.Width, content.Height = content.Bitmap.Size()
	}
	key := imageKey{attrs.Width, attrs.Align, content.Width, content.Height}
	block := images[key]
	if block == nil {
		block = old[key]
	}
	if block == nil {
		block = buildImage(key, settings)
	}
	images[key] = block
	return block, content.Bitmap
}

func buildImage(key imageKey, settings layoutSettings) *blockLayout {
	ratio := float32(3.0 / 4)
	if key.pixelW > 0 && key.pixelH > 0 {
		ratio = float32(key.pixelH) / float32(key.pixelW)
	}
	scale := settings.style.Scale
	width := ImageDisplayWidth(notedoc.ImageAttrs{Width: key.width, Align: key.align}, settings.width/scale, key.pixelW, key.pixelH) * scale
	var x float32
	switch key.align {
	case notedoc.AlignRight:
		x = settings.width - width
	case notedoc.AlignFull, notedoc.AlignLeft:
	default:
		x = (settings.width - width) / 2
	}
	fontSize := settings.style.Body.Size * settings.style.Scale
	return &blockLayout{
		image: true, length: 1, fontSize: fontSize, lineHeight: max(1, width*ratio),
		rows: []row{{stops: []stop{{x: x}, {offset: 1, x: x + width}}}},
	}
}

var lightHighlights = [notedoc.HighlightGray + 1]ui.Color{
	notedoc.HighlightYellow:   ui.Hex("#fff176"),
	notedoc.HighlightRose:     ui.Hex("#fecdd3"),
	notedoc.HighlightMint:     ui.Hex("#bbf7d0"),
	notedoc.HighlightSky:      ui.Hex("#bae6fd"),
	notedoc.HighlightLavender: ui.Hex("#ddd6fe"),
	notedoc.HighlightGray:     ui.Hex("#d4d4d4"),
}

var darkHighlights = [notedoc.HighlightGray + 1]ui.Color{
	notedoc.HighlightYellow:   ui.Hex("#5c511e"),
	notedoc.HighlightRose:     ui.Hex("#613842"),
	notedoc.HighlightMint:     ui.Hex("#315744"),
	notedoc.HighlightSky:      ui.Hex("#2e4d64"),
	notedoc.HighlightLavender: ui.Hex("#4d4068"),
	notedoc.HighlightGray:     ui.Hex("#4c4c4c"),
}
