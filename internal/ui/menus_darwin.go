package ui

// While a menu of the menu bar is open, macOS runs its own event loop and GTK's waits: the hang
// check must not count that time.

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

static int menusOpen;

static void watchMenus(void) {
	NSNotificationCenter *c = [NSNotificationCenter defaultCenter];
	[c addObserverForName:NSMenuDidBeginTrackingNotification object:nil queue:nil
		usingBlock:^(NSNotification *n) { __atomic_add_fetch(&menusOpen, 1, __ATOMIC_SEQ_CST); }];
	[c addObserverForName:NSMenuDidEndTrackingNotification object:nil queue:nil
		usingBlock:^(NSNotification *n) {
			if (__atomic_sub_fetch(&menusOpen, 1, __ATOMIC_SEQ_CST) < 0) __atomic_store_n(&menusOpen, 0, __ATOMIC_SEQ_CST);
		}];
}

static int menuOpen(void) { return __atomic_load_n(&menusOpen, __ATOMIC_SEQ_CST) > 0; }
*/
import "C"

func watchMenus() { C.watchMenus() }

func menuOpen() bool { return C.menuOpen() != 0 }
