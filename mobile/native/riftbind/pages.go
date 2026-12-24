package riftbind

// PagesListener is implemented by the native module, which keeps the app running while pages are open.
type PagesListener interface {
	// OnPages gets what is open, for the user to read; "" means nothing is.
	OnPages(text string)
}

// WatchPages tells l of the pages of other devices open in this phone's browser; it takes effect with the next Start,
// and at once when already started.
func (b *Node) WatchPages(l PagesListener) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.pages = l
	if b.n != nil {
		b.n.WatchPorts(l.OnPages)
	}
}

// ClosePages closes them all.
func (b *Node) ClosePages() {
	b.mu.Lock()
	n := b.n
	b.mu.Unlock()
	if n != nil {
		n.ClosePorts()
	}
}
