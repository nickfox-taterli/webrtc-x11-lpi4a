//go:build !cgo
// +build !cgo

package encoder

import "fmt"

type GstVPUEncoder struct{}

func NewGstVPUEncoder(config Config) (*GstVPUEncoder, error) {
	return nil, fmt.Errorf("GStreamer VPU encoding requires CGO")
}

func (e *GstVPUEncoder) Encode(rgba []byte, width, height int) ([]byte, error) {
	return nil, fmt.Errorf("GStreamer VPU encoding requires CGO")
}

func (e *GstVPUEncoder) ForceKeyFrame() error {
	return fmt.Errorf("GStreamer VPU encoding requires CGO")
}

func (e *GstVPUEncoder) Close() error {
	return nil
}
