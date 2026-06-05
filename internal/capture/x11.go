//go:build cgo
// +build cgo

package capture

/*
#cgo LDFLAGS: -lX11 -lXext
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <X11/extensions/XShm.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ipc.h>
#include <sys/shm.h>

static void* c_shmat(int shmid) {
	return shmat(shmid, NULL, 0);
}

static Visual* c_default_visual(Display* display, int screen) {
	return XDefaultVisual(display, screen);
}

static int c_default_depth(Display* display, int screen) {
	return XDefaultDepth(display, screen);
}

static int c_display_width(Display* display, int screen) {
	return XDisplayWidth(display, screen);
}

static int c_display_height(Display* display, int screen) {
	return XDisplayHeight(display, screen);
}

static int c_destroy_image(XImage* image) {
	return XDestroyImage(image);
}
*/
import "C"
import (
	"errors"
	"fmt"
	"unsafe"
)

// X11Capture handles screen capture from X11 display
type X11Capture struct {
	display     *C.Display
	window      C.Window
	xImage      *C.XImage
	shmInfo     C.XShmSegmentInfo
	width       int
	height      int
	useShm      bool
	displayName string
}

// NewX11Capture creates a new X11 screen capture instance
func NewX11Capture(displayName string) (*X11Capture, error) {
	c := &X11Capture{displayName: displayName}

	// Open display
	cDisplayName := C.CString(c.displayName)
	defer C.free(unsafe.Pointer(cDisplayName))

	c.display = C.XOpenDisplay(cDisplayName)
	if c.display == nil {
		return nil, fmt.Errorf("failed to open display: %s", c.displayName)
	}

	// Get screen and root window
	screen := C.XDefaultScreen(c.display)
	c.window = C.XRootWindow(c.display, screen)

	// Get screen dimensions
	c.width = int(C.c_display_width(c.display, screen))
	c.height = int(C.c_display_height(c.display, screen))

	// Try to use XShm for better performance
	if err := c.initXShm(); err != nil {
		// Fall back to regular XGetImage
		c.useShm = false
	} else {
		c.useShm = true
	}

	return c, nil
}

// initXShm initializes XShm for efficient screen capture
func (c *X11Capture) initXShm() error {
	// Check if XShm is available
	if C.XShmQueryExtension(c.display) == 0 {
		return errors.New("XShm extension not available")
	}

	screen := C.XDefaultScreen(c.display)
	visual := C.c_default_visual(c.display, screen)
	depth := C.c_default_depth(c.display, screen)

	// Create XImage for XShm
	c.xImage = C.XShmCreateImage(
		c.display,
		visual,
		C.uint(depth),
		C.ZPixmap,
		nil,
		&c.shmInfo,
		C.uint(c.width),
		C.uint(c.height),
	)
	if c.xImage == nil {
		return errors.New("failed to create XShm image")
	}

	// Create shared memory segment
	c.shmInfo.shmid = C.shmget(C.IPC_PRIVATE, C.size_t(c.xImage.bytes_per_line*c.xImage.height), C.IPC_CREAT|0777)
	if c.shmInfo.shmid < 0 {
		C.c_destroy_image(c.xImage)
		return errors.New("failed to create shared memory segment")
	}

	// Attach shared memory locally, then attach the segment to the X server.
	shmaddr := C.c_shmat(c.shmInfo.shmid)
	if shmaddr == unsafe.Pointer(uintptr(^uintptr(0))) {
		C.c_destroy_image(c.xImage)
		return errors.New("failed to attach shared memory locally")
	}
	c.shmInfo.shmaddr = (*C.char)(shmaddr)
	c.shmInfo.readOnly = 0

	if C.XShmAttach(c.display, &c.shmInfo) == 0 {
		C.shmdt(shmaddr)
		C.c_destroy_image(c.xImage)
		return errors.New("failed to attach shared memory to X server")
	}
	C.XSync(c.display, 0)
	C.shmctl(c.shmInfo.shmid, C.IPC_RMID, nil)

	c.xImage.data = (*C.char)(c.shmInfo.shmaddr)

	return nil
}

// Capture grabs the current screen content in RGBA format
func (c *X11Capture) Capture() ([]byte, error) {
	if c.useShm {
		return c.captureXShm()
	}
	return c.captureXGetImage()
}

// captureXShm captures using XShm extension (faster)
func (c *X11Capture) captureXShm() ([]byte, error) {
	// Get image from X server using shared memory
	if C.XShmGetImage(
		c.display,
		C.Drawable(c.window),
		c.xImage,
		0, 0,
		C.AllPlanes,
	) == 0 {
		return nil, errors.New("XShmGetImage failed")
	}

	// Convert XImage data to RGBA
	return c.convertToRGBA()
}

// captureXGetImage captures using XGetImage (slower fallback)
func (c *X11Capture) captureXGetImage() ([]byte, error) {
	// Get image from X server
	xImage := C.XGetImage(
		c.display,
		C.Drawable(c.window),
		0, 0,
		C.uint(c.width),
		C.uint(c.height),
		C.AllPlanes,
		C.ZPixmap,
	)
	if xImage == nil {
		return nil, errors.New("XGetImage failed")
	}
	defer C.c_destroy_image(xImage)

	// Create temporary capture structure for conversion
	tempCapture := &X11Capture{
		xImage:  xImage,
		width:   c.width,
		height:  c.height,
		display: c.display,
	}

	return tempCapture.convertToRGBA()
}

// convertToRGBA converts XImage data to RGBA format
func (c *X11Capture) convertToRGBA() ([]byte, error) {
	if c.xImage == nil {
		return nil, errors.New("no XImage available")
	}

	// Allocate RGBA buffer
	rgba := make([]byte, c.width*c.height*4)

	// Get image properties
	data := (*C.uchar)(unsafe.Pointer(c.xImage.data))
	bpp := c.xImage.bits_per_pixel
	bytesPerPixel := int(bpp) / 8
	bytesPerLine := int(c.xImage.bytes_per_line)
	redMask := uint64(c.xImage.red_mask)
	greenMask := uint64(c.xImage.green_mask)
	blueMask := uint64(c.xImage.blue_mask)
	redShift := maskShift(redMask)
	greenShift := maskShift(greenMask)
	blueShift := maskShift(blueMask)
	redBits := maskBits(redMask)
	greenBits := maskBits(greenMask)
	blueBits := maskBits(blueMask)

	if bytesPerPixel <= 0 {
		return nil, fmt.Errorf("unsupported XImage bits_per_pixel: %d", int(bpp))
	}

	// Convert based on format
	for y := 0; y < c.height; y++ {
		for x := 0; x < c.width; x++ {
			srcIdx := y*bytesPerLine + x*bytesPerPixel
			dstIdx := (y*c.width + x) * 4

			pixel := readPixel(data, srcIdx, bytesPerPixel)
			rgba[dstIdx+0] = scaleMasked(pixel, redMask, redShift, redBits)
			rgba[dstIdx+1] = scaleMasked(pixel, greenMask, greenShift, greenBits)
			rgba[dstIdx+2] = scaleMasked(pixel, blueMask, blueShift, blueBits)
			rgba[dstIdx+3] = 255
		}
	}

	return rgba, nil
}

func readPixel(data *C.uchar, offset int, bytesPerPixel int) uint64 {
	var pixel uint64
	for i := 0; i < bytesPerPixel; i++ {
		b := *(*C.uchar)(unsafe.Pointer(uintptr(unsafe.Pointer(data)) + uintptr(offset+i)))
		pixel |= uint64(byte(b)) << (8 * i)
	}
	return pixel
}

func maskShift(mask uint64) uint {
	var shift uint
	for mask != 0 && mask&1 == 0 {
		mask >>= 1
		shift++
	}
	return shift
}

func maskBits(mask uint64) uint {
	var bits uint
	for mask != 0 {
		if mask&1 != 0 {
			bits++
		}
		mask >>= 1
	}
	return bits
}

func scaleMasked(pixel uint64, mask uint64, shift uint, bits uint) byte {
	if mask == 0 || bits == 0 {
		return 0
	}
	value := (pixel & mask) >> shift
	maxValue := uint64((1 << bits) - 1)
	return byte((value*255 + maxValue/2) / maxValue)
}

// GetSize returns the screen dimensions
func (c *X11Capture) GetSize() (width, height int) {
	return c.width, c.height
}

// Close releases X11 resources
func (c *X11Capture) Close() error {
	if c.xImage != nil {
		if c.useShm {
			C.XShmDetach(c.display, &c.shmInfo)
			C.shmdt(unsafe.Pointer(c.shmInfo.shmaddr))
		}
		C.c_destroy_image(c.xImage)
		c.xImage = nil
	}

	if c.display != nil {
		C.XCloseDisplay(c.display)
		c.display = nil
	}

	return nil
}

// GetScreenInfo returns information about the screen
func (c *X11Capture) GetScreenInfo() (width, height, depth int) {
	screen := C.XDefaultScreen(c.display)
	return int(C.c_display_width(c.display, screen)),
		int(C.c_display_height(c.display, screen)),
		int(C.c_default_depth(c.display, screen))
}
