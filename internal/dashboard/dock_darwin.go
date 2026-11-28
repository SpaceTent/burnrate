//go:build darwin

package dashboard

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static void setMenuBarOnlyActivationPolicy(void) {
	[[NSApplication sharedApplication] setActivationPolicy:NSApplicationActivationPolicyAccessory];
}
*/
import "C"

func hideDockIcon() {
	C.setMenuBarOnlyActivationPolicy()
}
