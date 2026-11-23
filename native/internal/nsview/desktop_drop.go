package nsview

// ExternalDrop is a browser transfer in surface coordinates. The app
// decides which MIME types and sources it is willing to import.
type ExternalDrop struct {
	Formats map[string]string
	At      Point
}

func (e Element) OnDataDrop(fn func(ExternalDrop)) Element {
	e.dataDrop = fn
	return e
}
