package encoder

// VideoEncoder defines the interface for video encoding implementations.
// This abstraction allows switching between software and hardware encoders.
type VideoEncoder interface {
	// Encode encodes a frame in RGBA format and returns the encoded data
	Encode(frame []byte, width, height int) ([]byte, error)
	// Close releases encoder resources
	Close() error
}

// Config holds encoder configuration
type Config struct {
	Width     int
	Height    int
	FrameRate int
	Bitrate   int // kbps
}

// DefaultConfig returns sensible defaults for desktop sharing
func DefaultConfig() Config {
	return Config{
		Width:     640,
		Height:    480,
		FrameRate: 15,
		Bitrate:   500,
	}
}
