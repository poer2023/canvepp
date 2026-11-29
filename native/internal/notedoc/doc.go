// Package notedoc is the document model of a sticky note: a list of
// single-line blocks whose text carries inline marks. It has no interface
// dependencies, so the model, its Markdown form and its edits are tested
// without a window.
package notedoc

// BlockKind is what a block is. A block never contains a line break.
type BlockKind uint8

const (
	Paragraph BlockKind = iota
	Heading
	Bullet
	Ordered
	Task
	// Image is a block holding one embedded picture and no runs.
	Image
)

// Marks are the inline styles of a run, combined as a bit set.
type Marks uint8

const (
	Bold Marks = 1 << iota
	Italic
	Strike
	Code
)

// Highlight is the background colour of a run. The names follow the old
// sticky notes app so its Markdown stays readable.
type Highlight uint8

const (
	NoHighlight Highlight = iota
	HighlightYellow
	HighlightRose
	HighlightMint
	HighlightSky
	HighlightLavender
	HighlightGray
)

// Run is a stretch of text with one set of marks, at most one link and at
// most one highlight. A link that starts with "file-ref:" points at a local
// file recorded for the note. A normalized block has no empty runs and no
// two adjacent runs with the same Marks, Link and Highlight.
type Run struct {
	Text      string
	Marks     Marks
	Link      string
	Highlight Highlight
}

// ImageAlign places an image block inside the note.
type ImageAlign uint8

const (
	AlignCenter ImageAlign = iota
	AlignLeft
	AlignRight
	AlignFull
)

// ImageAttrs describe an Image block. Src is "note-asset:<sha256>.<ext>"
// for pictures stored with the notes. Width is the displayed width in
// points, 0 for the natural width, otherwise clamped to 120..1600.
type ImageAttrs struct {
	Src   string
	Alt   string
	Width int
	Align ImageAlign
}

// Block is one line of the note. Level is 1 to 3 for a Heading and the
// indent, 0 or 1, for the list kinds; it is 0 otherwise. Checked is used by
// Task alone. A block with no runs is an empty line. Image is set for an
// Image block alone.
type Block struct {
	Kind    BlockKind
	Level   int
	Checked bool
	Runs    []Run
	Image   *ImageAttrs
}

// Doc is a note. A normalized document has at least one block.
type Doc struct {
	Blocks []Block
}

// Pos is a caret position: a block and a byte offset into that block's
// concatenated run text. Offsets fall on rune boundaries.
type Pos struct {
	Block, Offset int
}

// Selection runs from Anchor to Head, which is where the caret shows. The
// two are equal when nothing is selected.
type Selection struct {
	Anchor, Head Pos
}
