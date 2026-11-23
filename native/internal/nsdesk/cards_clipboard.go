package nsdesk

const cardClipboardType = "application/vnd.canvepp.cards+json"

type CardClipboard struct {
	Text         string
	Graph, Image []byte
}

// WriteCards publishes an atomic clipboard item and returns its sequence.
// Passing a sequence writes only if the same item is still on the clipboard.
func (clipboardService) WriteCards(item CardClipboard, previous uint64) (uint64, error) {
	return writeCards(item, previous)
}

func (clipboardService) ReadCards() []byte { return readCards() }
