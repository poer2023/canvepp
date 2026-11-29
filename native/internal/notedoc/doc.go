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
)

// Marks are the inline styles of a run, combined as a bit set.
type Marks uint8

const (
	Bold Marks = 1 << iota
	Italic
	Strike
	Code
)

// Run is a stretch of text with one set of marks and at most one link.
// A normalized block has no empty runs and no two adjacent runs with the
// same Marks and Link.
type Run struct {
	Text  string
	Marks Marks
	Link  string
}

// Block is one line of the note. Level is 1 to 3 for a Heading and the
// indent, 0 or 1, for the list kinds; it is 0 otherwise. Checked is used by
// Task alone. A block with no runs is an empty line.
type Block struct {
	Kind    BlockKind
	Level   int
	Checked bool
	Runs    []Run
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
