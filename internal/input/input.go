//go:build cgo
// +build cgo

package input

/*
#cgo LDFLAGS: -lX11 -lXtst
#include <X11/Xlib.h>
#include <X11/keysym.h>
#include <X11/extensions/XTest.h>
#include <stdlib.h>

static int c_xtest_query(Display* display) {
	int event_base, error_base, major, minor;
	return XTestQueryExtension(display, &event_base, &error_base, &major, &minor);
}

static int c_default_screen(Display* display) {
	return XDefaultScreen(display);
}

static int c_display_width(Display* display, int screen) {
	return XDisplayWidth(display, screen);
}

static int c_display_height(Display* display, int screen) {
	return XDisplayHeight(display, screen);
}
*/
import "C"
import (
	"fmt"
	"log"
	"strings"
	"sync"
	"unsafe"
)

type Injector struct {
	display *C.Display
	screen  C.int
	width   int
	height  int
	mu      sync.Mutex
}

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
	cDisplayName := C.CString(displayName)
	defer C.free(unsafe.Pointer(cDisplayName))

	display := C.XOpenDisplay(cDisplayName)
	if display == nil {
		return nil, fmt.Errorf("failed to open display: %s", displayName)
	}
	if C.c_xtest_query(display) == 0 {
		C.XCloseDisplay(display)
		return nil, fmt.Errorf("XTEST extension is not available on display %s", displayName)
	}

	screen := C.c_default_screen(display)
	injector := &Injector{
		display: display,
		screen:  screen,
		width:   int(C.c_display_width(display, screen)),
		height:  int(C.c_display_height(display, screen)),
	}
	injector.ReleaseAll()
	return injector, nil
}

func (i *Injector) Handle(event Event) error {
	i.mu.Lock()
	defer i.mu.Unlock()

	switch event.Action {
	case "mousemove":
		i.movePointer(event.X, event.Y)
	case "mousedown":
		i.movePointer(event.X, event.Y)
		i.button(event.Button, true)
	case "mouseup":
		i.movePointer(event.X, event.Y)
		i.button(event.Button, false)
	case "wheel":
		if event.Button != 4 && event.Button != 5 {
			return nil
		}
		i.button(event.Button, true)
		i.button(event.Button, false)
	case "keydown":
		if event.Repeat {
			return nil
		}
		i.key(event.Code, event.Key, true)
	case "keyup":
		i.key(event.Code, event.Key, false)
	default:
		return fmt.Errorf("unknown input action: %s", event.Action)
	}

	C.XFlush(i.display)
	return nil
}

func (i *Injector) ReleaseAll() {
	i.mu.Lock()
	defer i.mu.Unlock()

	for _, name := range []string{"Shift_L", "Shift_R", "Control_L", "Control_R", "Alt_L", "Alt_R", "Super_L", "Super_R"} {
		i.keyByName(name, false)
	}
	for button := 1; button <= 5; button++ {
		i.button(button, false)
	}
	C.XFlush(i.display)
}

func (i *Injector) Close() error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.display != nil {
		C.XCloseDisplay(i.display)
		i.display = nil
	}
	return nil
}

func (i *Injector) movePointer(x, y int) {
	if i.width > 0 {
		x = clamp(x, 0, i.width-1)
	}
	if i.height > 0 {
		y = clamp(y, 0, i.height-1)
	}
	C.XTestFakeMotionEvent(i.display, i.screen, C.int(x), C.int(y), C.CurrentTime)
}

func (i *Injector) button(button int, pressed bool) {
	if button < 1 || button > 5 {
		return
	}
	C.XTestFakeButtonEvent(i.display, C.uint(button), cBool(pressed), C.CurrentTime)
}

func (i *Injector) key(code, key string, pressed bool) {
	keysymName := keysymForCode(code)
	if keysymName == "" {
		keysymName = keysymForKey(key)
	}
	if keysymName == "" {
		log.Printf("input: unknown key code=%q key=%q", code, key)
		return
	}

	cName := C.CString(keysymName)
	defer C.free(unsafe.Pointer(cName))

	keysym := C.XStringToKeysym(cName)
	if keysym == 0 {
		log.Printf("input: failed to resolve keysym %q for code=%q key=%q", keysymName, code, key)
		return
	}

	keycode := C.XKeysymToKeycode(i.display, keysym)
	if keycode == 0 {
		log.Printf("input: failed to resolve keycode for keysym %q", keysymName)
		return
	}
	C.XTestFakeKeyEvent(i.display, C.uint(keycode), cBool(pressed), C.CurrentTime)
}

func (i *Injector) keyByName(keysymName string, pressed bool) {
	cName := C.CString(keysymName)
	defer C.free(unsafe.Pointer(cName))

	keysym := C.XStringToKeysym(cName)
	if keysym == 0 {
		return
	}
	keycode := C.XKeysymToKeycode(i.display, keysym)
	if keycode == 0 {
		return
	}
	C.XTestFakeKeyEvent(i.display, C.uint(keycode), cBool(pressed), C.CurrentTime)
}

func cBool(v bool) C.int {
	if v {
		return 1
	}
	return 0
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func keysymForCode(code string) string {
	if value, ok := codeKeysyms[code]; ok {
		return value
	}
	if strings.HasPrefix(code, "Key") && len(code) == 4 {
		return strings.ToLower(code[3:])
	}
	if strings.HasPrefix(code, "Digit") && len(code) == 6 {
		return code[5:]
	}
	if strings.HasPrefix(code, "Numpad") {
		suffix := code[len("Numpad"):]
		if len(suffix) == 1 && suffix[0] >= '0' && suffix[0] <= '9' {
			return "KP_" + suffix
		}
		if value, ok := numpadKeysyms[suffix]; ok {
			return value
		}
	}
	if strings.HasPrefix(code, "F") && len(code) <= 3 {
		return code
	}
	return ""
}

func keysymForKey(key string) string {
	if key == "" || key == "Unidentified" || key == "Dead" {
		return ""
	}
	if value, ok := keyAliases[key]; ok {
		return value
	}
	if len([]rune(key)) == 1 {
		r := []rune(key)[0]
		if r >= 'A' && r <= 'Z' {
			return strings.ToLower(string(r))
		}
		return string(r)
	}
	return key
}

var codeKeysyms = map[string]string{
	"Backspace":    "BackSpace",
	"Tab":          "Tab",
	"Enter":        "Return",
	"ShiftLeft":    "Shift_L",
	"ShiftRight":   "Shift_R",
	"ControlLeft":  "Control_L",
	"ControlRight": "Control_R",
	"AltLeft":      "Alt_L",
	"AltRight":     "Alt_R",
	"MetaLeft":     "Super_L",
	"MetaRight":    "Super_R",
	"CapsLock":     "Caps_Lock",
	"Escape":       "Escape",
	"Space":        "space",
	"PageUp":       "Page_Up",
	"PageDown":     "Page_Down",
	"End":          "End",
	"Home":         "Home",
	"ArrowLeft":    "Left",
	"ArrowUp":      "Up",
	"ArrowRight":   "Right",
	"ArrowDown":    "Down",
	"Insert":       "Insert",
	"Delete":       "Delete",
	"Minus":        "minus",
	"Equal":        "equal",
	"BracketLeft":  "bracketleft",
	"BracketRight": "bracketright",
	"Backslash":    "backslash",
	"Semicolon":    "semicolon",
	"Quote":        "apostrophe",
	"Backquote":    "grave",
	"Comma":        "comma",
	"Period":       "period",
	"Slash":        "slash",
}

var numpadKeysyms = map[string]string{
	"Decimal":  "KP_Decimal",
	"Divide":   "KP_Divide",
	"Multiply": "KP_Multiply",
	"Subtract": "KP_Subtract",
	"Add":      "KP_Add",
	"Enter":    "KP_Enter",
	"Equal":    "KP_Equal",
}

var keyAliases = map[string]string{
	"Backspace":  "BackSpace",
	"Alt":        "Alt_L",
	"Control":    "Control_L",
	"Enter":      "Return",
	"Escape":     "Escape",
	"Meta":       "Super_L",
	"Shift":      "Shift_L",
	" ":          "space",
	"ArrowLeft":  "Left",
	"ArrowUp":    "Up",
	"ArrowRight": "Right",
	"ArrowDown":  "Down",
	"PageUp":     "Page_Up",
	"PageDown":   "Page_Down",
}
