//go:build !cgo
// +build !cgo

package input

import "fmt"

type Injector struct{}

type Event struct {
	Action    string  `json:"action"`
	X         int     `json:"x,omitempty"`
	Y         int     `json:"y,omitempty"`
	MovementX float64 `json:"movementX,omitempty"`
	MovementY float64 `json:"movementY,omitempty"`
	Button    int     `json:"button,omitempty"`
	Code      string  `json:"code,omitempty"`
	Key       string  `json:"key,omitempty"`
	Repeat    bool    `json:"repeat,omitempty"`
	CtrlKey   bool    `json:"ctrlKey,omitempty"`
	ShiftKey  bool    `json:"shiftKey,omitempty"`
	AltKey    bool    `json:"altKey,omitempty"`
	MetaKey   bool    `json:"metaKey,omitempty"`
}

func NewInjector(displayName string) (*Injector, error) {
	return nil, fmt.Errorf("X11 input injection requires CGO and XTest")
}

func (i *Injector) Handle(event Event) error {
	return fmt.Errorf("X11 input injection requires CGO and XTest")
}

func (i *Injector) Close() error {
	return nil
}
