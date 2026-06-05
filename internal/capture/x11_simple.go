//go:build !cgo
// +build !cgo

package capture

// X11Capture handles screen capture from X11 display using test pattern
type X11Capture struct {
	displayName string
	width       int
	height      int
}

// NewX11Capture creates a new X11 screen capture instance
func NewX11Capture(displayName string) (*X11Capture, error) {
	return &X11Capture{
		displayName: displayName,
		width:      640,
		height:     480,
	}, nil
}

// Capture grabs the current screen content in RGBA format
func (c *X11Capture) Capture() ([]byte, error) {
	// Placeholder: return a test pattern
	rgba := make([]byte, c.width*c.height*4)
	for i := 0; i < c.width*c.height; i++ {
		// Create a gradient test pattern
		x := i % c.width
		y := i / c.width
		rgba[i*4] = byte((x * 255) / c.width)     // R
		rgba[i*4+1] = byte((y * 255) / c.height) // G
		rgba[i*4+2] = 128                         // B
		rgba[i*4+3] = 255                         // A
	}

	return rgba, nil
}

// GetSize returns the screen dimensions
func (c *X11Capture) GetSize() (width, height int) {
	return c.width, c.height
}

// Close releases X11 resources
func (c *X11Capture) Close() error {
	return nil
}

// GetScreenInfo returns information about the screen
func (c *X11Capture) GetScreenInfo() (width, height, depth int) {
	return c.width, c.height, 24
}
