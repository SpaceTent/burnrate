//go:build darwin

package dashboard

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>
#include <stdlib.h>
#include <stdint.h>

static NSTextField *statusField;

// setTitlebarStatus shows text at the trailing (right) edge of the window's
// title bar, adding the accessory the first time it is called.
static const CGFloat statusMaxWidth = 260;

static void setTitlebarStatus(uintptr_t handle, const char *text, const char *detail) {
	NSWindow *window = (__bridge NSWindow *)(void *)handle;
	NSString *value = [NSString stringWithUTF8String:text];
	if (statusField == nil) {
		statusField = [NSTextField labelWithString:value];
		statusField.font = [NSFont systemFontOfSize:[NSFont smallSystemFontSize]];
		statusField.textColor = [NSColor secondaryLabelColor];
		statusField.lineBreakMode = NSLineBreakByTruncatingTail;
		statusField.translatesAutoresizingMaskIntoConstraints = NO;
		[statusField.widthAnchor constraintLessThanOrEqualToConstant:statusMaxWidth].active = YES;

		NSView *container = [[NSView alloc] initWithFrame:NSZeroRect];
		[container addSubview:statusField];
		[NSLayoutConstraint activateConstraints:@[
			[statusField.leadingAnchor constraintEqualToAnchor:container.leadingAnchor constant:8],
			[statusField.trailingAnchor constraintEqualToAnchor:container.trailingAnchor constant:-12],
			[statusField.centerYAnchor constraintEqualToAnchor:container.centerYAnchor],
		]];

		NSTitlebarAccessoryViewController *accessory = [[NSTitlebarAccessoryViewController alloc] init];
		accessory.layoutAttribute = NSLayoutAttributeTrailing;
		accessory.view = container;
		[window addTitlebarAccessoryViewController:accessory];
	}
	statusField.stringValue = value;
	statusField.toolTip = detail[0] ? [NSString stringWithUTF8String:detail] : nil;
	NSView *container = statusField.superview;
	NSRect frame = container.frame;
	frame.size.width = MIN(statusField.intrinsicContentSize.width, statusMaxWidth) + 20;
	container.frame = frame;
}
*/
import "C"

import (
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
)

// setWindowStatus places text on the right-hand side of the window's title
// bar, with detail (if any) as its tooltip. It must be called on the main
// thread after the window is shown.
func setWindowStatus(w fyne.Window, text, detail string) {
	native, ok := w.(driver.NativeWindow)
	if !ok {
		return
	}
	native.RunNative(func(ctx any) {
		mac, ok := ctx.(driver.MacWindowContext)
		if !ok || mac.NSWindow == 0 {
			return
		}
		cText := C.CString(text)
		cDetail := C.CString(detail)
		defer C.free(unsafe.Pointer(cText))
		defer C.free(unsafe.Pointer(cDetail))
		C.setTitlebarStatus(C.uintptr_t(mac.NSWindow), cText, cDetail)
	})
}
