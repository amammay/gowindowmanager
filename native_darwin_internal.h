// native_darwin_internal.h is shared by the native Objective-C files only (it is not
// part of the cgo interface in native_darwin.h): the system imports, and the helpers
// and state that more than one of those files uses. Each is defined in the file named
// above its group.
#ifndef NATIVE_DARWIN_INTERNAL_H
#define NATIVE_DARWIN_INTERNAL_H

#import <AppKit/AppKit.h>
#import <QuartzCore/QuartzCore.h>
#import <ApplicationServices/ApplicationServices.h>
#import <Carbon/Carbon.h>
#import <ServiceManagement/ServiceManagement.h>
#include "native_darwin.h"
#include <math.h>
#include <pthread.h>
#include <limits.h>
#include <stdint.h>
#include <mach/mach.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>
#include <unistd.h>
#include <libproc.h>
#include <sys/proc_info.h>

// native_darwin.m
void seterr(char *e, int n, const char *s);
void rgCopyUTF8Prefix(CFStringRef s, char *buf, int len);
extern const char *accessibilityGuidance;
RGRect convert(NSRect r, CGFloat top);
// Functions marked CF_RETURNS_RETAINED return a reference the caller releases; the
// annotation lets the static analyzer (clang --analyze) check every caller.
CF_RETURNS_RETAINED CFTypeRef rgCopyAttribute(AXUIElementRef el, CFStringRef attr, AXError *error);
bool readValue(AXUIElementRef el, CFStringRef attr, CFTypeRef *v);
bool readRect(AXUIElementRef win, NSRect *r);
bool axBoolValue(AXUIElementRef element, CFStringRef attribute, bool *value);
NSString *rgText(const char *text);
// The private Accessibility call that maps a window element to its CGWindowID.
// Upstream uses it too; there is no public equivalent.
extern AXError _AXUIElementGetWindow(AXUIElementRef element, CGWindowID *windowID);

// native_titlebar_darwin.m
bool hitRect(AXUIElementRef el, NSRect *r);
bool rectContainsPoint(NSRect r, CGPoint p);
CF_RETURNS_RETAINED AXUIElementRef deepestElementAt(AXUIElementRef start, CGPoint p);
CF_RETURNS_RETAINED AXUIElementRef windowElementFor(AXUIElementRef el);
RGRect rgRectFromNS(NSRect r);

// native_hotkeys_darwin.m
void rgHotkeysSuspend(void);
void rgHotkeysResume(void);

// native_stackbadge_darwin.m
@interface RGStackBadgePanel : NSPanel
@end
extern RGStackBadgePanel *stackBadgePanel;
extern NSView *stackBadgeContent;
extern NSMutableArray *stackBadgeRowViews;

// native_footprint_darwin.m
@interface RGFootprintPanel : NSPanel
@end
@interface RGFootprintRootView : NSView
@end
void rgEnsureApplication(void);
extern RGFootprintPanel *footprintPanel;
extern RGFootprintRootView *footprintRoot;
extern NSView *footprintShadowView;
extern NSVisualEffectView *footprintEffect;
extern CAShapeLayer *footprintDecoration;

// native_statusmenu_darwin.m
RGRect rgTopLeftRect(NSRect frame);
bool rgWindowListEntry(uint32_t number, RGRect *bounds, int *layer, bool *onscreen);

#endif
