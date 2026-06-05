//go:build !cgo
// +build !cgo

package encoder

import "fmt"

type H264Encoder struct {
	config Config
}

func NewH264Encoder(config Config) (*H264Encoder, error) {
	return nil, fmt.Errorf("H.264 encoding requires CGO (libopenh264)")
}

func (e *H264Encoder) Encode(rgba []byte, width, height int) ([]byte, error) {
	return nil, fmt.Errorf("H.264 encoding requires CGO")
}

func (e *H264Encoder) ForceKeyFrame() error {
	return fmt.Errorf("H.264 encoding requires CGO")
}

func (e *H264Encoder) Close() error {
	return nil
}
