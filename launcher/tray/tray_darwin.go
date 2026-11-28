package tray

import (
	"fmt"
	"unsafe"

	"github.com/go-webgpu/goffi/ffi"
	"github.com/go-webgpu/goffi/types"
)

// Available reports why this desktop cannot show a tray icon; macOS always can.
func Available() error { return nil }

// Prepare initialises AppKit, which a standalone executable must do before
// gogpu/systray creates its first status item.
func Prepare() error {
	appKit, err := ffi.LoadLibrary("/System/Library/Frameworks/AppKit.framework/AppKit")
	if err != nil {
		return err
	}
	load, err := ffi.GetSymbol(appKit, "NSApplicationLoad")
	if err != nil {
		return err
	}
	var call types.CallInterface
	if err := ffi.PrepareCallInterface(&call, types.DefaultCall, types.UInt8TypeDescriptor, nil); err != nil {
		return err
	}
	var ok uintptr
	if _, err := ffi.CallFunction(&call, load, unsafe.Pointer(&ok), nil); err != nil {
		return err
	}
	if ok == 0 {
		return fmt.Errorf("could not initialise AppKit")
	}
	return nil
}
