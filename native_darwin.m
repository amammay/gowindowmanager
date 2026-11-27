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

static void seterr(char *e, int n, const char *s) { if (n > 0) snprintf(e, n, "%s", s); }

// rgCopyUTF8Prefix writes the longest UTF-8 prefix of s, made of whole characters, that
// fits buf with its terminator. CFStringGetCString writes nothing when the whole string
// does not fit, so a long title would read as empty.
static void rgCopyUTF8Prefix(CFStringRef s, char *buf, int len) {
    if (!buf || len < 1) { return; }
    buf[0] = 0;
    if (!s) { return; }
    CFIndex used = 0;
    CFStringGetBytes(s, CFRangeMake(0, CFStringGetLength(s)), kCFStringEncodingUTF8, 0, false, (UInt8 *)buf, len - 1, &used);
    buf[used] = 0;
}

void rg_utf8_prefix_for_test(const char *text, char *out, int outLen) {
    if (!out || outLen < 1) { return; }
    out[0] = 0;
    CFStringRef s = text ? CFStringCreateWithCString(NULL, text, kCFStringEncodingUTF8) : NULL;
    if (!s) { return; }
    rgCopyUTF8Prefix(s, out, outLen);
    CFRelease(s);
}
static const char *accessibilityGuidance = "Accessibility access is not enabled. In System Settings > Privacy & Security, open Device Control and Data Access (called Accessibility on earlier versions), grant access, and retry.";
static RGRect convert(NSRect r, CGFloat top) { return (RGRect){r.origin.x, top - NSMaxY(r), r.size.width, r.size.height}; }
// readValue copies an attribute. A failed copy can still write a retained value (the
// soak in docs/native-validation.md found the focused application leaked this way), so
// it is released and *v is NULL whenever the read fails.
static bool readValue(AXUIElementRef el, CFStringRef attr, CFTypeRef *v) {
    *v = NULL;
    if (AXUIElementCopyAttributeValue(el, attr, v) == kAXErrorSuccess && *v) { return true; }
    if (*v) { CFRelease(*v); *v = NULL; }
    return false;
}
static bool readRect(AXUIElementRef win, NSRect *r) {
    CFTypeRef p = NULL, s = NULL;
    if (!readValue(win, kAXPositionAttribute, &p) || !readValue(win, kAXSizeAttribute, &s)) { if (p) CFRelease(p); if (s) CFRelease(s); return false; }
    CGPoint point; CGSize size;
    bool ok = CFGetTypeID(p) == AXValueGetTypeID() && CFGetTypeID(s) == AXValueGetTypeID() &&
        AXValueGetType((AXValueRef)p) == kAXValueCGPointType && AXValueGetType((AXValueRef)s) == kAXValueCGSizeType &&
        AXValueGetValue(p, kAXValueCGPointType, &point) && AXValueGetValue(s, kAXValueCGSizeType, &size);
    if (ok) *r = NSMakeRect(point.x, point.y, size.width, size.height);
    CFRelease(p); CFRelease(s); return ok;
}
static AXError put(AXUIElementRef win, CFStringRef attr, AXValueType type, void *p) {
    AXValueRef v = AXValueCreate(type, p); if (!v) return kAXErrorFailure;
    AXError e = AXUIElementSetAttributeValue(win, attr, v); CFRelease(v); return e;
}

// rgEnhancedUIScope is the AXEnhancedUserInterface state of one frame write, from
// rgEnhancedUIBegin to rgEnhancedUIEnd. Every frame write brackets its AX calls with
// it, as upstream's performFrameAdjustment does (Enhanced UI is the application's).
typedef struct { AXUIElementRef app; bool wasEnabled; bool restoreAfter; } rgEnhancedUIScope;
static void rgEnhancedUIBegin(AXUIElementRef win, bool restoreAfter, rgEnhancedUIScope *scope);
static void rgEnhancedUIEnd(rgEnhancedUIScope *scope);

int rg_displays(RGRect *frames, RGRect *visible, double *topInsets, int cap, int *primary, char *err, int errlen) {
    @autoreleasepool {
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count || screens.count > cap) { seterr(err, errlen, "unsupported display count"); return -1; }
        CGFloat top = NSMaxY(screens[0].frame); *primary = 0;
        for (NSUInteger i=0; i<screens.count; i++) {
            frames[i] = convert(screens[i].frame, top);
            visible[i] = convert(screens[i].visibleFrame, top);
            topInsets[i] = 0;
            if (@available(macOS 12.0, *)) {
                topInsets[i] = screens[i].safeAreaInsets.top;
            }
        }
        return (int)screens.count;
    }
}

void rg_dock_info(RGRect *frame, bool *available, bool *autohide) {
    @autoreleasepool {
        if (frame) { *frame = (RGRect){0, 0, 0, 0}; }
        if (available) { *available = false; }
        if (autohide) {
            Boolean keyExists = false;
            Boolean value = CFPreferencesGetAppBooleanValue(CFSTR("autohide"), CFSTR("com.apple.dock"), &keyExists);
            *autohide = keyExists && value;
        }
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!frame || !available || !screens.count) { return; }
        NSRunningApplication *dock = [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.dock"].firstObject;
        if (!dock) { return; }
        AXUIElementRef app = AXUIElementCreateApplication(dock.processIdentifier);
        if (!app) { return; }
        // Bound every call so a stalled Dock cannot hold up a placement.
        AXUIElementSetMessagingTimeout(app, 0.1);
        CFTypeRef children = NULL;
        bool found = false;
        if (AXUIElementCopyAttributeValue(app, kAXChildrenAttribute, &children) == kAXErrorSuccess && children) {
            CFArrayRef array = (CFArrayRef)children;
            for (CFIndex i = 0; i < CFArrayGetCount(array) && !found; i++) {
                AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(array, i);
                CFTypeRef role = NULL;
                if (AXUIElementCopyAttributeValue(child, kAXRoleAttribute, &role) != kAXErrorSuccess || !role) { continue; }
                if (CFEqual(role, kAXListRole)) {
                    AXUIElementSetMessagingTimeout(child, 0.1);
                    NSRect listFrame;
                    if (readRect(child, &listFrame)) {
                        // Accessibility positions already use the top-left global
                        // space that rg_displays converts NSScreen frames into, so
                        // the list frame is written as it is.
                        *frame = (RGRect){listFrame.origin.x, listFrame.origin.y, listFrame.size.width, listFrame.size.height};
                        found = true;
                    }
                }
                CFRelease(role);
            }
            CFRelease(children);
        }
        CFRelease(app);
        *available = found;
    }
}

int rg_cursor_location(double *x, double *y) {
    @autoreleasepool {
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count) return -1;
        CGFloat top = NSMaxY(screens[0].frame);
        NSPoint loc = [NSEvent mouseLocation];
        RGRect point = convert(NSMakeRect(loc.x, loc.y, 0, 0), top);
        *x = point.x; *y = point.y;
        return 0;
    }
}

int rg_warp_cursor(double x, double y) {
    // Display frames are already in the global top-left-origin space that
    // CGWarpMouseCursorPosition expects, so the point needs no conversion.
    return CGWarpMouseCursorPosition(CGPointMake(x, y)) == kCGErrorSuccess ? 0 : -1;
}

int rg_screens_have_separate_spaces(void) {
    @autoreleasepool {
        return [NSScreen screensHaveSeparateSpaces] ? 1 : 0;
    }
}

int rg_mission_control_active(void) {
    @autoreleasepool {
        NSArray<NSRunningApplication *> *docks = [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.dock"];
        NSRunningApplication *dock = docks.firstObject;
        if (!dock) return 0;
        AXUIElementRef app = AXUIElementCreateApplication(dock.processIdentifier);
        if (!app) return 0;
        // Bound each Accessibility call so a stalled Dock cannot block a keypress.
        AXUIElementSetMessagingTimeout(app, 0.05f);
        CFTypeRef children = NULL;
        int active = 0;
        if (readValue(app, kAXChildrenAttribute, &children) && CFGetTypeID(children) == CFArrayGetTypeID()) {
            CFArrayRef list = (CFArrayRef)children;
            for (CFIndex i = 0; i < CFArrayGetCount(list) && !active; i++) {
                AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(list, i);
                CFTypeRef role = NULL, identifier = NULL;
                if (readValue(child, kAXRoleAttribute, &role) && CFGetTypeID(role) == CFStringGetTypeID() && CFEqual(role, kAXGroupRole) &&
                    readValue(child, kAXIdentifierAttribute, &identifier) && CFGetTypeID(identifier) == CFStringGetTypeID() && CFEqual(identifier, CFSTR("mc"))) {
                    active = 1;
                }
                if (identifier) CFRelease(identifier);
                if (role) CFRelease(role);
            }
        }
        if (children) CFRelease(children);
        CFRelease(app);
        return active;
    }
}

int rg_frontmost_bundle_id(char *bundleID, int bundleIDLen, bool *available, bool useAccessibility) {
    @autoreleasepool {
        if (!bundleID || bundleIDLen < 1 || !available) return -1;
        bundleID[0] = '\0';
        *available = false;
        // NSWorkspace.frontmostApplication is refreshed by notifications that this
        // thread's Carbon event pump does not deliver, so it goes stale. The
        // system-wide focused application is read through Accessibility when
        // useAccessibility is set (the listener). A one-shot process reads
        // NSWorkspace, which is current in a fresh process.
        NSRunningApplication *app = nil;
        if (useAccessibility) {
            pid_t pid = 0;
            AXUIElementRef system = AXUIElementCreateSystemWide();
            AXUIElementSetMessagingTimeout(system, 0.1f);
            AXUIElementRef focusedApp = NULL;
            AXError axErr = AXUIElementCopyAttributeValue(system, kAXFocusedApplicationAttribute, (CFTypeRef *)&focusedApp);
            CFRelease(system);
            if (axErr == kAXErrorSuccess && focusedApp) {
                if (AXUIElementGetPid(focusedApp, &pid) != kAXErrorSuccess) pid = 0;
            }
            if (focusedApp) CFRelease(focusedApp);
            // Some applications (Chrome) fail this request with
            // kAXErrorCannotComplete. The owner of the frontmost on-screen
            // layer-0 window is used then; it is wrong only when the frontmost
            // application has no window.
            if (pid <= 0) {
                CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
                if (list) {
                    for (NSDictionary *info in (__bridge NSArray *)list) {
                        if ([info[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
                        pid_t owner = [info[(__bridge NSString *)kCGWindowOwnerPID] intValue];
                        if (owner > 0 && owner != getpid()) { pid = owner; break; }
                    }
                    CFRelease(list);
                }
            }
            if (pid > 0) app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        } else {
            app = NSWorkspace.sharedWorkspace.frontmostApplication;
        }
        NSString *identifier = app.bundleIdentifier;
        if (!identifier) return 0;
        const char *utf8 = identifier.UTF8String;
        size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
        if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
            memcpy(bundleID, utf8, needed + 1);
            *available = true;
        }
        return 0;
    }
}

int rg_focused_failure(int axError, char *err, int errlen) {
    switch ((AXError)axError) {
    // The application answered and has no focused window to report.
    case kAXErrorSuccess:
    case kAXErrorNoValue:
    case kAXErrorAttributeUnsupported: seterr(err, errlen, "frontmost application has no focused Accessibility window"); return RG_FOCUSED_NO_WINDOW;
    case kAXErrorAPIDisabled: seterr(err, errlen, accessibilityGuidance); return RG_FOCUSED_NOT_AUTHORIZED;
    case kAXErrorCannotComplete: seterr(err, errlen, "frontmost application did not answer Accessibility requests (it may be busy or not scriptable)"); break;
    case kAXErrorInvalidUIElement: seterr(err, errlen, "frontmost application's Accessibility element is no longer valid (the application may have quit)"); break;
    default:
        if (errlen > 0) snprintf(err, errlen, "could not read the frontmost application's focused window (AX error %d)", axError);
        break;
    }
    return RG_FOCUSED_FAILED;
}

int rg_focused_open(RGRect *out, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID, char *err, int errlen) {
    @autoreleasepool {
        if (!bundleID || bundleIDLen < 1 || !bundleIDAvailable || !processID) { seterr(err, errlen, "invalid bundle identifier output buffer"); return RG_FOCUSED_FAILED; }
        bundleID[0] = '\0';
        *bundleIDAvailable = false;
        if (!AXIsProcessTrusted()) { seterr(err, errlen, accessibilityGuidance); return RG_FOCUSED_NOT_AUTHORIZED; }
        NSRunningApplication *app = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!app) { seterr(err, errlen, "could not identify the frontmost application"); return RG_FOCUSED_NO_WINDOW; }
        NSString *identifier = app.bundleIdentifier;
        if (identifier) {
            const char *utf8 = identifier.UTF8String;
            size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
            if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
                memcpy(bundleID, utf8, needed + 1);
                *bundleIDAvailable = true;
            }
        }
        AXUIElementRef appEl = AXUIElementCreateApplication(app.processIdentifier), win = NULL;
        AXError focusErr = AXUIElementCopyAttributeValue(appEl, kAXFocusedWindowAttribute, (CFTypeRef *)&win);
        if (focusErr != kAXErrorSuccess || !win) {
            win = NULL;
            // Upstream getFrontWindowElement: the application's focused window, then its
            // first window, then the window of the system-wide focused element.
            CFTypeRef list = NULL;
            if (AXUIElementCopyAttributeValue(appEl, kAXWindowsAttribute, &list) == kAXErrorSuccess && list) {
                if (CFGetTypeID(list) == CFArrayGetTypeID() && CFArrayGetCount((CFArrayRef)list) > 0) {
                    CFTypeRef first = CFArrayGetValueAtIndex((CFArrayRef)list, 0);
                    if (first && CFGetTypeID(first) == AXUIElementGetTypeID()) win = (AXUIElementRef)CFRetain(first);
                }
                CFRelease(list);
            }
            if (!win && focusErr != kAXErrorAPIDisabled && focusErr != kAXErrorCannotComplete) {
                AXUIElementRef system = AXUIElementCreateSystemWide();
                CFTypeRef focusedEl = NULL;
                if (AXUIElementCopyAttributeValue(system, kAXFocusedUIElementAttribute, &focusedEl) == kAXErrorSuccess && focusedEl) {
                    CFTypeRef owner = NULL;
                    if (CFGetTypeID(focusedEl) == AXUIElementGetTypeID() &&
                        AXUIElementCopyAttributeValue((AXUIElementRef)focusedEl, kAXWindowAttribute, &owner) == kAXErrorSuccess && owner &&
                        CFGetTypeID(owner) == AXUIElementGetTypeID()) {
                        pid_t ownerPid = 0;
                        if (AXUIElementGetPid((AXUIElementRef)owner, &ownerPid) == kAXErrorSuccess && ownerPid == app.processIdentifier) { win = (AXUIElementRef)owner; owner = NULL; }
                    }
                    if (owner) CFRelease(owner);
                    CFRelease(focusedEl);
                }
                CFRelease(system);
            }
        }
        CFRelease(appEl);
        if (!win) return rg_focused_failure(focusErr, err, errlen);
        NSRect original;
        if (!readRect(win,&original)) { CFRelease(win); seterr(err,errlen,"focused window position and size are not readable"); return RG_FOCUSED_FAILED; }
        out->x=original.origin.x; out->y=original.origin.y; out->w=original.size.width; out->h=original.size.height;
        *processID = (int)app.processIdentifier;
        *handle=(void *)win; // CopyAttributeValue returned a retained reference.
        return 0;
    }
}

int rg_focused_apply(void *handle, RGRect target, bool restoreEnhancedUI, bool sizeFirst, RGRect *actualOut, char *err, int errlen) {
    @autoreleasepool {
        AXUIElementRef win=(__bridge AXUIElementRef)handle;
        NSRect wanted=NSMakeRect(target.x,target.y,target.w,target.h);
        CGPoint p=wanted.origin; CGSize s=wanted.size;
        AXError e1=kAXErrorFailure,e2=kAXErrorFailure,e3=kAXErrorFailure;
        NSRect actual=NSZeroRect; bool readable=false;
        rgEnhancedUIScope enhanced;
        rgEnhancedUIBegin(win, restoreEnhancedUI, &enhanced);
        for (int attempt=0; attempt<2; attempt++) {
            // Size first, position, size: upstream's sizeFirst order. Position first, size: upstream's
            // other order, which leaves a window that is already on screen from overflowing while it moves.
            // The position-first order makes two writes, so e3 repeats e2.
            if (sizeFirst) {
                e1=put(win,kAXSizeAttribute,kAXValueCGSizeType,&s);
                e2=put(win,kAXPositionAttribute,kAXValueCGPointType,&p);
                e3=put(win,kAXSizeAttribute,kAXValueCGSizeType,&s);
            } else {
                e1=put(win,kAXPositionAttribute,kAXValueCGPointType,&p);
                e2=put(win,kAXSizeAttribute,kAXValueCGSizeType,&s);
                e3=e2;
            }
            readable=readRect(win,&actual);
            if (readable && fabs(NSMinX(actual)-NSMinX(wanted))<=2 && fabs(NSMinY(actual)-NSMinY(wanted))<=2 && fabs(actual.size.width-wanted.size.width)<=2 && fabs(actual.size.height-wanted.size.height)<=2) break;
        }
        rgEnhancedUIEnd(&enhanced);
        if (!readable) { seterr(err,errlen,"window placement was requested but its resulting frame could not be verified"); return -1; }
        if (fabs(NSMinX(actual)-NSMinX(wanted))>2 || fabs(NSMinY(actual)-NSMinY(wanted))>2 || fabs(actual.size.width-wanted.size.width)>2 || fabs(actual.size.height-wanted.size.height)>2) {
            if (actualOut) *actualOut = (RGRect){actual.origin.x, actual.origin.y, actual.size.width, actual.size.height};
            snprintf(err,errlen,"window manager constrained placement (AX errors %d/%d/%d; actual frame differs from requested)",(int)e1,(int)e2,(int)e3); return -2;
        }
        if (actualOut) *actualOut = (RGRect){actual.origin.x, actual.origin.y, actual.size.width, actual.size.height};
        return 0;
    }
}
void rg_focused_close(void *handle) { if (handle) CFRelease((CFTypeRef)handle); }
bool rg_focused_equal(void *a, void *b) { return a && b && CFEqual((CFTypeRef)a, (CFTypeRef)b); }

static bool axBoolValue(AXUIElementRef element, CFStringRef attribute, bool *value) {
    CFTypeRef raw = NULL;
    if (!readValue(element, attribute, &raw)) return false;
    bool ok = CFGetTypeID(raw) == CFBooleanGetTypeID();
    if (ok) *value = CFBooleanGetValue((CFBooleanRef)raw);
    CFRelease(raw);
    return ok;
}

// rgEnhancedUIAttribute is upstream's enhancedUserInterface attribute, which is set
// on the application element.
static CFStringRef rgEnhancedUIAttribute(void) { return CFSTR("AXEnhancedUserInterface"); }

static void rgSetEnhancedUI(AXUIElementRef app, bool enabled) {
    AXUIElementSetAttributeValue(app, rgEnhancedUIAttribute(), enabled ? kCFBooleanTrue : kCFBooleanFalse);
}

// rgEnhancedUIBegin ports upstream beginWindowAdjustment for the application that owns
// win. It reads AXEnhancedUserInterface right before the write. When the read is true
// it writes false, and the matching rgEnhancedUIEnd writes true again when restoreAfter
// is set. A read that is not a boolean writes nothing and restores nothing, as nil does
// upstream. The decision to restore comes from Go (currentEnhancedUIMode), since it
// depends on the bundle identifier, which is not read here.
static void rgEnhancedUIBegin(AXUIElementRef win, bool restoreAfter, rgEnhancedUIScope *scope) {
    scope->app = NULL;
    scope->wasEnabled = false;
    scope->restoreAfter = restoreAfter;
    pid_t pid = 0;
    if (AXUIElementGetPid(win, &pid) != kAXErrorSuccess || pid <= 0) return;
    scope->app = AXUIElementCreateApplication(pid);
    bool enabled = false;
    if (scope->app && axBoolValue(scope->app, rgEnhancedUIAttribute(), &enabled) && enabled) {
        scope->wasEnabled = true;
        rgSetEnhancedUI(scope->app, false);
    }
}

static void rgEnhancedUIEnd(rgEnhancedUIScope *scope) {
    if (!scope->app) return;
    if (scope->wasEnabled && scope->restoreAfter) rgSetEnhancedUI(scope->app, true);
    CFRelease(scope->app);
    scope->app = NULL;
}

// rg_enhanced_ui_set writes AXEnhancedUserInterface of a process, as upstream's
// ApplicationToggle does on activation. Returns 0 on success and -1 otherwise.
int rg_enhanced_ui_set(int processID, bool enabled, char *err, int errlen) {
    @autoreleasepool {
        if (processID <= 0) { seterr(err, errlen, "application is not available"); return -1; }
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)processID);
        if (!app) { seterr(err, errlen, "could not open the application"); return -1; }
        AXError e = AXUIElementSetAttributeValue(app, rgEnhancedUIAttribute(), enabled ? kCFBooleanTrue : kCFBooleanFalse);
        CFRelease(app);
        if (e != kAXErrorSuccess) { if (errlen > 0) snprintf(err, errlen, "could not set AXEnhancedUserInterface (AX error %d)", (int)e); return -1; }
        return 0;
    }
}

// Window animation element (upstream WindowAnimationElement). The raw calls below take a
// retained window handle, as rg_focused_open returns one, and return the AXError of the
// call (kAXErrorSuccess is 0). The animator owns its own retained handle, so a history
// window can close while an animation runs.
static AXError rgCopyAXValue(AXUIElementRef el, CFStringRef attr, AXValueType type, void *out) {
    CFTypeRef raw = NULL;
    AXError e = AXUIElementCopyAttributeValue(el, attr, &raw);
    if (e != kAXErrorSuccess) return e;
    bool ok = raw && CFGetTypeID(raw) == AXValueGetTypeID() && AXValueGetValue((AXValueRef)raw, type, out);
    if (raw) CFRelease(raw);
    return ok ? kAXErrorSuccess : kAXErrorFailure;
}

int rg_window_position_read(void *handle, double *x, double *y) {
    @autoreleasepool {
        if (!handle || !x || !y) return kAXErrorIllegalArgument;
        CGPoint p = CGPointZero;
        AXError e = rgCopyAXValue((__bridge AXUIElementRef)handle, kAXPositionAttribute, kAXValueCGPointType, &p);
        *x = p.x; *y = p.y;
        return e;
    }
}

int rg_window_size_read(void *handle, double *w, double *h) {
    @autoreleasepool {
        if (!handle || !w || !h) return kAXErrorIllegalArgument;
        CGSize s = CGSizeZero;
        AXError e = rgCopyAXValue((__bridge AXUIElementRef)handle, kAXSizeAttribute, kAXValueCGSizeType, &s);
        *w = s.width; *h = s.height;
        return e;
    }
}

// rg_window_geometry_read reads the position and size in one multiple-attribute call,
// and falls back to two reads when that call does not return both values.
int rg_window_geometry_read(void *handle, RGRect *out) {
    @autoreleasepool {
        if (!handle || !out) return kAXErrorIllegalArgument;
        AXUIElementRef win = (__bridge AXUIElementRef)handle;
        CFArrayRef values = NULL;
        NSArray *keys = @[(__bridge NSString *)kAXPositionAttribute, (__bridge NSString *)kAXSizeAttribute];
        CGPoint p = CGPointZero; CGSize s = CGSizeZero;
        bool got = AXUIElementCopyMultipleAttributeValues(win, (__bridge CFArrayRef)keys, 0, &values) == kAXErrorSuccess
            && values && CFArrayGetCount(values) == 2;
        if (got) {
            CFTypeRef pv = CFArrayGetValueAtIndex(values, 0), sv = CFArrayGetValueAtIndex(values, 1);
            got = pv && sv && CFGetTypeID(pv) == AXValueGetTypeID() && CFGetTypeID(sv) == AXValueGetTypeID()
                && AXValueGetValue((AXValueRef)pv, kAXValueCGPointType, &p)
                && AXValueGetValue((AXValueRef)sv, kAXValueCGSizeType, &s);
        }
        if (values) CFRelease(values);
        if (!got) {
            AXError e = rgCopyAXValue(win, kAXPositionAttribute, kAXValueCGPointType, &p);
            if (e != kAXErrorSuccess) return e;
            e = rgCopyAXValue(win, kAXSizeAttribute, kAXValueCGSizeType, &s);
            if (e != kAXErrorSuccess) return e;
        }
        *out = (RGRect){p.x, p.y, s.width, s.height};
        return kAXErrorSuccess;
    }
}

int rg_window_write_position(void *handle, double x, double y) {
    @autoreleasepool {
        if (!handle) return kAXErrorIllegalArgument;
        CGPoint p = CGPointMake(x, y);
        return put((__bridge AXUIElementRef)handle, kAXPositionAttribute, kAXValueCGPointType, &p);
    }
}

int rg_window_write_size(void *handle, double w, double h) {
    @autoreleasepool {
        if (!handle) return kAXErrorIllegalArgument;
        CGSize s = CGSizeMake(w, h);
        return put((__bridge AXUIElementRef)handle, kAXSizeAttribute, kAXValueCGSizeType, &s);
    }
}

// rg_window_fullscreen_read writes AXFullScreen. It returns the AXError of the read, and
// the value is false unless the read succeeds with a boolean.
int rg_window_fullscreen_read(void *handle, bool *fullScreen) {
    @autoreleasepool {
        if (!handle || !fullScreen) return kAXErrorIllegalArgument;
        *fullScreen = false;
        CFTypeRef raw = NULL;
        AXError e = AXUIElementCopyAttributeValue((__bridge AXUIElementRef)handle, CFSTR("AXFullScreen"), &raw);
        if (e != kAXErrorSuccess) return e;
        if (raw && CFGetTypeID(raw) == CFBooleanGetTypeID()) *fullScreen = CFBooleanGetValue((CFBooleanRef)raw);
        if (raw) CFRelease(raw);
        return kAXErrorSuccess;
    }
}

void rg_window_set_timeout(void *handle, double seconds) {
    if (handle) AXUIElementSetMessagingTimeout((__bridge AXUIElementRef)handle, (float)seconds);
}

// rg_window_adjust_begin starts the Enhanced UI bracket of an animation (upstream
// beginAnimatedAdjustment) for the window's application, and returns the scope that
// rg_window_adjust_end closes. It returns NULL when the scope cannot be allocated.
void *rg_window_adjust_begin(void *handle, bool restoreAfter) {
    if (!handle) return NULL;
    rgEnhancedUIScope *scope = calloc(1, sizeof(*scope));
    if (!scope) return NULL;
    rgEnhancedUIBegin((__bridge AXUIElementRef)handle, restoreAfter, scope);
    return scope;
}

void rg_window_adjust_end(void *scope) {
    if (!scope) return;
    rgEnhancedUIEnd((rgEnhancedUIScope *)scope);
    free(scope);
}

// rg_reduce_motion_enabled reports the Reduce Motion display setting.
bool rg_reduce_motion_enabled(void) {
    @autoreleasepool { return NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion; }
}

// rg_builtin_assistive_enabled reports 1 when VoiceOver or Switch Control is enabled.
int rg_builtin_assistive_enabled(void) {
    @autoreleasepool {
        NSWorkspace *workspace = NSWorkspace.sharedWorkspace;
        return workspace.isVoiceOverEnabled || workspace.isSwitchControlEnabled ? 1 : 0;
    }
}

// eligibleWindow reports whether an Accessibility window is eligible for the
// multi-window actions, following upstream's MultiWindowManager.windowsOnScreen:
// the role must be AXWindow, the window must not be minimized, and its subrole
// must not be AXSystemDialog (a missing subrole is allowed, and so is AXDialog or
// AXFloatingWindow). The application's AXHidden state is checked once per
// application by appendEligibleWindows, as upstream reads it from the application
// element rather than from each window.
//
// Two deliberate differences from upstream are kept. A full-screen window is
// rejected because writes to it either fail or pull it out of its Space. A window
// without a readable positive frame is rejected because it cannot be planned.
static bool eligibleWindow(AXUIElementRef window, NSRect *frame) {
    CFTypeRef role = NULL, subrole = NULL;
    bool roleOK = readValue(window, kAXRoleAttribute, &role) && CFEqual(role, kAXWindowRole);
    if (role) CFRelease(role);
    if (!roleOK) return false;
    bool systemDialog = readValue(window, kAXSubroleAttribute, &subrole) && CFEqual(subrole, CFSTR("AXSystemDialog"));
    if (subrole) CFRelease(subrole);
    if (systemDialog) return false;
    bool flag = false;
    if (axBoolValue(window, kAXMinimizedAttribute, &flag) && flag) return false;
    // Deliberate difference from upstream: full-screen windows are left out.
    if (axBoolValue(window, CFSTR("AXFullScreen"), &flag) && flag) return false;
    // Deliberate difference from upstream: a window without a readable positive frame is left out.
    return readRect(window, frame) && frame->size.width > 0 && frame->size.height > 0;
}

// unfilteredWindow is the reverse-all candidate test. Upstream's ReverseAllManager
// mirrors every window of the on-screen applications and applies none of the
// eligibility checks (role, minimized, system dialog, hidden application). Two
// deliberate differences are kept: a full-screen window is left out, as in
// eligibleWindow, and so is a window without a readable positive frame.
static bool unfilteredWindow(AXUIElementRef window, NSRect *frame) {
    bool flag = false;
    if (axBoolValue(window, CFSTR("AXFullScreen"), &flag) && flag) return false;
    return readRect(window, frame) && frame->size.width > 0 && frame->size.height > 0;
}

// applicationHidden reports whether the application's AXHidden attribute is true.
// Upstream reads this from the application element. If the read fails, the
// application is treated as not hidden.
static bool applicationHidden(int processID) {
    AXUIElementRef app = AXUIElementCreateApplication((pid_t)processID);
    if (!app) return false;
    bool flag = false;
    bool hidden = axBoolValue(app, CFSTR("AXHidden"), &flag) && flag;
    CFRelease(app);
    return hidden;
}

// appendEligibleWindows retains and appends every eligible element of elements
// to the growing record array. A hidden application contributes no windows. It
// returns false when the array cannot grow; the records already appended remain
// owned by the caller.
static bool appendEligibleWindows(CFArrayRef elements, int processID, bool unfiltered, RGWindowInfo **windows, size_t *count, size_t *capacity) {
    if (!unfiltered && applicationHidden(processID)) return true;
    CFIndex elementCount = CFArrayGetCount(elements);
    for (CFIndex i = 0; i < elementCount; i++) {
        AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
        if (!window || CFGetTypeID(window) != AXUIElementGetTypeID()) continue;
        NSRect frame;
        if (!(unfiltered ? unfilteredWindow(window, &frame) : eligibleWindow(window, &frame))) continue;
        if (*count == *capacity) {
            size_t next = *capacity ? *capacity * 2 : 8;
            if (next > SIZE_MAX / sizeof(RGWindowInfo) || next > INT_MAX) return false;
            RGWindowInfo *grown = realloc(*windows, next * sizeof(RGWindowInfo));
            if (!grown) return false;
            *windows = grown;
            *capacity = next;
        }
        CFRetain(window);
        (*windows)[*count] = (RGWindowInfo){(void *)window, {frame.origin.x, frame.origin.y, frame.size.width, frame.size.height}, processID};
        (*count)++;
    }
    return true;
}

static void releaseWindowRecords(RGWindowInfo *windows, size_t count) {
    for (size_t i = 0; i < count; i++) if (windows[i].handle) CFRelease((CFTypeRef)windows[i].handle);
    free(windows);
}

int rg_app_windows_open(int processID, RGWindowInfo **outWindows, int *outCount, char *err, int errlen) {
    @autoreleasepool {
        if (!outWindows || !outCount || processID <= 0) { seterr(err, errlen, "invalid application window enumeration request"); return -1; }
        *outWindows = NULL; *outCount = 0;
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)processID);
        if (!app) { seterr(err, errlen, "could not open focused application Accessibility object"); return -1; }
        CFTypeRef rawWindows = NULL;
        if (!readValue(app, kAXWindowsAttribute, &rawWindows) || CFGetTypeID(rawWindows) != CFArrayGetTypeID()) {
            if (rawWindows) CFRelease(rawWindows);
            CFRelease(app);
            seterr(err, errlen, "focused application window list is unavailable");
            return -1;
        }
        CFArrayRef elements = (CFArrayRef)rawWindows;
        RGWindowInfo *windows = NULL;
        size_t count = 0, capacity = 0;
        bool ok = appendEligibleWindows(elements, processID, false, &windows, &count, &capacity);
        CFRelease(elements); CFRelease(app);
        if (!ok) {
            releaseWindowRecords(windows, count);
            seterr(err, errlen, "could not allocate focused application window records");
            return -1;
        }
        *outWindows = windows; *outCount = (int)count;
        return 0;
    }
}

// rgExcludedOwnerName reports the owner names that upstream's getAllWindowElements leaves out.
static bool rgExcludedOwnerName(NSString *name) {
    return [name isEqualToString:@"Dock"] || [name isEqualToString:@"WindowManager"] || [name isEqualToString:@"Notification Center"];
}

// rgOnScreenWindowOwnerPIDs lists the unique process identifiers that own at least one
// on-screen window, of any layer, in order of first appearance front to back, as upstream's
// getAllWindowElements does. An owner named by rgExcludedOwnerName is left out. A window
// without an owner name counts as the empty name, which is kept. An owner whose process
// identifier is not positive is skipped.
static NSArray<NSNumber *> *rgOnScreenWindowOwnerPIDs(void) {
    NSMutableArray<NSNumber *> *pids = [NSMutableArray array];
    CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
    if (!list) return pids;
    NSMutableSet<NSNumber *> *seen = [NSMutableSet set];
    CFIndex total = CFArrayGetCount(list);
    for (CFIndex i = 0; i < total; i++) {
        NSDictionary *info = (__bridge NSDictionary *)CFArrayGetValueAtIndex(list, i);
        if (![info isKindOfClass:[NSDictionary class]]) continue;
        NSString *name = info[(__bridge NSString *)kCGWindowOwnerName];
        if (![name isKindOfClass:[NSString class]]) name = @"";
        if (rgExcludedOwnerName(name)) continue;
        NSNumber *pid = info[(__bridge NSString *)kCGWindowOwnerPID];
        if (![pid isKindOfClass:[NSNumber class]] || pid.intValue <= 0) continue;
        if ([seen containsObject:pid]) continue;
        [seen addObject:pid];
        [pids addObject:pid];
    }
    CFRelease(list);
    return pids;
}

int rg_all_windows_open(bool unfiltered, RGWindowInfo **outWindows, int *outCount, char *err, int errlen) {
    @autoreleasepool {
        if (!outWindows || !outCount) { seterr(err, errlen, "invalid window enumeration request"); return -1; }
        *outWindows = NULL; *outCount = 0;
        if (!AXIsProcessTrusted()) { seterr(err, errlen, accessibilityGuidance); return -1; }
        RGWindowInfo *windows = NULL;
        size_t count = 0, capacity = 0;
        for (NSNumber *pidNumber in rgOnScreenWindowOwnerPIDs()) {
            pid_t pid = (pid_t)pidNumber.intValue;
            AXUIElementRef appEl = AXUIElementCreateApplication(pid);
            CFTypeRef rawWindows = NULL;
            bool listed = appEl && readValue(appEl, kAXWindowsAttribute, &rawWindows) && CFGetTypeID(rawWindows) == CFArrayGetTypeID();
            if (appEl) CFRelease(appEl);
            if (!listed) { if (rawWindows) CFRelease(rawWindows); continue; }
            bool ok = appendEligibleWindows((CFArrayRef)rawWindows, (int)pid, unfiltered, &windows, &count, &capacity);
            CFRelease(rawWindows);
            if (!ok) {
                releaseWindowRecords(windows, count);
                seterr(err, errlen, "could not allocate window records for all applications");
                return -1;
            }
        }
        *outWindows = windows; *outCount = (int)count;
        return 0;
    }
}

int rg_process_launch_time(int pid, double *out) {
    @autoreleasepool {
        if (pid <= 0 || !out) return -1;
        struct proc_bsdinfo info;
        int size = (int)sizeof(info);
        if (proc_pidinfo(pid, PROC_PIDTBSDINFO, 0, &info, size) == size) {
            *out = (double)info.pbi_start_tvsec + (double)info.pbi_start_tvusec / 1000000.0;
            return 0;
        }
        NSDate *launched = [NSRunningApplication runningApplicationWithProcessIdentifier:pid].launchDate;
        if (!launched) return -1;
        *out = launched.timeIntervalSince1970;
        return 0;
    }
}

// rgText converts text for display. A NULL or non-UTF-8 argument has no NSString,
// and AppKit raises on nil, so it shows as empty.
static NSString *rgText(const char *text) {
    NSString *string = text ? [NSString stringWithUTF8String:text] : nil;
    return string ?: @"";
}

int rg_localized_standard_compare(const char *a, const char *b) {
    @autoreleasepool {
        NSComparisonResult order = [rgText(a) localizedStandardCompare:rgText(b)];
        if (order == NSOrderedAscending) return -1;
        if (order == NSOrderedDescending) return 1;
        return 0;
    }
}

int rg_running_app_pid(const char *bundleID, int *pid) {
    @autoreleasepool {
        if (!bundleID || !pid) return -1;
        *pid = 0;
        NSString *identifier = [NSString stringWithUTF8String:bundleID];
        if (!identifier) return -1;
        NSRunningApplication *app = [NSRunningApplication runningApplicationsWithBundleIdentifier:identifier].firstObject;
        if (!app || app.processIdentifier <= 0) return 0;
        *pid = (int)app.processIdentifier;
        return 1;
    }
}

// rg_window_bring_to_front ports upstream's AccessibilityElement.bringToFront: the
// window is set as its application's main window (AXMain) when it is not already,
// and the application is activated when it is not already active. A failed AXMain
// set is reported, but the activation still runs; a missing owning process is
// reported too.
int rg_window_bring_to_front(void *handle, char *err, int errlen) {
    @autoreleasepool {
        if (!handle) { seterr(err, errlen, "window is not available to bring to front"); return -1; }
        AXUIElementRef window = (AXUIElementRef)handle;
        bool isMain = false;
        AXError setErr = kAXErrorSuccess;
        if (!axBoolValue(window, kAXMainAttribute, &isMain) || !isMain) {
            setErr = AXUIElementSetAttributeValue(window, kAXMainAttribute, kCFBooleanTrue);
        }
        pid_t pid = 0;
        AXError pidErr = AXUIElementGetPid(window, &pid);
        if (pidErr == kAXErrorSuccess && pid > 0) {
            NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
            if (app && !app.isActive) [app activateWithOptions:0];
        }
        if (setErr != kAXErrorSuccess) { if (errlen > 0) snprintf(err, errlen, "window could not be set as its app's main window (AX error %d)", (int)setErr); return -1; }
        if (pidErr != kAXErrorSuccess || pid <= 0) { seterr(err, errlen, "window has no owning process to activate"); return -1; }
        return 0;
    }
}

void rg_app_windows_records_free(RGWindowInfo *windows) { free(windows); }

// The private Accessibility call that maps a window element to its CGWindowID.
// Upstream uses it too; there is no public equivalent.
extern AXError _AXUIElementGetWindow(AXUIElementRef element, CGWindowID *windowID);

static bool readCGSizeValue(AXUIElementRef el, CFStringRef attr, CGSize *size) {
    CFTypeRef v = NULL;
    bool ok = readValue(el, attr, &v) && CFGetTypeID(v) == AXValueGetTypeID() &&
        AXValueGetType((AXValueRef)v) == kAXValueCGSizeType && AXValueGetValue((AXValueRef)v, kAXValueCGSizeType, size);
    if (v) CFRelease(v);
    return ok;
}

static void readWindowTraits(AXUIElementRef win, RGWindowTraits *t) {
    Boolean settable = false;
    t->resizable = AXUIElementIsAttributeSettable(win, kAXSizeAttribute, &settable) != kAXErrorSuccess || settable;
    CGSize minimum = CGSizeMake(0, 0);
    t->hasMinimumSize = readCGSizeValue(win, CFSTR("AXMinSize"), &minimum) || readCGSizeValue(win, CFSTR("AXMinimumSize"), &minimum);
    t->minWidth = minimum.width;
    t->minHeight = minimum.height;
    CFTypeRef subrole = NULL;
    t->systemDialog = readValue(win, kAXSubroleAttribute, &subrole) && CFEqual(subrole, CFSTR("AXSystemDialog"));
    if (subrole) CFRelease(subrole);
}

int rg_window_traits(void *handle, RGWindowTraits *out) {
    @autoreleasepool {
        if (!handle || !out) return -1;
        readWindowTraits((__bridge AXUIElementRef)handle, out);
        return 0;
    }
}

// coopWindowRecord fills record for an eligible window: an AXWindow that is neither
// minimized nor full screen and has a readable frame. The record's handle is not set.
static bool coopWindowRecord(AXUIElementRef window, RGCoopWindow *record) {
    CFTypeRef role = NULL;
    bool isWindow = readValue(window, kAXRoleAttribute, &role) && CFEqual(role, kAXWindowRole);
    if (role) CFRelease(role);
    if (!isWindow) return false;
    bool flag = false;
    if (axBoolValue(window, kAXMinimizedAttribute, &flag) && flag) return false;
    if (axBoolValue(window, CFSTR("AXFullScreen"), &flag) && flag) return false;
    NSRect frame;
    if (!readRect(window, &frame)) return false;
    CGWindowID windowID = 0;
    record->windowID = _AXUIElementGetWindow(window, &windowID) == kAXErrorSuccess ? (uint32_t)windowID : 0;
    record->frame = (RGRect){frame.origin.x, frame.origin.y, frame.size.width, frame.size.height};
    readWindowTraits(window, &record->traits);
    return true;
}

static void releaseCoopRecords(RGCoopWindow *windows, size_t count) {
    for (size_t i = 0; i < count; i++) if (windows[i].handle) CFRelease((CFTypeRef)windows[i].handle);
    free(windows);
}

int rg_coop_windows_open(RGCoopWindow **outWindows, int *outCount, char *err, int errlen) {
    @autoreleasepool {
        if (!outWindows || !outCount) { seterr(err, errlen, "invalid window enumeration request"); return -1; }
        *outWindows = NULL; *outCount = 0;
        if (!AXIsProcessTrusted()) { seterr(err, errlen, accessibilityGuidance); return -1; }
        RGCoopWindow *windows = NULL;
        size_t count = 0, capacity = 0;
        for (NSNumber *pidNumber in rgOnScreenWindowOwnerPIDs()) {
            pid_t pid = (pid_t)pidNumber.intValue;
            AXUIElementRef appEl = AXUIElementCreateApplication(pid);
            CFTypeRef rawWindows = NULL;
            bool listed = appEl && readValue(appEl, kAXWindowsAttribute, &rawWindows) && CFGetTypeID(rawWindows) == CFArrayGetTypeID();
            if (appEl) CFRelease(appEl);
            if (!listed) { if (rawWindows) CFRelease(rawWindows); continue; }
            CFArrayRef elements = (CFArrayRef)rawWindows;
            CFIndex elementCount = CFArrayGetCount(elements);
            for (CFIndex i = 0; i < elementCount; i++) {
                AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
                if (!window || CFGetTypeID(window) != AXUIElementGetTypeID()) continue;
                RGCoopWindow record;
                memset(&record, 0, sizeof record);
                if (!coopWindowRecord(window, &record)) continue;
                if (count == capacity) {
                    size_t next = capacity ? capacity * 2 : 8;
                    if (next > SIZE_MAX / sizeof(RGCoopWindow) || next > INT_MAX) { CFRelease(rawWindows); releaseCoopRecords(windows, count); seterr(err, errlen, "could not allocate window records for all applications"); return -1; }
                    RGCoopWindow *grown = realloc(windows, next * sizeof(RGCoopWindow));
                    if (!grown) { CFRelease(rawWindows); releaseCoopRecords(windows, count); seterr(err, errlen, "could not allocate window records for all applications"); return -1; }
                    windows = grown;
                    capacity = next;
                }
                CFRetain(window);
                record.handle = (void *)window;
                record.processID = (int)pid;
                windows[count++] = record;
            }
            CFRelease(rawWindows);
        }
        *outWindows = windows; *outCount = (int)count;
        return 0;
    }
}

void rg_coop_windows_free(RGCoopWindow *windows) { free(windows); }

int rg_stack_windows(RGStackWindow **outWindows, int *outCount, char *err, int errlen) {
    @autoreleasepool {
        if (!outWindows || !outCount) { seterr(err, errlen, "invalid stacked window list request"); return -1; }
        *outWindows = NULL; *outCount = 0;
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
        if (!list) { seterr(err, errlen, "window list is unavailable"); return -1; }
        CFIndex total = CFArrayGetCount(list);
        RGStackWindow *windows = total > 0 ? calloc((size_t)total, sizeof(RGStackWindow)) : NULL;
        if (total > 0 && !windows) { CFRelease(list); seterr(err, errlen, "could not allocate stacked window records"); return -1; }
        pid_t own = getpid();
        int count = 0;
        for (CFIndex i = 0; i < total; i++) {
            CFDictionaryRef info = (CFDictionaryRef)CFArrayGetValueAtIndex(list, i);
            if (!info || CFGetTypeID(info) != CFDictionaryGetTypeID()) continue;
            int layer = -1, pid = 0;
            double alpha = 0;
            int64_t number = 0;
            CFNumberRef layerRef = CFDictionaryGetValue(info, kCGWindowLayer);
            CFNumberRef alphaRef = CFDictionaryGetValue(info, kCGWindowAlpha);
            CFNumberRef pidRef = CFDictionaryGetValue(info, kCGWindowOwnerPID);
            CFNumberRef numberRef = CFDictionaryGetValue(info, kCGWindowNumber);
            CFDictionaryRef boundsRef = CFDictionaryGetValue(info, kCGWindowBounds);
            if (!layerRef || !CFNumberGetValue(layerRef, kCFNumberIntType, &layer) || layer != kCGNormalWindowLevel) continue;
            if (!alphaRef || !CFNumberGetValue(alphaRef, kCFNumberDoubleType, &alpha) || !(alpha > 0)) continue;
            if (!pidRef || !CFNumberGetValue(pidRef, kCFNumberIntType, &pid) || pid == own) continue;
            if (!numberRef || !CFNumberGetValue(numberRef, kCFNumberSInt64Type, &number)) continue;
            CGRect bounds;
            if (!boundsRef || !CGRectMakeWithDictionaryRepresentation(boundsRef, &bounds)) continue;
            windows[count++] = (RGStackWindow){(uint32_t)number, pid, {bounds.origin.x, bounds.origin.y, bounds.size.width, bounds.size.height}};
        }
        CFRelease(list);
        *outWindows = windows; *outCount = count;
        return 0;
    }
}

void rg_stack_windows_free(RGStackWindow *windows) { free(windows); }

int rg_window_id(void *handle, uint32_t *out) {
    @autoreleasepool {
        if (!handle || !out) return -1;
        CGWindowID windowID = 0;
        if (_AXUIElementGetWindow((__bridge AXUIElementRef)handle, &windowID) != kAXErrorSuccess || windowID == 0) return -1;
        *out = (uint32_t)windowID;
        return 0;
    }
}

// rg_element_hash writes CFHash of a retained Accessibility element, as upstream's
// deriveWindowId reads it. The hash is stable for one window across fetches. Returns
// -1 for a null handle.
int rg_element_hash(void *handle, uint64_t *out) {
    @autoreleasepool {
        if (!handle || !out) return -1;
        *out = (uint64_t)CFHash((CFTypeRef)handle);
        return 0;
    }
}

static int rgStackRaise(int pid, uint32_t windowID, bool activateAlways, const int *cyclePIDs, int cyclePIDCount, char *err, int errlen) {
    @autoreleasepool {
        if (pid <= 0 || windowID == 0) { seterr(err, errlen, "stacked window is not available to raise"); return -1; }
        if (!AXIsProcessTrusted()) { seterr(err, errlen, accessibilityGuidance); return -1; }
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
        if (!app) { seterr(err, errlen, "could not open the stacked window's application"); return -1; }
        AXUIElementSetMessagingTimeout(app, 0.25f);
        CFTypeRef rawWindows = NULL;
        if (!readValue(app, kAXWindowsAttribute, &rawWindows) || CFGetTypeID(rawWindows) != CFArrayGetTypeID()) {
            if (rawWindows) CFRelease(rawWindows);
            CFRelease(app);
            seterr(err, errlen, "the stacked window has closed, or its app did not answer in time");
            return -1;
        }
        CFArrayRef elements = (CFArrayRef)rawWindows;
        AXUIElementRef target = NULL;
        CFIndex elementCount = CFArrayGetCount(elements);
        for (CFIndex i = 0; i < elementCount && !target; i++) {
            AXUIElementRef candidate = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
            if (!candidate || CFGetTypeID(candidate) != AXUIElementGetTypeID()) continue;
            CGWindowID candidateID = 0;
            if (_AXUIElementGetWindow(candidate, &candidateID) == kAXErrorSuccess && candidateID == windowID) {
                target = candidate;
                CFRetain(target);
            }
        }
        CFRelease(elements);
        CFRelease(app);
        if (!target) { seterr(err, errlen, "the stacked window has closed, or its app did not answer in time"); return -1; }
        AXUIElementSetMessagingTimeout(target, 0.25f);
        bool isMain = false;
        if (!axBoolValue(target, kAXMainAttribute, &isMain) || !isMain) {
            AXUIElementSetAttributeValue(target, kAXMainAttribute, kCFBooleanTrue);
        }
        // Upstream ignores whether the app accepted the raise and still activates.
        // (Its badge focus only sets the window main and activates; the extra raise
        // here is harmless and keeps the window forward without a live check.)
        AXUIElementPerformAction(target, kAXRaiseAction);
        CFRelease(target);
        // Upstream activates the application only when the user is still one of the
        // cycle's applications, so a walk does not pull a newly focused app forward.
        pid_t frontmost = NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier;
        bool inCycle = false;
        for (int i = 0; i < cyclePIDCount && !inCycle; i++) inCycle = cyclePIDs[i] == frontmost;
        if (activateAlways || inCycle) [[NSRunningApplication runningApplicationWithProcessIdentifier:pid] activateWithOptions:0];
        return 0;
    }
}

int rg_stack_raise(int pid, uint32_t windowID, const int *cyclePIDs, int cyclePIDCount, char *err, int errlen) {
    return rgStackRaise(pid, windowID, false, cyclePIDs, cyclePIDCount, err, errlen);
}

int rg_stack_focus(int pid, uint32_t windowID, char *err, int errlen) {
    return rgStackRaise(pid, windowID, true, NULL, 0, err, errlen);
}


// Stack badge list (upstream StackBadgeListPanel and StackBadgeRowView). The panel is
// borderless and non-activating, so showing it never activates the listener or the
// application under the pointer. It becomes key only when the Go side asks, and while
// it is key AppKit delivers its key presses here, where they are queued for the Go side
// to read in rg_stack_badge_take. The queue is touched only on the main thread, as the
// rest of this file is.
static void rgEnsureApplication(void);

#define RG_STACK_BADGE_QUEUE_CAPACITY 32
static RGStackBadgeEvent stackBadgeQueue[RG_STACK_BADGE_QUEUE_CAPACITY];
static int stackBadgeQueueHead = 0;
static int stackBadgeQueueCount = 0;

static void stackBadgeQueueClear(void) { stackBadgeQueueHead = 0; stackBadgeQueueCount = 0; }

static void stackBadgeQueuePush(int kind, int index, int keyCode, uint64_t modifiers) {
    if (stackBadgeQueueCount == RG_STACK_BADGE_QUEUE_CAPACITY) { return; }
    int tail = (stackBadgeQueueHead + stackBadgeQueueCount) % RG_STACK_BADGE_QUEUE_CAPACITY;
    stackBadgeQueue[tail] = (RGStackBadgeEvent){kind, index, keyCode, modifiers};
    stackBadgeQueueCount++;
}

@interface RGStackBadgePanel : NSPanel
@end

@implementation RGStackBadgePanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
- (void)keyDown:(NSEvent *)event {
    stackBadgeQueuePush(RG_STACK_BADGE_EVENT_KEY, 0, (int)event.keyCode, (uint64_t)event.modifierFlags);
}
@end

// RGStackBadgeRowView is one window row: the process icon, then the title. It is
// highlighted like a menu row when selected. Hovering does not move the highlight.
@interface RGStackBadgeRowView : NSView {
    NSTextField *label;
    int rowIndex;
}
- (instancetype)initWithFrame:(NSRect)frame index:(int)index title:(NSString *)title icon:(NSImage *)icon;
- (void)setSelected:(BOOL)selected;
@end

@implementation RGStackBadgeRowView
- (instancetype)initWithFrame:(NSRect)frame index:(int)index title:(NSString *)title icon:(NSImage *)icon {
    self = [super initWithFrame:frame];
    if (self) {
        rowIndex = index;
        self.wantsLayer = YES;
        self.layer.cornerRadius = 5;
        self.layer.cornerCurve = kCACornerCurveContinuous;

        NSImageView *iconView = [[NSImageView alloc] initWithFrame:NSMakeRect(6, 3, 16, 16)];
        iconView.image = icon;
        iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
        [self addSubview:iconView];
        [iconView release];

        label = [[NSTextField labelWithString:title] retain];
        label.font = [NSFont systemFontOfSize:13];
        label.textColor = [NSColor labelColor];
        label.lineBreakMode = NSLineBreakByTruncatingTail;
        CGFloat x = 28, height = 16;
        label.frame = NSMakeRect(x, (NSHeight(frame) - height) / 2, NSWidth(frame) - x - 6, height);
        [self addSubview:label];
    }
    return self;
}

- (void)dealloc {
    [label release];
    [super dealloc];
}

- (void)setSelected:(BOOL)selected {
    self.layer.backgroundColor = selected ? [[NSColor selectedContentBackgroundColor] CGColor] : nil;
    label.textColor = selected ? [NSColor selectedMenuItemTextColor] : [NSColor labelColor];
}

- (void)mouseUp:(NSEvent *)event {
    NSPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    if (NSPointInRect(point, self.bounds)) {
        stackBadgeQueuePush(RG_STACK_BADGE_EVENT_CLICK, rowIndex, 0, 0);
    }
}

// The title is not a target of its own, so the click lands on the row.
- (NSView *)hitTest:(NSPoint)point {
    return NSPointInRect([self convertPoint:point fromView:self.superview], self.bounds) ? self : nil;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
@end

static RGStackBadgePanel *stackBadgePanel = nil;
static NSView *stackBadgeContent = nil;
static NSMutableArray *stackBadgeRowViews = nil;

static void stackBadgeCreate(void) {
    if (stackBadgePanel) { return; }
    rgEnsureApplication();
    RGStackBadgePanel *panel = [[RGStackBadgePanel alloc] initWithContentRect:NSZeroRect
                                                                    styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                                                                      backing:NSBackingStoreBuffered
                                                                        defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.level = NSFloatingWindowLevel;
    panel.hasShadow = YES;
    panel.releasedWhenClosed = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.collectionBehavior = NSWindowCollectionBehaviorTransient | NSWindowCollectionBehaviorIgnoresCycle;

    NSVisualEffectView *content = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    content.material = NSVisualEffectMaterialHUDWindow;
    content.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    content.state = NSVisualEffectStateActive;
    content.wantsLayer = YES;
    content.layer.cornerRadius = 8;
    content.layer.cornerCurve = kCACornerCurveContinuous;
    content.layer.masksToBounds = YES;
    panel.contentView = content;
    [content release];

    stackBadgeRowViews = [[NSMutableArray alloc] init];
    stackBadgePanel = panel;
    stackBadgeContent = content;
}

int rg_stack_badge_show(const RGStackBadgeRow *rows, int count, int selected, RGRect frame, char *err, int errlen) {
    @autoreleasepool {
        if (count < 1 || !rows) { seterr(err, errlen, "stack badge has no rows to show"); return -1; }
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count) { seterr(err, errlen, "no screens are available"); return -1; }
        stackBadgeCreate();
        for (NSView *view in stackBadgeRowViews) { [view removeFromSuperview]; }
        [stackBadgeRowViews removeAllObjects];
        stackBadgeQueueClear();

        const CGFloat padding = 4, rowHeight = 22;
        CGFloat width = frame.w;
        CGFloat height = frame.h;
        for (int i = 0; i < count; i++) {
            NSString *title = rgText(rows[i].title);
            NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)rows[i].processID];
            NSImage *icon = app.icon;
            NSRect rowFrame = NSMakeRect(padding, height - padding - (CGFloat)(i + 1) * rowHeight, width - padding * 2, rowHeight);
            RGStackBadgeRowView *row = [[RGStackBadgeRowView alloc] initWithFrame:rowFrame index:i title:title icon:icon];
            [row setSelected:i == selected];
            [stackBadgeContent addSubview:row];
            [stackBadgeRowViews addObject:row];
            [row release];
        }

        CGFloat top = NSMaxY(screens[0].frame);
        RGRect cocoa = convert(NSMakeRect(frame.x, frame.y, width, height), top);
        [stackBadgePanel setFrame:NSMakeRect(cocoa.x, cocoa.y, cocoa.w, cocoa.h) display:YES];
        [stackBadgePanel orderFrontRegardless];
        [stackBadgePanel displayIfNeeded];
        [CATransaction flush];
        return 0;
    }
}

void rg_stack_badge_select(int index) {
    @autoreleasepool {
        if (!stackBadgePanel) { return; }
        for (NSUInteger i = 0; i < stackBadgeRowViews.count; i++) {
            [(RGStackBadgeRowView *)stackBadgeRowViews[i] setSelected:(int)i == index];
        }
        [CATransaction flush];
    }
}

void rg_stack_badge_hide(void) {
    @autoreleasepool {
        stackBadgeQueueClear();
        if (!stackBadgePanel) { return; }
        [stackBadgePanel orderOut:nil];
        [CATransaction flush];
    }
}

int rg_stack_badge_visible(void) {
    @autoreleasepool { return stackBadgePanel && stackBadgePanel.isVisible ? 1 : 0; }
}

int rg_stack_badge_is_key(void) {
    @autoreleasepool { return stackBadgePanel && stackBadgePanel.isKeyWindow ? 1 : 0; }
}

void rg_stack_badge_make_key(void) {
    @autoreleasepool {
        if (!stackBadgePanel) { return; }
        [stackBadgePanel makeKeyAndOrderFront:nil];
    }
}

int rg_stack_badge_take(RGStackBadgeEvent *out) {
    if (!out || stackBadgeQueueCount == 0) { return 0; }
    *out = stackBadgeQueue[stackBadgeQueueHead];
    stackBadgeQueueHead = (stackBadgeQueueHead + 1) % RG_STACK_BADGE_QUEUE_CAPACITY;
    stackBadgeQueueCount--;
    return 1;
}

int rg_stack_badge_title(int processID, uint32_t windowID, char *title, int titleLen, char *owner, int ownerLen) {
    @autoreleasepool {
        if (titleLen > 0) { title[0] = 0; }
        if (ownerLen > 0) { owner[0] = 0; }
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)processID];
        if (app.localizedName) { rgCopyUTF8Prefix((CFStringRef)app.localizedName, owner, ownerLen); }
        AXUIElementRef appElement = AXUIElementCreateApplication((pid_t)processID);
        if (!appElement) { return -1; }
        AXUIElementSetMessagingTimeout(appElement, 0.25f);
        int result = -1;
        CFTypeRef rawWindows = NULL;
        if (readValue(appElement, kAXWindowsAttribute, &rawWindows) && CFGetTypeID(rawWindows) == CFArrayGetTypeID()) {
            CFArrayRef elements = (CFArrayRef)rawWindows;
            CFIndex elementCount = CFArrayGetCount(elements);
            for (CFIndex i = 0; i < elementCount && result != 0; i++) {
                AXUIElementRef candidate = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
                if (!candidate || CFGetTypeID(candidate) != AXUIElementGetTypeID()) { continue; }
                CGWindowID candidateID = 0;
                if (_AXUIElementGetWindow(candidate, &candidateID) != kAXErrorSuccess || candidateID != windowID) { continue; }
                AXUIElementSetMessagingTimeout(candidate, 0.25f);
                CFTypeRef rawTitle = NULL;
                if (titleLen > 0 && AXUIElementCopyAttributeValue(candidate, kAXTitleAttribute, &rawTitle) == kAXErrorSuccess && rawTitle && CFGetTypeID(rawTitle) == CFStringGetTypeID()) {
                    rgCopyUTF8Prefix((CFStringRef)rawTitle, title, titleLen);
                }
                if (rawTitle) { CFRelease(rawTitle); }
                result = 0;
            }
            CFRelease(rawWindows);
        } else if (rawWindows) {
            CFRelease(rawWindows);
        }
        CFRelease(appElement);
        return result;
    }
}

static EventHandlerRef hotkeyHandler;
// 32 configured shortcuts plus the three internal bindings: toggleTodo, reflowTodo and
// toggleStackBadge.
enum { hotkeyCapacity = 35 };
static EventHotKeyRef hotkeyRefs[hotkeyCapacity];
static int hotkeyCount;
static int pendingHotkey;
static UInt32 hotkeyGeneration;
enum { hotkeyIndexBits = 6, hotkeyIndexMask = (1 << hotkeyIndexBits) - 1 };
static const UInt32 hotkeySignature = 'RGgo';
// The registered chords, kept so a settings recorder can suspend them while it
// records and register them again after, as upstream's ShortcutRecordingObserver
// does. hotkeysSuspended is true while they are unregistered for a recorder.
static UInt32 hotkeyKeycodes[hotkeyCapacity];
static UInt32 hotkeyModifiers[hotkeyCapacity];
static bool hotkeysSuspended;

static OSStatus onHotkey(EventHandlerCallRef next, EventRef event, void *userData) {
    EventHotKeyID id = {0, 0};
    if (GetEventParameter(event, kEventParamDirectObject, typeEventHotKeyID, NULL,
                          sizeof(id), NULL, &id) != noErr || id.signature != hotkeySignature) return eventNotHandledErr;
    UInt32 generation = id.id >> hotkeyIndexBits;
    UInt32 index = id.id & hotkeyIndexMask;
    if (generation == hotkeyGeneration && index >= 1 && index <= (UInt32)hotkeyCount && hotkeyRefs[index - 1]) pendingHotkey = (int)index;
    return noErr;
}

static OSStatus unregisterHotkeys(void) {
    OSStatus first = noErr;
    bool hasHotkeys = false;
    for (int i = 0; i < hotkeyCount; i++) {
        if (hotkeyRefs[i]) {
            OSStatus status = UnregisterEventHotKey(hotkeyRefs[i]);
            if (first == noErr && status != noErr) first = status;
            if (status == noErr) hotkeyRefs[i] = NULL;
            else hasHotkeys = true;
        }
    }
    if (!hasHotkeys && hotkeyHandler) {
        OSStatus status = RemoveEventHandler(hotkeyHandler);
        if (first == noErr && status != noErr) first = status;
        if (status == noErr) hotkeyHandler = NULL;
    }
    pendingHotkey = 0;
    if (!hasHotkeys && !hotkeyHandler) {
        hotkeyCount = 0;
        hotkeysSuspended = false;
    }
    return first;
}

// rgHotkeysSuspend unregisters the listener's shortcuts while a settings recorder
// records, so a chord in use reaches the recorder instead of running its action.
// The handler and the chords are kept for rgHotkeysResume.
static void rgHotkeysSuspend(void) {
    if (hotkeysSuspended || !hotkeyHandler) return;
    for (int i = 0; i < hotkeyCount; i++) {
        if (hotkeyRefs[i] && UnregisterEventHotKey(hotkeyRefs[i]) == noErr) hotkeyRefs[i] = NULL;
    }
    pendingHotkey = 0;
    hotkeysSuspended = true;
}

// rgHotkeysResume registers the suspended shortcuts again. A registration started
// while they were suspended has already replaced them, so then it does nothing.
static void rgHotkeysResume(void) {
    if (!hotkeysSuspended) return;
    hotkeysSuspended = false;
    if (!hotkeyHandler) return;
    for (int i = 0; i < hotkeyCount; i++) {
        if (hotkeyRefs[i]) continue;
        EventHotKeyID id = { hotkeySignature, (hotkeyGeneration << hotkeyIndexBits) | ((UInt32)i + 1) };
        OSStatus status = RegisterEventHotKey(hotkeyKeycodes[i], hotkeyModifiers[i], id,
                                              GetApplicationEventTarget(), kEventHotKeyExclusive, &hotkeyRefs[i]);
        if (status != noErr) {
            hotkeyRefs[i] = NULL;
            NSLog(@"rectanglego: could not register shortcut %d again after recording (OSStatus %d)", i + 1, (int)status);
        }
    }
}

int rg_hotkeys_start(const unsigned int *keycodes, const unsigned int *modifiers, int count, char *err, int errlen) {
    @autoreleasepool {
        if (!keycodes || !modifiers || count < 1 || count > hotkeyCapacity) { seterr(err, errlen, "invalid shortcut list"); return -1; }
        if (hotkeyHandler || hotkeyCount != 0) { seterr(err, errlen, "global shortcut listener is already started"); return -1; }
        if (hotkeyGeneration >= (UINT32_MAX >> hotkeyIndexBits)) { seterr(err, errlen, "hotkey generation limit reached; restart the listener"); return -1; }
        if (!AXIsProcessTrusted()) {
            seterr(err, errlen, accessibilityGuidance);
            return -1;
        }
        EventTypeSpec type = { kEventClassKeyboard, kEventHotKeyPressed };
        OSStatus status = InstallEventHandler(GetApplicationEventTarget(), onHotkey, 1, &type, NULL, &hotkeyHandler);
        if (status != noErr) { snprintf(err, errlen, "Carbon could not install the hotkey event handler (OSStatus %d)", (int)status); return status; }
        hotkeyCount = count;
        pendingHotkey = 0;
        hotkeysSuspended = false;
        hotkeyGeneration++;
        for (int i = 0; i < count; i++) {
            hotkeyKeycodes[i] = (UInt32)keycodes[i];
            hotkeyModifiers[i] = (UInt32)modifiers[i];
            EventHotKeyID id = { hotkeySignature, (hotkeyGeneration << hotkeyIndexBits) | ((UInt32)i + 1) };
            status = RegisterEventHotKey((UInt32)keycodes[i], (UInt32)modifiers[i], id,
                                         GetApplicationEventTarget(), kEventHotKeyExclusive, &hotkeyRefs[i]);
            if (status != noErr) {
                OSStatus rollback = unregisterHotkeys();
                if (rollback == noErr) {
                    snprintf(err, errlen, "could not register shortcut %d (OSStatus %d). Check for a macOS or app shortcut conflict; no shortcuts were kept registered", i + 1, (int)status);
                } else {
                    snprintf(err, errlen, "could not register shortcut %d (OSStatus %d), and rollback returned OSStatus %d", i + 1, (int)status, (int)rollback);
                }
                return status;
            }
        }
        return 0;
    }
}

int rg_hotkeys_next(int timeout_ms) {
    @autoreleasepool {
        if (NSApp != nil) {
            // Once AppKit is initialized for the drag-snap footprint panel, the
            // Carbon pump below stops working (it reports eventLoopQuitErr, then
            // paramErr). AppKit's own pump still dispatches the Carbon hotkey
            // events to their handler, as Cocoa apps using RegisterEventHotKey rely on.
            NSDate *until = [NSDate dateWithTimeIntervalSinceNow:(NSTimeInterval)timeout_ms / 1000.0];
            NSEvent *ev = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:until inMode:NSDefaultRunLoopMode dequeue:YES];
            if (ev) [NSApp sendEvent:ev];
            int action = pendingHotkey;
            pendingHotkey = 0;
            return action;
        }
        EventRef event = NULL;
        EventTimeout timeout = (EventTimeout)timeout_ms / 1000.0;
        OSStatus status = ReceiveNextEvent(0, NULL, timeout, true, &event);
        if (status == noErr && event) {
            status = SendEventToEventTarget(event, GetEventDispatcherTarget());
            ReleaseEvent(event);
            if (status != noErr && status != eventNotHandledErr) return (int)status;
        } else if (status != eventLoopTimedOutErr) {
            return (int)status;
        }
        int action = pendingHotkey;
        pendingHotkey = 0;
        return action;
    }
}

int rg_hotkeys_stop(char *err, int errlen) {
    @autoreleasepool {
        OSStatus first = unregisterHotkeys();
        if (first != noErr) { snprintf(err, errlen, "Carbon hotkey cleanup failed (OSStatus %d)", (int)first); return first; }
        return 0;
    }
}

// Title bar double-click. The tap is listen-only and runs on the main run loop
// in common modes, so it is serviced while the listener waits in
// rg_hotkeys_next. Only the most recent completed double click is kept.
static CFMachPortRef titleBarTap;
static CFRunLoopSourceRef titleBarSource;
static bool titleBarPending;
static CGPoint titleBarPoint;
static bool titleBarMouseDownPending;
static CGPoint titleBarMouseDownPoint;

// The tab-button veto follows upstream's TitleBarTabButtonPress and
// TitleBarClickSequence. Everything below runs on the main run loop, which also
// services the event tap, so the click sequence needs no lock. The observer
// runs its Accessibility reads synchronously, bounded to 40 ms per notification,
// and only for a notification within the double-click interval of the click.
typedef struct {
    bool active;
    CGWindowID window;
    CGPoint point;
    double time;
    bool confirmed;
} TitleBarClick;
static TitleBarClick titleBarClick;
static bool titleBarTabChangePending;
// A drag, right press or key press ends the click sequence, as upstream's
// TitleBarTabButtonPress does for those events. It is set until the next left
// press and read by Go, which then drops its own tab-button state.
static bool titleBarResetPending;
static double titleBarTabChangeTime;
static id titleBarActivation;
static AXObserverRef titleBarObserver;
static AXUIElementRef titleBarObservedApp;
static uint64_t titleBarObserverGeneration;

static void titleBarTrackMouseDown(CGEventRef event) {
    int64_t count = CGEventGetIntegerValueField(event, kCGMouseEventClickState);
    int64_t raw = CGEventGetIntegerValueField(event, kCGMouseEventWindowUnderMousePointerThatCanHandleThisEvent);
    if (raw <= 0) raw = CGEventGetIntegerValueField(event, kCGMouseEventWindowUnderMousePointer);
    CGWindowID window = raw > 0 ? (CGWindowID)raw : 0;
    double time = (double)CGEventGetTimestamp(event) / 1e9;
    if (count == 1) {
        titleBarClick = (TitleBarClick){ .active = window != 0, .window = window, .point = CGEventGetLocation(event), .time = time, .confirmed = false };
    } else if (count != 2 || !titleBarClick.active || titleBarClick.window != window || time - titleBarClick.time > [NSEvent doubleClickInterval]) {
        titleBarClick.active = false;
    }
}

static void onTitleBarValueChanged(AXObserverRef observer, AXUIElementRef element, CFStringRef notification, void *refcon);
static void titleBarObserve(pid_t pid);
static void titleBarDetachObserver(void);

static CGEventRef onTitleBarEvent(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *userData) {
    (void)proxy; (void)userData;
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        if (titleBarTap) CGEventTapEnable(titleBarTap, true);
        return event;
    }
    if (type == kCGEventLeftMouseDown) {
        titleBarMouseDownPoint = CGEventGetLocation(event);
        titleBarMouseDownPending = true;
        titleBarResetPending = false;
        titleBarTrackMouseDown(event);
    } else if (type == kCGEventLeftMouseDragged || type == kCGEventRightMouseDown || type == kCGEventKeyDown) {
        titleBarClick.active = false;
        titleBarTabChangePending = false;
        titleBarMouseDownPending = false;
        titleBarResetPending = true;
    } else if (type == kCGEventLeftMouseUp && CGEventGetIntegerValueField(event, kCGMouseEventClickState) == 2) {
        titleBarPoint = CGEventGetLocation(event);
        titleBarPending = true;
    }
    return event;
}

int rg_titlebar_start(char *err, int errlen) {
    @autoreleasepool {
        if (titleBarTap) { seterr(err, errlen, "title bar double-click listener is already started"); return -1; }
        titleBarTap = CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionListenOnly,
                                       CGEventMaskBit(kCGEventLeftMouseDown) | CGEventMaskBit(kCGEventLeftMouseUp) | CGEventMaskBit(kCGEventLeftMouseDragged) | CGEventMaskBit(kCGEventRightMouseDown) | CGEventMaskBit(kCGEventKeyDown), onTitleBarEvent, NULL);
        if (!titleBarTap) { seterr(err, errlen, "could not create the mouse event tap; grant Input Monitoring access and retry"); return -1; }
        titleBarSource = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, titleBarTap, 0);
        if (!titleBarSource) {
            CFMachPortInvalidate(titleBarTap); CFRelease(titleBarTap); titleBarTap = NULL;
            seterr(err, errlen, "could not create a run loop source for the mouse event tap");
            return -1;
        }
        CFRunLoopAddSource(CFRunLoopGetMain(), titleBarSource, kCFRunLoopCommonModes);
        titleBarPending = false;
        titleBarMouseDownPending = false;
        titleBarClick.active = false;
        titleBarTabChangePending = false;
        // Follow the frontmost application's value changes for the tab-button veto.
        titleBarActivation = [[[NSWorkspace sharedWorkspace] notificationCenter]
            addObserverForName:NSWorkspaceDidActivateApplicationNotification object:nil queue:nil
            usingBlock:^(NSNotification *note) {
                NSRunningApplication *app = note.userInfo[NSWorkspaceApplicationKey];
                titleBarObserve(app ? app.processIdentifier : -1);
            }];
        NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
        titleBarObserve(front ? front.processIdentifier : -1);
        return 0;
    }
}

void rg_titlebar_stop(void) {
    if (titleBarActivation) {
        [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:titleBarActivation];
        titleBarActivation = nil;
    }
    titleBarDetachObserver();
    titleBarClick.active = false;
    titleBarTabChangePending = false;
    if (titleBarSource) {
        CFRunLoopRemoveSource(CFRunLoopGetMain(), titleBarSource, kCFRunLoopCommonModes);
        CFRelease(titleBarSource); titleBarSource = NULL;
    }
    if (titleBarTap) {
        CFMachPortInvalidate(titleBarTap);
        CFRelease(titleBarTap); titleBarTap = NULL;
    }
    titleBarPending = false;
    titleBarMouseDownPending = false;
}

int rg_titlebar_take(double *x, double *y) {
    if (!titleBarPending) return 0;
    *x = titleBarPoint.x; *y = titleBarPoint.y;
    titleBarPending = false;
    return 1;
}

int rg_titlebar_take_reset(void) {
    bool pending = titleBarResetPending;
    titleBarResetPending = false;
    return pending ? 1 : 0;
}

int rg_titlebar_take_mouse_down(double *x, double *y) {
    if (!titleBarMouseDownPending) return 0;
    *x = titleBarMouseDownPoint.x; *y = titleBarMouseDownPoint.y;
    titleBarMouseDownPending = false;
    return 1;
}

// titleBarDetachObserver removes the value observer and ends the click sequence,
// as upstream's removeObserver does. Pending attempts see a new generation and stop.
static void titleBarDetachObserver(void) {
    titleBarObserverGeneration++;
    titleBarClick.active = false;
    if (titleBarObserver) {
        CFRunLoopRemoveSource(CFRunLoopGetMain(), AXObserverGetRunLoopSource(titleBarObserver), kCFRunLoopCommonModes);
        CFRelease(titleBarObserver);
        titleBarObserver = NULL;
    }
    if (titleBarObservedApp) {
        CFRelease(titleBarObservedApp);
        titleBarObservedApp = NULL;
    }
}

static void titleBarAttach(pid_t pid, uint64_t generation, int attempt);

// titleBarObserve follows pid, the frontmost application. It never observes this process.
static void titleBarObserve(pid_t pid) {
    titleBarDetachObserver();
    if (pid <= 0 || pid == getpid()) return;
    titleBarAttach(pid, titleBarObserverGeneration, 0);
}

// titleBarAttach registers for value changes. A new application may not have its
// Accessibility server ready, so cannot-complete is retried up to four times, after
// 0.2 * 2^attempt seconds, unless the generation has moved on.
static void titleBarAttach(pid_t pid, uint64_t generation, int attempt) {
    AXObserverRef observer = NULL;
    if (AXObserverCreate(pid, onTitleBarValueChanged, &observer) != kAXErrorSuccess || !observer) return;
    AXUIElementRef app = AXUIElementCreateApplication(pid);
    AXUIElementSetMessagingTimeout(app, 0.03f);
    AXError result = AXObserverAddNotification(observer, app, kAXValueChangedNotification, NULL);
    if (result != kAXErrorSuccess) {
        CFRelease(app);
        CFRelease(observer);
        if (result == kAXErrorCannotComplete && attempt < 4) {
            double delay = 0.2 * pow(2, attempt);
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(delay * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
                if (generation == titleBarObserverGeneration) titleBarAttach(pid, generation, attempt + 1);
            });
        }
        return;
    }
    CFRunLoopAddSource(CFRunLoopGetMain(), AXObserverGetRunLoopSource(observer), kCFRunLoopCommonModes);
    titleBarObserver = observer;
    titleBarObservedApp = app;
}

static CFTypeRef tabHitRead(AXUIElementRef element, CFStringRef attribute, uint64_t deadline);

// isTabButtonForClick is upstream's TitleBarTabButtonPress.isTabButton: an AXButton
// whose frame holds the click point, with an AXRadioButton and an AXTabGroup among
// its ancestors before the AXWindow that owns the click's window. It walks at most
// 12 parents, and its reads share one 40 ms budget, 10 ms per call.
static bool isTabButtonForClick(AXUIElementRef element, TitleBarClick click) {
    uint64_t deadline = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) + 40000000;
    CFTypeRef role = tabHitRead(element, kAXRoleAttribute, deadline);
    bool button = role && CFEqual(role, kAXButtonRole);
    if (role) CFRelease(role);
    if (!button) return false;
    CFTypeRef position = tabHitRead(element, kAXPositionAttribute, deadline);
    CFTypeRef size = tabHitRead(element, kAXSizeAttribute, deadline);
    bool contains = false;
    if (position && size && CFGetTypeID(position) == AXValueGetTypeID() && CFGetTypeID(size) == AXValueGetTypeID()) {
        CGPoint origin = CGPointZero;
        CGSize dimensions = CGSizeZero;
        if (AXValueGetValue((AXValueRef)position, kAXValueCGPointType, &origin) &&
            AXValueGetValue((AXValueRef)size, kAXValueCGSizeType, &dimensions)) {
            contains = CGRectContainsPoint(CGRectMake(origin.x, origin.y, dimensions.width, dimensions.height), click.point);
        }
    }
    if (position) CFRelease(position);
    if (size) CFRelease(size);
    if (!contains) return false;
    AXUIElementRef node = (AXUIElementRef)CFRetain(element);
    bool tab = false, tabGroup = false, matched = false;
    for (int depth = 0; depth < 12; depth++) {
        CFTypeRef nodeRole = tabHitRead(node, kAXRoleAttribute, deadline);
        if (!nodeRole) break;
        tab = tab || CFEqual(nodeRole, kAXRadioButtonRole);
        tabGroup = tabGroup || CFEqual(nodeRole, kAXTabGroupRole);
        bool isWindow = CFEqual(nodeRole, kAXWindowRole);
        CFRelease(nodeRole);
        if (isWindow) {
            CGWindowID windowID = 0;
            matched = tab && tabGroup && _AXUIElementGetWindow(node, &windowID) == kAXErrorSuccess && windowID == click.window;
            break;
        }
        CFTypeRef parent = tabHitRead(node, kAXParentAttribute, deadline);
        if (!parent) break;
        if (CFGetTypeID(parent) != AXUIElementGetTypeID()) {
            CFRelease(parent);
            break;
        }
        CFRelease(node);
        node = (AXUIElementRef)parent;
    }
    CFRelease(node);
    return matched;
}

// onTitleBarValueChanged classifies a value change against the current click, as
// upstream does: only within the double-click interval of its mouse-down, and only
// until one change has been confirmed for that click.
static void onTitleBarValueChanged(AXObserverRef observer, AXUIElementRef element, CFStringRef notification, void *refcon) {
    (void)observer; (void)notification; (void)refcon;
    if (!titleBarClick.active || titleBarClick.confirmed || !element) return;
    double received = [[NSProcessInfo processInfo] systemUptime];
    if (received < titleBarClick.time || received - titleBarClick.time > [NSEvent doubleClickInterval]) return;
    if (!isTabButtonForClick(element, titleBarClick)) return;
    titleBarClick.confirmed = true;
    titleBarTabChangePending = true;
    titleBarTabChangeTime = received;
}

int rg_title_bar_take_tab_change(double *age) {
    if (!titleBarTabChangePending) return 0;
    if (age) *age = [[NSProcessInfo processInfo] systemUptime] - titleBarTabChangeTime;
    titleBarTabChangePending = false;
    return 1;
}

void rg_title_bar_settle_click(void) {
    titleBarClick.active = false;
    titleBarTabChangePending = false;
}

// Every Accessibility call made for a title bar hit is bounded, so an
// unresponsive application cannot stall the listener for seconds.
static void hitBind(AXUIElementRef el) { AXUIElementSetMessagingTimeout(el, 0.1f); }

static bool hitRead(AXUIElementRef el, CFStringRef attr, CFTypeRef *v) {
    *v = NULL;
    hitBind(el);
    return AXUIElementCopyAttributeValue(el, attr, v) == kAXErrorSuccess && *v;
}

static bool hitRect(AXUIElementRef el, NSRect *r) { hitBind(el); return readRect(el, r); }

static bool hasRole(AXUIElementRef el, CFStringRef role) {
    CFTypeRef value = NULL;
    bool same = hitRead(el, CFSTR("AXRole"), &value) && CFGetTypeID(value) == CFStringGetTypeID() && CFEqual(value, role);
    if (value) CFRelease(value);
    return same;
}

static bool rectContainsPoint(NSRect r, CGPoint p) {
    return p.x >= NSMinX(r) && p.x < NSMaxX(r) && p.y >= NSMinY(r) && p.y < NSMaxY(r);
}

// deepestElementAt returns a retained element: the smallest descendant of start
// whose frame contains p, following at most 32 levels and stopping at a cycle.
static AXUIElementRef deepestElementAt(AXUIElementRef start, CGPoint p) {
    AXUIElementRef current = (AXUIElementRef)CFRetain(start);
    for (int depth = 0; depth < 32; depth++) {
        CFTypeRef children = NULL;
        if (!hitRead(current, CFSTR("AXChildren"), &children) || CFGetTypeID(children) != CFArrayGetTypeID()) {
            if (children) CFRelease(children);
            break;
        }
        AXUIElementRef best = NULL;
        CGFloat bestArea = 0;
        CFArrayRef list = (CFArrayRef)children;
        for (CFIndex i = 0; i < CFArrayGetCount(list); i++) {
            AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(list, i);
            if (!child || CFGetTypeID(child) != AXUIElementGetTypeID()) continue;
            NSRect frame;
            if (!hitRect(child, &frame) || !rectContainsPoint(frame, p)) continue;
            CGFloat area = frame.size.width * frame.size.height;
            if (!best || area < bestArea) { best = child; bestArea = area; }
        }
        if (!best || CFEqual(best, current)) { CFRelease(children); break; }
        AXUIElementRef next = (AXUIElementRef)CFRetain(best);
        CFRelease(children);
        CFRelease(current);
        current = next;
    }
    return current;
}

// windowElementFor follows upstream's resolveWindowElement order: the element
// itself when it is a window, else its window attribute, else itself when its
// subrole is AXStandardWindow. It returns a retained element or NULL.
static AXUIElementRef windowElementFor(AXUIElementRef el) {
    if (hasRole(el, CFSTR("AXWindow"))) return (AXUIElementRef)CFRetain(el);
    CFTypeRef window = NULL;
    if (hitRead(el, CFSTR("AXWindow"), &window) && CFGetTypeID(window) == AXUIElementGetTypeID()) return (AXUIElementRef)window;
    if (window) CFRelease(window);
    CFTypeRef subrole = NULL;
    bool standard = hitRead(el, CFSTR("AXSubrole"), &subrole) && CFGetTypeID(subrole) == CFStringGetTypeID() && CFEqual(subrole, CFSTR("AXStandardWindow"));
    if (subrole) CFRelease(subrole);
    return standard ? (AXUIElementRef)CFRetain(el) : NULL;
}

// titleBarFor mirrors upstream's titleBarFrame: the window's origin and width,
// with a height that reaches the bottom of the close button plus the same gap
// above it as the button has below the window top.
static bool titleBarFor(AXUIElementRef win, NSRect windowFrame, NSRect *titleBar) {
    CFTypeRef close = NULL;
    NSRect closeFrame;
    bool ok = hitRead(win, CFSTR("AXCloseButton"), &close) && CFGetTypeID(close) == AXUIElementGetTypeID() && hitRect((AXUIElementRef)close, &closeFrame);
    if (ok) {
        CGFloat gap = NSMinY(closeFrame) - NSMinY(windowFrame);
        *titleBar = NSMakeRect(NSMinX(windowFrame), NSMinY(windowFrame), NSWidth(windowFrame), 2 * gap + NSHeight(closeFrame));
    }
    if (close) CFRelease(close);
    return ok;
}

// toolbarFor reads the frame of the first toolbar child of the window.
static bool toolbarFor(AXUIElementRef win, NSRect *toolbar) {
    CFTypeRef children = NULL;
    bool found = false;
    if (hitRead(win, CFSTR("AXChildren"), &children) && CFGetTypeID(children) == CFArrayGetTypeID()) {
        CFArrayRef list = (CFArrayRef)children;
        for (CFIndex i = 0; i < CFArrayGetCount(list); i++) {
            AXUIElementRef child = (AXUIElementRef)CFArrayGetValueAtIndex(list, i);
            if (!child || CFGetTypeID(child) != AXUIElementGetTypeID()) continue;
            if (hasRole(child, CFSTR("AXToolbar"))) { found = hitRect(child, toolbar); break; }
        }
    }
    if (children) CFRelease(children);
    return found;
}

// isTitleBarSpacerElement is upstream's isTitleBarSpacer: an empty splitter that
// a toolbar owns, without value, orientation or a settable value, lying inside
// the title bar.
static bool isTitleBarSpacerElement(AXUIElementRef el, NSRect titleBar) {
    if (!hasRole(el, CFSTR("AXSplitter"))) return false;
    CFTypeRef parent = NULL;
    bool parentToolbar = hitRead(el, CFSTR("AXParent"), &parent) && CFGetTypeID(parent) == AXUIElementGetTypeID() && hasRole((AXUIElementRef)parent, CFSTR("AXToolbar"));
    if (parent) CFRelease(parent);
    if (!parentToolbar) return false;
    CFTypeRef children = NULL;
    bool noChildren = hitRead(el, CFSTR("AXChildren"), &children) && CFGetTypeID(children) == CFArrayGetTypeID() && CFArrayGetCount((CFArrayRef)children) == 0;
    if (children) CFRelease(children);
    if (!noChildren) return false;
    CFTypeRef value = NULL;
    bool hasValue = false;
    if (hitRead(el, CFSTR("AXValue"), &value)) hasValue = !(CFGetTypeID(value) == CFStringGetTypeID() && CFStringGetLength((CFStringRef)value) == 0);
    if (value) CFRelease(value);
    if (hasValue) return false;
    CFTypeRef orientation = NULL;
    bool hasOrientation = hitRead(el, CFSTR("AXOrientation"), &orientation);
    if (orientation) CFRelease(orientation);
    if (hasOrientation) return false;
    hitBind(el);
    Boolean settable = false;
    if (AXUIElementIsAttributeSettable(el, CFSTR("AXValue"), &settable) != kAXErrorSuccess || settable) return false;
    NSRect frame;
    if (!hitRect(el, &frame) || NSWidth(frame) <= 0 || NSHeight(frame) <= 0) return false;
    return NSMinX(frame) >= NSMinX(titleBar) && NSMaxX(frame) <= NSMaxX(titleBar)
        && NSMinY(frame) >= NSMinY(titleBar) && NSMaxY(frame) <= NSMaxY(titleBar);
}

// A direct title-bar hit can land on static text nested inside a tab. Follow
// its ancestry to a tab radio button within the resolved window's tab group.
// This read is limited to the same depth and time budget as Rectangle's probe.
static CFTypeRef tabHitRead(AXUIElementRef element, CFStringRef attribute, uint64_t deadline) {
    uint64_t now = clock_gettime_nsec_np(CLOCK_UPTIME_RAW);
    if (now >= deadline) return NULL;
    AXUIElementSetMessagingTimeout(element, (float)fmin(0.01, (deadline - now) / 1e9));
    CFTypeRef value = NULL;
    if (AXUIElementCopyAttributeValue(element, attribute, &value) == kAXErrorSuccess) return value;
    if (value) CFRelease(value);
    return NULL;
}

static bool isTitleBarTabHit(AXUIElementRef leaf, AXUIElementRef window) {
    uint64_t deadline = clock_gettime_nsec_np(CLOCK_UPTIME_RAW) + 40000000;
    AXUIElementRef node = (AXUIElementRef)CFRetain(leaf);
    bool tab = false, tabGroup = false, matched = false;
    for (int depth = 0; depth < 12; depth++) {
        if (CFEqual(node, window)) {
            matched = tabGroup;
            break;
        }
        CFTypeRef role = tabHitRead(node, kAXRoleAttribute, deadline);
        if (!role) break;
        tab = tab || CFEqual(role, kAXRadioButtonRole);
        tabGroup = tabGroup || (tab && CFEqual(role, kAXTabGroupRole));
        bool anotherWindow = CFEqual(role, kAXWindowRole);
        CFRelease(role);
        if (anotherWindow) break;
        CFTypeRef parent = tabHitRead(node, kAXParentAttribute, deadline);
        if (!parent) break;
        if (CFGetTypeID(parent) != AXUIElementGetTypeID() || CFEqual(node, parent)) {
            CFRelease(parent);
            break;
        }
        CFRelease(node);
        node = (AXUIElementRef)parent;
    }
    CFRelease(node);
    return matched;
}

static RGRect rgRectFromNS(NSRect r) { return (RGRect){r.origin.x, r.origin.y, r.size.width, r.size.height}; }

// titleBarHitResolve fills out from the leaf element and returns its window
// (retained) and owning process. It returns -1 with err when no window resolves.
static int titleBarHitResolve(AXUIElementRef leaf, RGTitleBarHit *out, AXUIElementRef *winOut, pid_t *pidOut, char *err, int errlen) {
    pid_t pid = 0;
    if (AXUIElementGetPid(leaf, &pid) != kAXErrorSuccess || pid <= 0) { seterr(err, errlen, "clicked element has no owning process"); return -1; }
    AXUIElementRef win = windowElementFor(leaf);
    if (!win) { seterr(err, errlen, "no window under the click"); return -1; }
    NSRect windowFrame;
    if (!hitRect(win, &windowFrame)) { CFRelease(win); seterr(err, errlen, "clicked window frame is not readable"); return -1; }
    NSRect titleBar = NSZeroRect, toolbar = NSZeroRect;
    bool hasTitleBar = titleBarFor(win, windowFrame, &titleBar);
    bool hasToolbar = toolbarFor(win, &toolbar);
    out->hasTitleBar = hasTitleBar;
    out->titleBar = rgRectFromNS(titleBar);
    out->hasToolbar = hasToolbar;
    out->toolbar = rgRectFromNS(toolbar);
    out->isWindow = hasRole(leaf, CFSTR("AXWindow"));
    out->isToolbar = hasRole(leaf, CFSTR("AXToolbar"));
    out->isGroup = hasRole(leaf, CFSTR("AXGroup"));
    out->isTabGroup = hasRole(leaf, CFSTR("AXTabGroup"));
    out->isStaticText = hasRole(leaf, CFSTR("AXStaticText"));
    out->isTitleBarSpacer = hasTitleBar && isTitleBarSpacerElement(leaf, titleBar);
    out->isTabButton = !(out->isWindow || out->isToolbar || out->isTabGroup) && isTitleBarTabHit(leaf, win);
    *winOut = win;
    *pidOut = pid;
    return 0;
}

int rg_titlebar_hit(double x, double y, RGTitleBarHit *out, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID, char *err, int errlen) {
    @autoreleasepool {
        if (!out || !handle || !bundleID || bundleIDLen < 1 || !bundleIDAvailable || !processID) { seterr(err, errlen, "invalid title bar hit output"); return -1; }
        memset(out, 0, sizeof(*out));
        *handle = NULL; bundleID[0] = '\0'; *bundleIDAvailable = false; *processID = 0;
        AXUIElementRef system = AXUIElementCreateSystemWide();
        AXUIElementSetMessagingTimeout(system, 0.1f);
        AXUIElementRef hit = NULL;
        AXError copied = AXUIElementCopyElementAtPosition(system, (float)x, (float)y, &hit);
        CFRelease(system);
        if (copied != kAXErrorSuccess || !hit) {
            if (hit) CFRelease(hit);
            seterr(err, errlen, "no accessibility element under the click");
            return -1;
        }
        AXUIElementRef leaf = deepestElementAt(hit, CGPointMake(x, y));
        CFRelease(hit);
        AXUIElementRef win = NULL;
        pid_t pid = 0;
        int resolved = titleBarHitResolve(leaf, out, &win, &pid, err, errlen);
        CFRelease(leaf);
        if (resolved != 0) return -1;
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        NSString *identifier = app.bundleIdentifier;
        if (identifier) {
            const char *utf8 = identifier.UTF8String;
            size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
            if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
                memcpy(bundleID, utf8, needed + 1);
                *bundleIDAvailable = true;
            }
        }
        *processID = (int)pid;
        *handle = (void *)win; // Retained by titleBarHitResolve; released by rg_focused_close.
        return 0;
    }
}

int rg_system_double_click_action_none(void) {
    @autoreleasepool {
        CFPropertyListRef value = CFPreferencesCopyAppValue(CFSTR("AppleActionOnDoubleClick"), kCFPreferencesAnyApplication);
        bool none = value && CFGetTypeID(value) == CFStringGetTypeID() && CFEqual(value, CFSTR("None"));
        if (value) CFRelease(value);
        return none ? 1 : 0;
    }
}

// Green button override. The tap is active, so its callback runs on a dedicated
// thread with its own run loop. Nothing else on the main thread can delay it,
// and the main thread's listener actions cannot stall it. All shared state is
// guarded by gbMutex. The callback never holds the mutex across an Accessibility
// call, so stop can always take it. Each Accessibility call is bounded to 50 ms
// so that the tap never comes close to the system's callback timeout.
static pthread_mutex_t gbMutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t gbReadyCond = PTHREAD_COND_INITIALIZER;
static CFMachPortRef gbTap;               // installed while non-NULL
static CFRunLoopSourceRef gbSource;       // owned by start, released by stop
static CFRunLoopRef gbRunLoop;            // the tap thread's loop while it runs
static pthread_t gbThread;
static bool gbReady, gbStopping;
static bool gbArmed;                      // mouse-down consumed, awaiting mouse-up
static AXUIElementRef gbArmedWindow;      // retained
static NSRect gbArmedButtonFrame;
static bool gbHasPending;                 // a completed click awaits Take
static AXUIElementRef gbPendingWindow;    // retained
static RGRect gbPendingFrame;
static pid_t gbPendingPID;
static const CGEventFlags gbModifierMask = kCGEventFlagMaskShift | kCGEventFlagMaskControl | kCGEventFlagMaskAlternate | kCGEventFlagMaskCommand | kCGEventFlagMaskAlphaShift | kCGEventFlagMaskHelp | kCGEventFlagMaskSecondaryFn | kCGEventFlagMaskNumericPad;

static void gbBind(AXUIElementRef el) { AXUIElementSetMessagingTimeout(el, 0.05f); }

static bool gbCopy(AXUIElementRef el, CFStringRef attr, CFTypeRef *v) {
    *v = NULL;
    gbBind(el);
    return AXUIElementCopyAttributeValue(el, attr, v) == kAXErrorSuccess && *v;
}

static bool gbRect(AXUIElementRef el, NSRect *r) {
    gbBind(el);
    return readRect(el, r);
}

// gbDropArmedLocked releases an armed window. The caller holds gbMutex.
static void gbDropArmedLocked(void) {
    if (gbArmedWindow) CFRelease(gbArmedWindow);
    gbArmedWindow = NULL;
    gbArmed = false;
}

// gbMouseDown returns true when it consumes the press. It runs without gbMutex.
static bool gbMouseDown(CGEventRef event) {
    if (CGEventGetFlags(event) & gbModifierMask) return false;
    CGPoint at = CGEventGetLocation(event);
    AXUIElementRef system = AXUIElementCreateSystemWide();
    AXUIElementSetMessagingTimeout(system, 0.05f);
    AXUIElementRef hit = NULL;
    AXError copied = AXUIElementCopyElementAtPosition(system, (float)at.x, (float)at.y, &hit);
    CFRelease(system);
    if (copied != kAXErrorSuccess || !hit) {
        if (hit) CFRelease(hit);
        return false;
    }
    bool consumed = false;
    CFTypeRef subrole = NULL;
    bool fullScreenButton = gbCopy(hit, CFSTR("AXSubrole"), &subrole) && CFGetTypeID(subrole) == CFStringGetTypeID() && CFEqual(subrole, CFSTR("AXFullScreenButton"));
    if (subrole) CFRelease(subrole);
    NSRect buttonFrame;
    if (fullScreenButton && gbRect(hit, &buttonFrame) && NSWidth(buttonFrame) > 0 && NSHeight(buttonFrame) > 0) {
        AXUIElementRef window = windowElementFor(hit);
        if (window) {
            pthread_mutex_lock(&gbMutex);
            gbDropArmedLocked();
            gbArmedWindow = window;
            gbArmedButtonFrame = buttonFrame;
            gbArmed = true;
            pthread_mutex_unlock(&gbMutex);
            consumed = true;
        }
    }
    CFRelease(hit);
    return consumed;
}

// gbMouseUp returns true when it consumes the release, which it does for every
// release that ends an armed press. It runs without gbMutex around the reads.
static bool gbMouseUp(CGEventRef event) {
    pthread_mutex_lock(&gbMutex);
    if (!gbArmed) {
        pthread_mutex_unlock(&gbMutex);
        return false;
    }
    AXUIElementRef window = gbArmedWindow;
    NSRect buttonFrame = gbArmedButtonFrame;
    gbArmedWindow = NULL;
    gbArmed = false;
    pthread_mutex_unlock(&gbMutex);
    // Releasing outside the button cancels the click, as native buttons do.
    if (!rectContainsPoint(buttonFrame, CGEventGetLocation(event))) {
        CFRelease(window);
        return true;
    }
    NSRect frame;
    pid_t pid = 0;
    if (!gbRect(window, &frame) || AXUIElementGetPid(window, &pid) != kAXErrorSuccess || pid <= 0) {
        CFRelease(window);
        return true;
    }
    pthread_mutex_lock(&gbMutex);
    if (gbPendingWindow) CFRelease(gbPendingWindow);
    gbPendingWindow = window;
    gbPendingFrame = rgRectFromNS(frame);
    gbPendingPID = pid;
    gbHasPending = true;
    pthread_mutex_unlock(&gbMutex);
    return true;
}

static CGEventRef onGreenButtonEvent(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *userData) {
    (void)proxy; (void)userData;
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        // A release may have been lost with the disabled tap, so the armed press is dropped.
        pthread_mutex_lock(&gbMutex);
        if (gbTap) CGEventTapEnable(gbTap, true);
        gbDropArmedLocked();
        pthread_mutex_unlock(&gbMutex);
        return event;
    }
    if (type == kCGEventLeftMouseDown) return gbMouseDown(event) ? NULL : event;
    if (type == kCGEventLeftMouseUp) return gbMouseUp(event) ? NULL : event;
    return event;
}

// gbThreadMain services the tap's run loop until stop asks it to finish. The
// bounded run-in-mode call also guarantees that a stop request whose
// CFRunLoopStop arrived early is noticed within half a second.
static void *gbThreadMain(void *arg) {
    (void)arg;
    @autoreleasepool {
        CFRunLoopRef loop = CFRunLoopGetCurrent();
        pthread_mutex_lock(&gbMutex);
        CFRunLoopSourceRef source = gbSource;
        pthread_mutex_unlock(&gbMutex);
        CFRunLoopAddSource(loop, source, kCFRunLoopCommonModes);
        pthread_mutex_lock(&gbMutex);
        gbRunLoop = loop;
        gbReady = true;
        pthread_cond_broadcast(&gbReadyCond);
        pthread_mutex_unlock(&gbMutex);
        for (;;) {
            pthread_mutex_lock(&gbMutex);
            bool stop = gbStopping;
            pthread_mutex_unlock(&gbMutex);
            if (stop) break;
            CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.5, false);
        }
        CFRunLoopRemoveSource(loop, source, kCFRunLoopCommonModes);
        // Clearing gbRunLoop under the mutex tells stop that the loop may no longer be stopped.
        pthread_mutex_lock(&gbMutex);
        gbRunLoop = NULL;
        pthread_mutex_unlock(&gbMutex);
    }
    return NULL;
}

int rg_green_button_start(char *err, int errlen) {
    @autoreleasepool {
        pthread_mutex_lock(&gbMutex);
        bool installed = gbTap != NULL;
        pthread_mutex_unlock(&gbMutex);
        if (installed) { seterr(err, errlen, "green button override is already started"); return -1; }
        CFMachPortRef tap = CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionDefault,
                                             CGEventMaskBit(kCGEventLeftMouseDown) | CGEventMaskBit(kCGEventLeftMouseUp),
                                             onGreenButtonEvent, NULL);
        if (!tap) { seterr(err, errlen, "could not create the mouse event tap; grant Input Monitoring and Accessibility access and retry"); return -1; }
        CFRunLoopSourceRef source = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, tap, 0);
        if (!source) {
            CFMachPortInvalidate(tap); CFRelease(tap);
            seterr(err, errlen, "could not create a run loop source for the mouse event tap");
            return -1;
        }
        pthread_mutex_lock(&gbMutex);
        gbTap = tap;
        gbSource = source;
        gbReady = false;
        gbStopping = false;
        gbRunLoop = NULL;
        pthread_mutex_unlock(&gbMutex);
        if (pthread_create(&gbThread, NULL, gbThreadMain, NULL) != 0) {
            pthread_mutex_lock(&gbMutex);
            gbTap = NULL;
            gbSource = NULL;
            pthread_mutex_unlock(&gbMutex);
            CFRelease(source);
            CFMachPortInvalidate(tap); CFRelease(tap);
            seterr(err, errlen, "could not start the green button event thread");
            return -1;
        }
        // Start returns only once the source is in the thread's run loop, so no event can be missed.
        pthread_mutex_lock(&gbMutex);
        while (!gbReady) pthread_cond_wait(&gbReadyCond, &gbMutex);
        pthread_mutex_unlock(&gbMutex);
        return 0;
    }
}

void rg_green_button_stop(void) {
    pthread_mutex_lock(&gbMutex);
    if (!gbTap) {
        pthread_mutex_unlock(&gbMutex);
        return;
    }
    gbStopping = true;
    if (gbRunLoop) CFRunLoopStop(gbRunLoop);
    pthread_mutex_unlock(&gbMutex);
    // The mutex is not held across the join, since the callback may be waiting for it.
    pthread_join(gbThread, NULL);
    pthread_mutex_lock(&gbMutex);
    CFMachPortRef tap = gbTap;
    CFRunLoopSourceRef source = gbSource;
    gbTap = NULL;
    gbSource = NULL;
    gbDropArmedLocked();
    if (gbPendingWindow) CFRelease(gbPendingWindow);
    gbPendingWindow = NULL;
    gbHasPending = false;
    pthread_mutex_unlock(&gbMutex);
    // With the thread joined, no callback can run, so the tap can be torn down.
    CFMachPortInvalidate(tap);
    CFRelease(source);
    CFRelease(tap);
}

int rg_green_button_take(RGRect *frame, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID) {
    @autoreleasepool {
        if (!frame || !handle || !bundleID || bundleIDLen < 1 || !bundleIDAvailable || !processID) return 0;
        pthread_mutex_lock(&gbMutex);
        if (!gbHasPending) {
            pthread_mutex_unlock(&gbMutex);
            return 0;
        }
        AXUIElementRef window = gbPendingWindow;
        RGRect pendingFrame = gbPendingFrame;
        pid_t pid = gbPendingPID;
        gbPendingWindow = NULL;
        gbHasPending = false;
        pthread_mutex_unlock(&gbMutex);
        // The handle now belongs to the caller, which releases it with rg_focused_close.
        *frame = pendingFrame;
        *handle = (void *)window;
        *processID = (int)pid;
        bundleID[0] = '\0';
        *bundleIDAvailable = false;
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:pid];
        NSString *identifier = app.bundleIdentifier;
        if (identifier) {
            const char *utf8 = identifier.UTF8String;
            size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
            if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
                memcpy(bundleID, utf8, needed + 1);
                *bundleIDAvailable = true;
            }
        }
        return 1;
    }
}

// New window action. The observer thread has its own run loop and hosts one
// AXObserver source per observed application; it has no event tap. Observers
// are attached from the listener thread, and their callbacks run on the observer
// thread, which queues each created window with a retained element. Every shared
// field is guarded by nwMutex. The mutex is never held across an Accessibility
// call, except for the run-loop source add and remove, which must be atomic with
// the observer list so that stop cannot leave a source on a dead loop.
#define NW_QUEUE_CAP 64
#define NW_HANDLED_CAP 512
typedef struct nwObserver {
    pid_t pid;
    uint64_t generation;
    AXObserverRef observer;      // owned
    AXUIElementRef app;          // owned
    CFRunLoopSourceRef source;   // owned by observer, not retained here
    struct nwObserver *next;
} nwObserver;
typedef struct {
    AXUIElementRef element;      // retained
    pid_t pid;
    CFAbsoluteTime when;
    uint64_t generation;
} nwQueued;
typedef struct {
    pid_t pid;
    CGWindowID windowID;
} nwIdentity;

static pthread_mutex_t nwMutex = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t nwReadyCond = PTHREAD_COND_INITIALIZER;
static pthread_t nwThread;
static CFRunLoopRef nwRunLoop;               // the observer thread's loop while it runs
static bool nwRunning, nwStopping, nwReady;
static nwObserver *nwObservers;
static nwQueued nwQueue[NW_QUEUE_CAP];
static int nwQueueCount;
static uint64_t nwNextGeneration;
static nwIdentity nwHandled[NW_HANDLED_CAP];     // FIFO-evicted
static int nwHandledCount;

static nwObserver *nwFindLocked(pid_t pid) {
    for (nwObserver *o = nwObservers; o; o = o->next) if (o->pid == pid) return o;
    return NULL;
}

static bool nwIsHandledLocked(pid_t pid, CGWindowID windowID) {
    if (!windowID) return false;
    for (int i = 0; i < nwHandledCount; i++) {
        if (nwHandled[i].pid == pid && nwHandled[i].windowID == windowID) return true;
    }
    return false;
}

// Rectangle allows placement without a WindowServer ID, but only known
// identities can be remembered for deduplication.
static void nwRecordHandledLocked(pid_t pid, CGWindowID windowID) {
    if (!windowID) return;
    if (nwHandledCount == NW_HANDLED_CAP) {
        memmove(&nwHandled[0], &nwHandled[1], (NW_HANDLED_CAP - 1) * sizeof(nwHandled[0]));
        nwHandledCount--;
    }
    nwHandled[nwHandledCount++] = (nwIdentity){pid, windowID};
}

// The caller holds nwMutex and has checked that this is the current observation.
static void nwEnqueueLocked(AXUIElementRef element, nwObserver *observation, CFAbsoluteTime when) {
    if (nwQueueCount == NW_QUEUE_CAP) {
        CFRelease(nwQueue[0].element);
        memmove(&nwQueue[0], &nwQueue[1], (NW_QUEUE_CAP - 1) * sizeof(nwQueue[0]));
        nwQueueCount--;
    }
    nwQueue[nwQueueCount++] = (nwQueued){
        (AXUIElementRef)CFRetain(element), observation->pid, when, observation->generation
    };
}

// The observer refcon is the process identifier.
static void onNewWindowCreated(AXObserverRef observer, AXUIElementRef element, CFStringRef notification, void *refcon) {
    (void)notification;
    pthread_mutex_lock(&nwMutex);
    nwObserver *current = nwFindLocked((pid_t)(intptr_t)refcon);
    if (element && !nwStopping && current && current->observer == observer) {
        nwEnqueueLocked(element, current, CFAbsoluteTimeGetCurrent());
    }
    pthread_mutex_unlock(&nwMutex);
}

static void nwNoop(CFRunLoopTimerRef timer, void *info) { (void)timer; (void)info; }

// nwThreadMain services the run loop until stop asks it to finish. A timer that
// never fires keeps CFRunLoopRunInMode from returning immediately while no
// observer is attached. On exit it removes the remaining observer sources from
// this loop, while the loop still exists.
static void *nwThreadMain(void *arg) {
    (void)arg;
    @autoreleasepool {
        CFRunLoopRef loop = CFRunLoopGetCurrent();
        CFRunLoopTimerRef keepAlive = CFRunLoopTimerCreate(kCFAllocatorDefault, CFAbsoluteTimeGetCurrent() + 1e9, 1e9, 0, 0, nwNoop, NULL);
        CFRunLoopAddTimer(loop, keepAlive, kCFRunLoopCommonModes);
        pthread_mutex_lock(&nwMutex);
        nwRunLoop = loop;
        nwReady = true;
        pthread_cond_broadcast(&nwReadyCond);
        pthread_mutex_unlock(&nwMutex);
        for (;;) {
            pthread_mutex_lock(&nwMutex);
            bool stop = nwStopping;
            pthread_mutex_unlock(&nwMutex);
            if (stop) break;
            CFRunLoopRunInMode(kCFRunLoopDefaultMode, 0.5, false);
        }
        pthread_mutex_lock(&nwMutex);
        for (nwObserver *o = nwObservers; o; o = o->next) CFRunLoopRemoveSource(loop, o->source, kCFRunLoopCommonModes);
        nwRunLoop = NULL;
        pthread_mutex_unlock(&nwMutex);
        CFRunLoopRemoveTimer(loop, keepAlive, kCFRunLoopCommonModes);
        CFRelease(keepAlive);
    }
    return NULL;
}

// The disabledApps activation observer, as upstream's ApplicationToggle installs
// its own. The block runs on the posting thread, the main thread, which the
// listener's run loop services. Only the latest activation is kept, this process's
// own included, so its windows resume the shortcuts.
static pthread_mutex_t activationMutex = PTHREAD_MUTEX_INITIALIZER;
static id activationToken;
static NSString *activationBundleID;
static bool activationPending;

void rg_app_activation_stop(void) {
    @autoreleasepool {
        if (activationToken) {
            [[[NSWorkspace sharedWorkspace] notificationCenter] removeObserver:activationToken];
            activationToken = nil;
        }
        pthread_mutex_lock(&activationMutex);
        [activationBundleID release];
        activationBundleID = nil;
        activationPending = false;
        pthread_mutex_unlock(&activationMutex);
    }
}

void rg_app_activation_start(void) {
    @autoreleasepool {
        rg_app_activation_stop();
        activationToken = [[[NSWorkspace sharedWorkspace] notificationCenter]
            addObserverForName:NSWorkspaceDidActivateApplicationNotification object:nil queue:nil
            usingBlock:^(NSNotification *note) {
                NSRunningApplication *app = note.userInfo[NSWorkspaceApplicationKey];
                if (!app) return;
                NSString *identifier = [app.bundleIdentifier copy];
                pthread_mutex_lock(&activationMutex);
                [activationBundleID release];
                activationBundleID = identifier; // owned
                activationPending = true;
                pthread_mutex_unlock(&activationMutex);
            }];
    }
}

bool rg_app_activation_take(char *bundleID, int bundleIDLen, bool *available) {
    @autoreleasepool {
        if (!bundleID || bundleIDLen < 1 || !available) return false;
        bundleID[0] = '\0';
        *available = false;
        pthread_mutex_lock(&activationMutex);
        bool pending = activationPending;
        NSString *identifier = [activationBundleID autorelease]; // ownership moves here
        activationPending = false;
        activationBundleID = nil;
        pthread_mutex_unlock(&activationMutex);
        const char *utf8 = identifier.UTF8String;
        size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
        if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
            memcpy(bundleID, utf8, needed + 1);
            *available = true;
        }
        return pending;
    }
}

// NSWorkspace application notifications feed the new window action. Blocks run
// on the posting thread, the main thread, as the title-bar activation observer
// does, so the listener's run loop services them. The events are queued under
// their own mutex and taken by Go from Poll.
#define NW_EVENT_CAP 64
static pthread_mutex_t nwEventMutex = PTHREAD_MUTEX_INITIALIZER;
static RGWorkspaceEvent nwEvents[NW_EVENT_CAP];
static int nwEventHead, nwEventCount;
static id nwWorkspaceTokens[3];

// Own events are dropped here. When the queue is full the oldest event goes, and
// the scan in Go still finds launches and quits.
static void nwPushEvent(int kind, pid_t pid, bool regular) {
    if (pid <= 0 || pid == getpid()) return;
    pthread_mutex_lock(&nwEventMutex);
    if (nwEventCount == NW_EVENT_CAP) {
        nwEventHead = (nwEventHead + 1) % NW_EVENT_CAP;
        nwEventCount--;
    }
    nwEvents[(nwEventHead + nwEventCount) % NW_EVENT_CAP] = (RGWorkspaceEvent){kind, (int)pid, regular};
    nwEventCount++;
    pthread_mutex_unlock(&nwEventMutex);
}

static void nwObserveWorkspace(void) {
    NSNotificationCenter *center = [[NSWorkspace sharedWorkspace] notificationCenter];
    NSString *names[3] = {NSWorkspaceDidLaunchApplicationNotification, NSWorkspaceDidActivateApplicationNotification, NSWorkspaceDidTerminateApplicationNotification};
    int kinds[3] = {RG_WORKSPACE_LAUNCH, RG_WORKSPACE_ACTIVATE, RG_WORKSPACE_TERMINATE};
    for (int i = 0; i < 3; i++) {
        int kind = kinds[i];
        nwWorkspaceTokens[i] = [center addObserverForName:names[i] object:nil queue:nil
            usingBlock:^(NSNotification *note) {
                NSRunningApplication *app = note.userInfo[NSWorkspaceApplicationKey];
                if (!app) return;
                nwPushEvent(kind, app.processIdentifier, app.activationPolicy == NSApplicationActivationPolicyRegular);
            }];
    }
}

// Removes the observers and drops queued events, so no event outlives the source.
static void nwUnobserveWorkspace(void) {
    NSNotificationCenter *center = [[NSWorkspace sharedWorkspace] notificationCenter];
    for (int i = 0; i < 3; i++) {
        if (nwWorkspaceTokens[i]) {
            [center removeObserver:nwWorkspaceTokens[i]];
            nwWorkspaceTokens[i] = nil;
        }
    }
    pthread_mutex_lock(&nwEventMutex);
    nwEventHead = 0;
    nwEventCount = 0;
    pthread_mutex_unlock(&nwEventMutex);
}

int rg_new_window_take_workspace_events(RGWorkspaceEvent *out, int cap) {
    if (!out || cap <= 0) return 0;
    pthread_mutex_lock(&nwEventMutex);
    int taken = 0;
    while (taken < cap && nwEventCount > 0) {
        out[taken++] = nwEvents[nwEventHead];
        nwEventHead = (nwEventHead + 1) % NW_EVENT_CAP;
        nwEventCount--;
    }
    pthread_mutex_unlock(&nwEventMutex);
    return taken;
}

int rg_new_window_start(char *err, int errlen) {
    @autoreleasepool {
        pthread_mutex_lock(&nwMutex);
        bool running = nwRunning;
        if (!running) {
            nwRunning = true;
            nwStopping = false;
            nwReady = false;
            nwRunLoop = NULL;
        }
        pthread_mutex_unlock(&nwMutex);
        if (running) { seterr(err, errlen, "new window action is already started"); return -1; }
        if (pthread_create(&nwThread, NULL, nwThreadMain, NULL) != 0) {
            pthread_mutex_lock(&nwMutex);
            nwRunning = false;
            pthread_mutex_unlock(&nwMutex);
            seterr(err, errlen, "could not start the new window observer thread");
            return -1;
        }
        // Start returns only once the thread's run loop exists, so observers can be attached.
        pthread_mutex_lock(&nwMutex);
        while (!nwReady) pthread_cond_wait(&nwReadyCond, &nwMutex);
        pthread_mutex_unlock(&nwMutex);
        nwObserveWorkspace();
        return 0;
    }
}

void rg_new_window_stop(void) {
    nwUnobserveWorkspace();
    pthread_mutex_lock(&nwMutex);
    if (!nwRunning) {
        pthread_mutex_unlock(&nwMutex);
        return;
    }
    nwStopping = true;
    if (nwRunLoop) CFRunLoopStop(nwRunLoop);
    pthread_mutex_unlock(&nwMutex);
    // Not held across the join, since a callback may be waiting for the mutex.
    pthread_join(nwThread, NULL);
    // With the thread joined, the observer list and queues are detached under the
    // mutex and released after it is dropped, since AX calls may take time.
    pthread_mutex_lock(&nwMutex);
    nwObserver *observers = nwObservers;
    nwObservers = NULL;
    int queued = nwQueueCount;
    nwQueued queue[NW_QUEUE_CAP];
    memcpy(queue, nwQueue, sizeof(queue));
    nwQueueCount = 0;
    nwHandledCount = 0;
    nwRunning = false;
    nwStopping = false;
    nwReady = false;
    pthread_mutex_unlock(&nwMutex);
    for (nwObserver *o = observers; o;) {
        nwObserver *next = o->next;
        AXObserverRemoveNotification(o->observer, o->app, kAXWindowCreatedNotification);
        CFRelease(o->app);
        CFRelease(o->observer);
        free(o);
        o = next;
    }
    for (int i = 0; i < queued; i++) CFRelease(queue[i].element);
}

int rg_new_window_observe(int pid) {
    @autoreleasepool {
        if (pid <= 0) return -1;
        pthread_mutex_lock(&nwMutex);
        bool ready = nwRunning && !nwStopping && nwRunLoop != NULL;
        bool known = nwFindLocked((pid_t)pid) != NULL;
        pthread_mutex_unlock(&nwMutex);
        if (!ready) return -1;
        if (known) return 0;
        AXObserverRef observer = NULL;
        if (AXObserverCreate((pid_t)pid, onNewWindowCreated, &observer) != kAXErrorSuccess || !observer) return -1;
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
        AXUIElementSetMessagingTimeout(app, 0.25f);
        AXError added = AXObserverAddNotification(observer, app, kAXWindowCreatedNotification, (void *)(intptr_t)pid);
        if (added != kAXErrorSuccess) {
            CFRelease(app);
            CFRelease(observer);
            // A newly launched application may not have its accessibility server up yet.
            return added == kAXErrorCannotComplete ? 1 : -1;
        }
        nwObserver *entry = malloc(sizeof(*entry));
        if (!entry) {
            AXObserverRemoveNotification(observer, app, kAXWindowCreatedNotification);
            CFRelease(app);
            CFRelease(observer);
            return -1;
        }
        entry->pid = (pid_t)pid;
        entry->observer = observer;
        entry->app = app;
        entry->source = AXObserverGetRunLoopSource(observer);
        pthread_mutex_lock(&nwMutex);
        bool usable = nwRunning && !nwStopping && nwRunLoop != NULL;
        if (usable) {
            entry->generation = ++nwNextGeneration;
            entry->next = nwObservers;
            nwObservers = entry;
            CFRunLoopAddSource(nwRunLoop, entry->source, kCFRunLoopCommonModes);
            CFRunLoopWakeUp(nwRunLoop);
        }
        pthread_mutex_unlock(&nwMutex);
        if (usable) return 0;
        free(entry);
        AXObserverRemoveNotification(observer, app, kAXWindowCreatedNotification);
        CFRelease(app);
        CFRelease(observer);
        return -1;
    }
}

void rg_new_window_unobserve(int pid) {
    AXUIElementRef discarded[NW_QUEUE_CAP];
    int discardedCount = 0;
    pthread_mutex_lock(&nwMutex);
    nwObserver **link = &nwObservers;
    while (*link && (*link)->pid != (pid_t)pid) link = &(*link)->next;
    nwObserver *entry = *link;
    if (entry) {
        *link = entry->next;
        // Once the thread has exited it has already removed the sources, so none is left to remove.
        if (nwRunLoop) CFRunLoopRemoveSource(nwRunLoop, entry->source, kCFRunLoopCommonModes);
    }
    int kept = 0;
    for (int i = 0; i < nwQueueCount; i++) {
        if (nwQueue[i].pid == pid) discarded[discardedCount++] = nwQueue[i].element;
        else nwQueue[kept++] = nwQueue[i];
    }
    nwQueueCount = kept;
    kept = 0;
    for (int i = 0; i < nwHandledCount; i++) {
        if (nwHandled[i].pid != pid) nwHandled[kept++] = nwHandled[i];
    }
    nwHandledCount = kept;
    pthread_mutex_unlock(&nwMutex);
    for (int i = 0; i < discardedCount; i++) CFRelease(discarded[i]);
    if (!entry) return;
    AXObserverRemoveNotification(entry->observer, entry->app, kAXWindowCreatedNotification);
    CFRelease(entry->app);
    CFRelease(entry->observer);
    free(entry);
}

int rg_running_regular_apps(int *pids, bool *finishedLaunching, int cap) {
    @autoreleasepool {
        pid_t own = getpid();
        int count = 0;
        for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
            if (app.activationPolicy != NSApplicationActivationPolicyRegular) continue;
            pid_t pid = app.processIdentifier;
            if (pid <= 0 || pid == own) continue;
            if (pids && finishedLaunching && count < cap) {
                pids[count] = (int)pid;
                finishedLaunching[count] = app.isFinishedLaunching;
            }
            count++;
        }
        return count;
    }
}

int rg_app_existing_windows_enqueue(int pid) {
    @autoreleasepool {
        if (pid <= 0) return -1;
        pthread_mutex_lock(&nwMutex);
        nwObserver *current = nwFindLocked((pid_t)pid);
        uint64_t generation = current && !nwStopping ? current->generation : 0;
        pthread_mutex_unlock(&nwMutex);
        if (generation == 0) return -1;
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
        if (!app) return -1;
        AXUIElementSetMessagingTimeout(app, 0.1f);
        CFTypeRef rawWindows = NULL;
        bool listed = readValue(app, kAXWindowsAttribute, &rawWindows) && CFGetTypeID(rawWindows) == CFArrayGetTypeID();
        CFRelease(app);
        if (!listed) {
            if (rawWindows) CFRelease(rawWindows);
            return -1;
        }
        CFAbsoluteTime now = CFAbsoluteTimeGetCurrent();
        CFArrayRef list = (CFArrayRef)rawWindows;
        pthread_mutex_lock(&nwMutex);
        current = nwFindLocked((pid_t)pid);
        bool stillObserved = current && current->generation == generation && !nwStopping;
        if (stillObserved) {
            for (CFIndex i = 0; i < CFArrayGetCount(list); i++) {
                AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(list, i);
                if (window && CFGetTypeID(window) == AXUIElementGetTypeID()) nwEnqueueLocked(window, current, now);
            }
        }
        pthread_mutex_unlock(&nwMutex);
        CFRelease(rawWindows);
        return stillObserved ? 0 : -1;
    }
}

// These readers run under the timeout set by nwProbe. The Go probe decides
// which reads are needed; unavailable boolean attributes report false.
RGNewWindowRole rg_new_window_read_role(void *handle) {
    AXUIElementRef win = (AXUIElementRef)handle;
    CFTypeRef role = NULL, subrole = NULL;
    RGNewWindowRole result = {0};
    if (readValue(win, kAXRoleAttribute, &role)) {
        result.window = CFEqual(role, kAXWindowRole);
        result.sheet = CFEqual(role, CFSTR("AXSheet"));
    }
    if (readValue(win, kAXSubroleAttribute, &subrole)) {
        result.standard = CFEqual(subrole, kAXStandardWindowSubrole);
        result.sheet = result.sheet || CFEqual(subrole, CFSTR("AXSheet"));
    }
    if (role) CFRelease(role);
    if (subrole) CFRelease(subrole);
    return result;
}

bool rg_new_window_is_minimized(void *handle) {
    bool value = false;
    return axBoolValue((AXUIElementRef)handle, kAXMinimizedAttribute, &value) && value;
}

// Hold the candidate and its short timeout across Go's eligibility probe.
static bool nwProbe(AXUIElementRef win, RGRect *frame, CGWindowID *windowID) {
    AXUIElementSetMessagingTimeout(win, 0.1f);
    bool ok = rg_new_window_probe((void *)win, frame);
    if (ok && _AXUIElementGetWindow(win, windowID) != kAXErrorSuccess) *windowID = 0;
    AXUIElementSetMessagingTimeout(win, 0);
    return ok;
}

int rg_new_window_take(double minAgeSeconds, RGRect *frame, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID, int *verdict) {
    @autoreleasepool {
        if (!frame || !handle || !bundleID || bundleIDLen < 1 || !bundleIDAvailable || !processID || !verdict) return 0;
        *handle = NULL;
        bundleID[0] = '\0';
        *bundleIDAvailable = false;
        *processID = 0;
        *verdict = 0;
        pthread_mutex_lock(&nwMutex);
        if (nwQueueCount == 0 || CFAbsoluteTimeGetCurrent() - nwQueue[0].when < minAgeSeconds) {
            pthread_mutex_unlock(&nwMutex);
            return 0;
        }
        nwQueued item = nwQueue[0];
        memmove(&nwQueue[0], &nwQueue[1], (NW_QUEUE_CAP - 1) * sizeof(nwQueue[0]));
        nwQueueCount--;
        pthread_mutex_unlock(&nwMutex);

        // A due window may be a tab the user is still dragging. Drop this
        // observation before probing or recording it as handled.
        if (CGEventSourceButtonState(kCGEventSourceStateCombinedSessionState, kCGMouseButtonLeft)) {
            CFRelease(item.element);
            return 1;
        }
        RGRect windowFrame = {0};
        CGWindowID windowID = 0;
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:item.pid];
        bool probed = app && !app.terminated && nwProbe(item.element, &windowFrame, &windowID);
        pthread_mutex_lock(&nwMutex);
        nwObserver *current = nwFindLocked(item.pid);
        bool apply = probed && !nwStopping && current && current->generation == item.generation
            && !nwIsHandledLocked(item.pid, windowID);
        if (apply) nwRecordHandledLocked(item.pid, windowID);
        pthread_mutex_unlock(&nwMutex);
        if (!apply) {
            CFRelease(item.element);
            return 1;
        }
        *verdict = 1;
        *frame = windowFrame;
        // The queue's reference now belongs to the caller, released with rg_focused_close.
        *handle = (void *)item.element;
        *processID = (int)item.pid;
        NSString *identifier = app.bundleIdentifier;
        if (identifier) {
            const char *utf8 = identifier.UTF8String;
            size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
            if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
                memcpy(bundleID, utf8, needed + 1);
                *bundleIDAvailable = true;
            }
        }
        return 1;
    }
}

// Drag snapping. The tap is listen-only and runs on the main run loop, like the
// title bar tap, so it is serviced while the listener waits in rg_hotkeys_next.
// Events go into a fixed ring that the listener drains with rg_snap_take. The
// ring is guarded by a mutex, although the tap and the drain both run on the main
// thread today.
#define RG_SNAP_RING 256
static CFMachPortRef snapTap;
static CFRunLoopSourceRef snapSource;
static RGSnapEvent snapRing[RG_SNAP_RING];
static int snapHead;
static int snapCount;
static pthread_mutex_t snapMutex = PTHREAD_MUTEX_INITIALIZER;

// snapEvictOldestDragged removes the oldest dragged event from the ring. It
// returns false when the ring holds no dragged event. The caller holds snapMutex.
static bool snapEvictOldestDragged(void) {
    for (int i = 0; i < snapCount; i++) {
        if (snapRing[(snapHead + i) % RG_SNAP_RING].kind != RG_SNAP_DRAGGED) continue;
        for (int j = i; j < snapCount - 1; j++) {
            snapRing[(snapHead + j) % RG_SNAP_RING] = snapRing[(snapHead + j + 1) % RG_SNAP_RING];
        }
        snapCount--;
        return true;
    }
    return false;
}

// snapRecord appends one event. When the ring is full, a dragged event is evicted
// to make room, and an incoming dragged event is dropped when there is nothing to
// evict. Down, up and key-down events are kept unless the ring holds only such
// events, which needs more than RG_SNAP_RING of them between two drains; the
// oldest one is then dropped as the last resort.
static void snapRecord(RGSnapEvent ev) {
    pthread_mutex_lock(&snapMutex);
    if (snapCount == RG_SNAP_RING && !snapEvictOldestDragged()) {
        if (ev.kind == RG_SNAP_DRAGGED) { pthread_mutex_unlock(&snapMutex); return; }
        snapHead = (snapHead + 1) % RG_SNAP_RING;
        snapCount--;
    }
    snapRing[(snapHead + snapCount) % RG_SNAP_RING] = ev;
    snapCount++;
    pthread_mutex_unlock(&snapMutex);
}

// Mission Control drag filter (upstream issue #9). A port of upstream
// SnappingManager.filter(event:), which runs only when missionControlDragging is
// off, on an active tap. While the pointer is held at the top edge of the main
// screen, where Mission Control's trigger sits, an upward drag of more than the
// allowed off-screen distance is held one point below that edge, and so is any
// drag for disallowedMs milliseconds after it. State is the previous drag's y,
// which is the y the filter kept, and the expiry in uptime milliseconds.
typedef struct {
    bool hasPrevY;
    double prevY;
    uint64_t expiresAtMs;
} RGMCDragState;
static RGMCDragState mcDragState;
static double mcAllowedOffscreen = 25;
static uint64_t mcDisallowedMs = 250;
static bool snapFilterActive;

// CGEvent timestamps count nanoseconds of system uptime.
double rg_snap_event_clock(void) {
    return (double)clock_gettime_nsec_np(CLOCK_UPTIME_RAW) / 1e9;
}

static uint64_t rgUptimeMs(void) {
    return clock_gettime_nsec_np(CLOCK_UPTIME_RAW) / 1000000ULL;
}

// rgMCDragStep is filter(event:) for one event. kind is RG_SNAP_UP or
// RG_SNAP_DRAGGED, and other kinds are not filtered. y and deltaY are the event's
// location y and mouse delta, minY is the flipped minimum y of the main screen, and
// nowMs is the uptime. It writes the y that the event keeps, and returns true when
// the event was moved to minY + 1.
static bool rgMCDragStep(int kind, double y, double deltaY, double minY, uint64_t nowMs, double *outY) {
    *outY = y;
    if (kind == RG_SNAP_UP) {
        mcDragState.hasPrevY = false;
        return false;
    }
    if (kind != RG_SNAP_DRAGGED) return false;
    bool moved = false;
    if (y == minY && mcDragState.hasPrevY && mcDragState.prevY == minY) {
        if (deltaY < -mcAllowedOffscreen) {
            y = minY + 1;
            mcDragState.expiresAtMs = nowMs + mcDisallowedMs;
            moved = true;
        } else if (!(nowMs > mcDragState.expiresAtMs)) {
            y = minY + 1;
            moved = true;
        }
    }
    mcDragState.hasPrevY = true;
    mcDragState.prevY = y;
    *outY = y;
    return moved;
}

// rgMainScreenMinY is the flipped minimum y of the main screen, as upstream reads
// NSScreen.main.frame.screenFlipped.minY. It returns false when there is no main
// screen.
static bool rgMainScreenMinY(double *out) {
    NSScreen *mainScreen = [NSScreen mainScreen];
    NSArray<NSScreen *> *screens = [NSScreen screens];
    if (!mainScreen || !screens.count) return false;
    *out = NSMaxY(screens[0].frame) - NSMaxY(mainScreen.frame);
    return true;
}

// rgMCDragFilterEvent applies the filter to a mouse event of the active tap, and
// moves the event's location when the filter does. When there is no main screen,
// a drag is left as it is and the filter state is not updated, as upstream's
// guard does.
static void rgMCDragFilterEvent(CGEventRef event, CGEventType type) {
    int kind;
    if (type == kCGEventLeftMouseUp) {
        kind = RG_SNAP_UP;
    } else if (type == kCGEventLeftMouseDragged) {
        kind = RG_SNAP_DRAGGED;
    } else {
        return;
    }
    double minY = 0;
    if (kind == RG_SNAP_DRAGGED && !rgMainScreenMinY(&minY)) return;
    CGPoint p = CGEventGetLocation(event);
    double deltaY = CGEventGetDoubleValueField(event, kCGMouseEventDeltaY);
    double y = p.y;
    if (rgMCDragStep(kind, p.y, deltaY, minY, rgUptimeMs(), &y)) {
        CGEventSetLocation(event, CGPointMake(p.x, y));
    }
}

static CGEventRef onSnapEvent(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *userData) {
    (void)proxy; (void)userData;
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        if (snapTap) CGEventTapEnable(snapTap, true);
        return event;
    }
    if (snapFilterActive) rgMCDragFilterEvent(event, type);
    RGSnapEvent ev;
    memset(&ev, 0, sizeof(ev));
    switch (type) {
        case kCGEventLeftMouseDown: ev.kind = RG_SNAP_DOWN; break;
        case kCGEventLeftMouseUp: ev.kind = RG_SNAP_UP; break;
        case kCGEventLeftMouseDragged: ev.kind = RG_SNAP_DRAGGED; break;
        case kCGEventKeyDown: ev.kind = RG_SNAP_KEYDOWN; break;
        default: return event;
    }
    if (ev.kind != RG_SNAP_KEYDOWN) {
        CGPoint p = CGEventGetLocation(event);
        ev.x = p.x; ev.y = p.y;
        ev.hasLocation = true;
    }
    ev.flags = CGEventGetFlags(event) & 0xffff0000ULL;
    ev.timestamp = (double)CGEventGetTimestamp(event) / 1e9;
    if (ev.kind == RG_SNAP_KEYDOWN) {
        ev.keycode = CGEventGetIntegerValueField(event, kCGKeyboardEventKeycode);
    }
    if (ev.kind == RG_SNAP_DOWN) {
        ev.windowID = (uint32_t)CGEventGetIntegerValueField(event, kCGMouseEventWindowUnderMousePointerThatCanHandleThisEvent);
    }
    snapRecord(ev);
    return event;
}

int rg_snap_start(bool active, double allowedOffscreen, int disallowedMs, char *err, int errlen) {
    @autoreleasepool {
        if (snapTap) { seterr(err, errlen, "drag snapping listener is already started"); return -1; }
        CGEventMask mask = CGEventMaskBit(kCGEventLeftMouseDown) | CGEventMaskBit(kCGEventLeftMouseUp) |
                           CGEventMaskBit(kCGEventLeftMouseDragged) | CGEventMaskBit(kCGEventKeyDown);
        // An active tap may modify events, so it needs Accessibility access; a
        // listen-only tap needs Input Monitoring.
        CGEventTapOptions options = active ? kCGEventTapOptionDefault : kCGEventTapOptionListenOnly;
        snapTap = CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, options,
                                   mask, onSnapEvent, NULL);
        if (!snapTap) {
            if (active) seterr(err, errlen, "could not create the active mouse and keyboard event tap; grant Accessibility access and retry");
            else seterr(err, errlen, "could not create the mouse and keyboard event tap; grant Input Monitoring access and retry");
            return -1;
        }
        snapSource = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, snapTap, 0);
        if (!snapSource) {
            CFMachPortInvalidate(snapTap); CFRelease(snapTap); snapTap = NULL;
            seterr(err, errlen, "could not create a run loop source for the mouse event tap");
            return -1;
        }
        mcAllowedOffscreen = allowedOffscreen;
        mcDisallowedMs = disallowedMs < 0 ? 0 : (uint64_t)disallowedMs;
        mcDragState = (RGMCDragState){0};
        snapFilterActive = active;
        CFRunLoopAddSource(CFRunLoopGetMain(), snapSource, kCFRunLoopCommonModes);
        pthread_mutex_lock(&snapMutex);
        snapHead = 0;
        snapCount = 0;
        pthread_mutex_unlock(&snapMutex);
        return 0;
    }
}

void rg_snap_stop(void) {
    if (snapSource) {
        CFRunLoopRemoveSource(CFRunLoopGetMain(), snapSource, kCFRunLoopCommonModes);
        CFRelease(snapSource); snapSource = NULL;
    }
    if (snapTap) {
        CFMachPortInvalidate(snapTap);
        CFRelease(snapTap); snapTap = NULL;
    }
    snapFilterActive = false;
    mcDragState = (RGMCDragState){0};
    pthread_mutex_lock(&snapMutex);
    snapHead = 0;
    snapCount = 0;
    pthread_mutex_unlock(&snapMutex);
}

void rg_snap_set_mc_params(double allowedOffscreen, int disallowedMs) {
    mcAllowedOffscreen = allowedOffscreen;
    mcDisallowedMs = disallowedMs < 0 ? 0 : (uint64_t)disallowedMs;
}

void rg_mc_filter_reset(double allowedOffscreen, int disallowedMs) {
    mcAllowedOffscreen = allowedOffscreen;
    mcDisallowedMs = disallowedMs < 0 ? 0 : (uint64_t)disallowedMs;
    mcDragState = (RGMCDragState){0};
}

int rg_mc_filter_step(int kind, double y, double deltaY, double minY, uint64_t nowMs, double *outY) {
    return rgMCDragStep(kind, y, deltaY, minY, nowMs, outY) ? 1 : 0;
}

int rg_snap_take(RGSnapEvent *out, int max) {
    if (!out || max <= 0) return 0;
    pthread_mutex_lock(&snapMutex);
    int n = snapCount < max ? snapCount : max;
    for (int i = 0; i < n; i++) out[i] = snapRing[(snapHead + i) % RG_SNAP_RING];
    snapHead = (snapHead + n) % RG_SNAP_RING;
    snapCount -= n;
    pthread_mutex_unlock(&snapMutex);
    return n;
}

bool rg_window_server_frame(uint32_t windowID, RGRect *out) {
    @autoreleasepool {
        if (!out || windowID == 0) return false;
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, (CGWindowID)windowID);
        if (!list) return false;
        bool found = false;
        for (CFIndex i = 0; i < CFArrayGetCount(list) && !found; i++) {
            CFDictionaryRef info = (CFDictionaryRef)CFArrayGetValueAtIndex(list, i);
            CFNumberRef number = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowNumber);
            CFDictionaryRef boundsRef = (CFDictionaryRef)CFDictionaryGetValue(info, kCGWindowBounds);
            if (!number || !boundsRef) continue;
            int64_t listed = 0;
            if (!CFNumberGetValue(number, kCFNumberSInt64Type, &listed) || (uint32_t)listed != windowID) continue;
            CGRect bounds;
            if (!CGRectMakeWithDictionaryRepresentation(boundsRef, &bounds)) continue;
            *out = (RGRect){bounds.origin.x, bounds.origin.y, bounds.size.width, bounds.size.height};
            found = true;
        }
        CFRelease(list);
        return found;
    }
}

int rg_focused_frame(void *handle, RGRect *out) {
    @autoreleasepool {
        if (!handle || !out) return -1;
        AXUIElementRef win = (__bridge AXUIElementRef)handle;
        AXUIElementSetMessagingTimeout(win, 0.1f);
        NSRect r;
        if (!readRect(win, &r)) return -1;
        *out = (RGRect){r.origin.x, r.origin.y, r.size.width, r.size.height};
        return 0;
    }
}

int rg_focused_set_frame(void *handle, RGRect target, bool adjustPosition, bool restoreEnhancedUI, char *err, int errlen) {
    @autoreleasepool {
        if (!handle) { seterr(err, errlen, "window is not available to move"); return -1; }
        AXUIElementRef win = (__bridge AXUIElementRef)handle;
        CGPoint p = CGPointMake(target.x, target.y);
        CGSize s = CGSizeMake(target.w, target.h);
        AXError position = kAXErrorSuccess;
        rgEnhancedUIScope enhanced;
        rgEnhancedUIBegin(win, restoreEnhancedUI, &enhanced);
        if (adjustPosition) position = put(win, kAXPositionAttribute, kAXValueCGPointType, &p);
        AXError size = put(win, kAXSizeAttribute, kAXValueCGSizeType, &s);
        rgEnhancedUIEnd(&enhanced);
        if (position != kAXErrorSuccess || size != kAXErrorSuccess) {
            snprintf(err, errlen, "window move failed (AX errors %d/%d)", (int)position, (int)size);
            return -1;
        }
        return 0;
    }
}

void *rg_focused_retain(void *handle) {
    return handle ? (void *)CFRetain((CFTypeRef)handle) : NULL;
}

// rg_focused_fullscreen reads whether the focused window of the frontmost application
// is in full screen, and its Accessibility frame. It returns 0 on success and -1 when
// Accessibility is not trusted or there is no focused window. A frame that cannot be
// read is reported as an empty rectangle, which the drag gate treats as unknown.
int rg_focused_fullscreen(bool *fullScreen, RGRect *frame) {
    @autoreleasepool {
        if (!fullScreen || !frame) return -1;
        *fullScreen = false;
        *frame = (RGRect){0, 0, 0, 0};
        if (!AXIsProcessTrusted()) return -1;
        NSRunningApplication *app = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!app) return -1;
        AXUIElementRef appEl = AXUIElementCreateApplication(app.processIdentifier), win = NULL;
        AXUIElementSetMessagingTimeout(appEl, 0.1f);
        bool found = readValue(appEl, kAXFocusedWindowAttribute, (CFTypeRef *)&win);
        CFRelease(appEl);
        if (!found || !win) return -1;
        bool flag = false;
        *fullScreen = axBoolValue(win, CFSTR("AXFullScreen"), &flag) && flag;
        NSRect r;
        if (readRect(win, &r)) *frame = (RGRect){r.origin.x, r.origin.y, r.size.width, r.size.height};
        CFRelease(win);
        return 0;
    }
}

// Drag-snap preview footprint. A port of upstream FootprintWindow: a borderless,
// non-activating panel with a fill, a border, and fades on show and hide. With
// footprintBlur it holds a blurred material (an NSVisualEffectView behind the
// window) tinted by the fill, and a shadow drawn outside the zone; the panel is
// then larger than the zone by the shadow's padding on each side.
//
// During a geometry transition the panel stays fixed on the destination
// display. The timer updates the zone, material, border and shadow together.
// Accessibility is read on each show. A change of system appearance
// re-applies the look at once.
//
// Frames are in the flipped, top-left-origin space of rg_displays. The panel uses
// Cocoa's bottom-left space, so each frame is converted with convert, which is its
// own inverse: the map sends a flipped top edge to top minus the maximum edge in
// both directions.
//
// The listener does not run an NSApp event loop; it pumps Carbon events in
// rg_hotkeys_next. Core Animation runs on the window server, and a fade's
// completion runs when the main thread's run loop turns, which the pump does. Each
// show and hide calls displayIfNeeded and flushes the core animation transaction
// to put the frame on screen now.

// footprintShadowPadding is FootprintStyle.shadowPadding: the margin around the
// zone that the blur's shadow needs, on each side.
static const CGFloat footprintShadowPadding = 96;
// footprintShadowRadius and footprintShadowOffsetY are FootprintStyle's shadow.
static const CGFloat footprintShadowRadius = 32;
static const CGFloat footprintShadowOffsetY = -8;

// RGFootprintPanel ignores the screen constraint, as upstream's FootprintWindow
// overrides constrainFrameRect, so the footprint sits exactly on the zone even
// when it reaches a screen edge.
@interface RGFootprintPanel : NSPanel
@end

@implementation RGFootprintPanel
- (NSRect)constrainFrameRect:(NSRect)frameRect toScreen:(NSScreen *)screen {
    return frameRect;
}
@end

static void footprintApplyLook(void);

// RGFootprintRootView is the panel's content view. It applies the look again when
// the effective appearance changes, as upstream's FootprintContentView does.
@interface RGFootprintRootView : NSView
@end

@implementation RGFootprintRootView
- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    footprintApplyLook();
}
@end

static RGFootprintPanel *footprintPanel = nil;
// footprintRoot's layer opacity is the footprint's alpha, which the fades animate.
static RGFootprintRootView *footprintRoot = nil;
// footprintShadowView's container is masked to the outside of the zone.
static NSView *footprintShadowView = nil;
static CALayer *footprintShadowContainer = nil;
static CAShapeLayer *footprintCutout = nil;
static CALayer *footprintShadow = nil;
// footprintSurface is the zone, clipped to the rounded corners. It holds the
// material and the decoration.
static NSView *footprintSurface = nil;
static NSVisualEffectView *footprintEffect = nil;
static CAShapeLayer *footprintDecoration = nil;
// footprintLastStyle is the style of the latest show, which the look is applied from.
static RGFootprintStyle footprintLastStyle;
static bool footprintHasStyle = false;
// footprintShowing is true from a show until the next hide. footprintGeneration
// counts the shows and hides, so a fade-out that finishes after a newer show or
// hide does not order the panel out.
static bool footprintShowing = false;
static bool footprintHolding = false;
static unsigned long footprintGeneration = 0;
static NSTimer *footprintGeometryTimer = nil;
static NSRect footprintDisplayedZone;
static uint32_t footprintDisplayID = 0;

// footprintCornerRadius matches FootprintStyle.cornerRadius: 16 on macOS 26 and
// later, and 10 before.
static CGFloat footprintCornerRadius(void) {
    if (@available(macOS 26.0, *)) { return 16; }
    return 10;
}

// rgEnsureApplication makes NSApplication exist and, for a plain command
// line process, sets the Accessory policy so that no Dock icon appears. The
// footprint panel and the menu bar status item both need it. A plain
// process reports Prohibited after sharedApplication, which hides windows from
// the Dock and from activation the same way Accessory does, so the policy is
// changed only from Prohibited. Any other policy, set by a bundled host, is left
// alone. The application is never activated, so focus stays with the window the
// user is dragging.
static void rgEnsureApplication(void) {
    NSApplication *app = [NSApplication sharedApplication];
    if ([app activationPolicy] == NSApplicationActivationPolicyProhibited) {
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
    }
    static bool launched = false;
    if (!launched) { [app finishLaunching]; launched = true; }
}

static NSImage *footprintMaskImage(void) {
    CGFloat radius = footprintCornerRadius();
    NSImage *mask = [NSImage imageWithSize:NSMakeSize(radius * 2 + 1, radius * 2 + 1)
                                   flipped:NO
                            drawingHandler:^BOOL(NSRect rect) {
        [[NSColor whiteColor] setFill];
        [[NSBezierPath bezierPathWithRoundedRect:rect xRadius:radius yRadius:radius] fill];
        return YES;
    }];
    mask.capInsets = NSEdgeInsetsMake(radius, radius, radius, radius);
    mask.resizingMode = NSImageResizingModeStretch;
    return mask;
}

// footprintCreate builds the panel once. The panel is owned by the statics and
// released by rg_footprint_close. The root, the shadow view, the surface and the
// effect view are alloc'd here and released after they are added, so the view
// hierarchy owns them; the statics stay valid for as long as the panel does.
static void footprintCreate(NSRect initialFrame) {
    if (footprintPanel) { return; }
    rgEnsureApplication();
    RGFootprintPanel *panel = [[RGFootprintPanel alloc] initWithContentRect:initialFrame
                                                                  styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                                                                    backing:NSBackingStoreBuffered
                                                                      defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.level = NSModalPanelWindowLevel;
    panel.hasShadow = NO;
    panel.ignoresMouseEvents = YES;
    panel.releasedWhenClosed = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.collectionBehavior = NSWindowCollectionBehaviorTransient | NSWindowCollectionBehaviorIgnoresCycle;

    RGFootprintRootView *root = [[RGFootprintRootView alloc] initWithFrame:NSZeroRect];
    root.wantsLayer = YES;
    // Hidden until the first show fades it in.
    root.layer.opacity = 0;

    NSView *shadowView = [[NSView alloc] initWithFrame:NSZeroRect];
    shadowView.wantsLayer = YES;
    CALayer *container = [CALayer layer];
    CAShapeLayer *cutout = [CAShapeLayer layer];
    // The cutout keeps the shadow outside the zone and clears its interior, so a
    // translucent tint shows no shadow through it.
    cutout.fillRule = kCAFillRuleEvenOdd;
    container.mask = cutout;
    CALayer *shadow = [CALayer layer];
    shadow.shadowColor = [NSColor blackColor].CGColor;
    shadow.shadowRadius = footprintShadowRadius;
    shadow.shadowOffset = CGSizeMake(0, footprintShadowOffsetY);
    [container addSublayer:shadow];
    [shadowView.layer addSublayer:container];

    NSVisualEffectView *effect = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    effect.material = NSVisualEffectMaterialFullScreenUI;
    effect.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    effect.state = NSVisualEffectStateActive;
    // AppKit's effect view is drawn outside the surface's own corner clip, so the
    // rounded corners are a mask image, as upstream sets it.
    effect.maskImage = footprintMaskImage();

    NSView *surface = [[NSView alloc] initWithFrame:NSZeroRect];
    surface.wantsLayer = YES;
    surface.layer.cornerRadius = footprintCornerRadius();
    surface.layer.masksToBounds = YES;
    [surface addSubview:effect];
    CAShapeLayer *decoration = [CAShapeLayer layer];
    // AppKit attaches the effect view's backing layer above the existing sublayers,
    // so the decoration is raised above it, as upstream does.
    decoration.zPosition = 1;
    [surface.layer addSublayer:decoration];

    [root addSubview:shadowView];
    [root addSubview:surface];
    panel.contentView = root;

    footprintPanel = panel;
    footprintRoot = root;
    footprintShadowView = shadowView;
    footprintShadowContainer = container;
    footprintCutout = cutout;
    footprintShadow = shadow;
    footprintSurface = surface;
    footprintEffect = effect;
    footprintDecoration = decoration;
    [root release];
    [shadowView release];
    [surface release];
    [effect release];
}

// footprintAppearance maps blurAppearance to the panel's appearance: nil for the
// system, which the panel then inherits.
static NSAppearance *footprintAppearance(int mode) {
    switch (mode) {
    case 1: return [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    case 2: return [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    default: return nil;
    }
}

// footprintIsDark reports whether the panel's effective appearance is dark.
static BOOL footprintIsDark(void) {
    NSAppearanceName name = [footprintRoot.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    return [name isEqualToString:NSAppearanceNameDarkAqua];
}

// footprintFillColor is the fill of a style color. Its alpha is the tint.
static CGColorRef footprintFillColor(RGFootprintColor c) {
    return [NSColor colorWithRed:c.red green:c.green blue:c.blue alpha:c.alpha].CGColor;
}

// footprintStrokeColor is the border of a style color, in sRGB as upstream's
// borderColor(isDark:) is.
static CGColorRef footprintStrokeColor(RGFootprintColor c) {
    return [NSColor colorWithSRGBRed:c.red green:c.green blue:c.blue alpha:c.alpha].CGColor;
}

// footprintApplyLook sets the fill, border and shadow of the latest style for the
// appearance the panel has now. It runs on each show and when the system
// appearance changes.
static void footprintApplyLook(void) {
    if (!footprintPanel || !footprintHasStyle) { return; }
    int index = footprintIsDark() ? 1 : 0;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    footprintDecoration.fillColor = footprintFillColor(footprintLastStyle.fill[index]);
    footprintDecoration.strokeColor = footprintStrokeColor(footprintLastStyle.border[index]);
    footprintDecoration.lineWidth = footprintLastStyle.borderWidth;
    footprintShadow.shadowOpacity = footprintLastStyle.shadowOpacity[index];
    [CATransaction commit];
}

// footprintRoundedPath returns a rounded rectangle path, which the caller releases.
static CGPathRef footprintRoundedPath(CGRect rect, CGFloat radius) {
    CGFloat r = fmax(0, fmin(radius, fmin(rect.size.width, rect.size.height) / 2));
    return CGPathCreateWithRoundedRect(rect, r, r, NULL);
}

// footprintLayout sizes the panel's views and layers in root coordinates.
static void footprintLayout(NSRect local, NSSize hostSize, BOOL usesBlur, CGFloat borderWidth) {
    NSRect bounds = NSMakeRect(0, 0, hostSize.width, hostSize.height);
    NSRect surfaceBounds = NSMakeRect(0, 0, local.size.width, local.size.height);
    CGFloat radius = footprintCornerRadius();

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    footprintRoot.frame = bounds;
    footprintShadowView.frame = bounds;
    footprintShadowView.hidden = !usesBlur || footprintHolding;
    footprintSurface.frame = local;
    footprintSurface.layer.cornerRadius = radius;
    footprintEffect.frame = surfaceBounds;
    footprintEffect.hidden = !usesBlur;

    // The shadow is the zone's outline, with its interior cut out.
    CGRect shadowBounds = NSRectToCGRect(bounds);
    footprintShadowContainer.frame = shadowBounds;
    footprintShadow.frame = shadowBounds;
    CGPathRef outline = footprintRoundedPath(NSRectToCGRect(local), radius);
    footprintShadow.shadowPath = outline;
    footprintCutout.frame = shadowBounds;
    CGMutablePathRef cutout = CGPathCreateMutable();
    CGPathAddRect(cutout, NULL, shadowBounds);
    CGPathAddPath(cutout, NULL, outline);
    footprintCutout.path = cutout;
    CGPathRelease(cutout);
    CGPathRelease(outline);

    // The decoration is the surface's outline, inset by half the border so the
    // stroke lies inside the zone, as upstream's applyGeometry insets it.
    CGFloat inset = fmin(borderWidth / 2, fmin(local.size.width, local.size.height) / 2);
    CGRect decorationRect = CGRectInset(NSRectToCGRect(surfaceBounds), inset, inset);
    footprintDecoration.frame = NSRectToCGRect(surfaceBounds);
    CGPathRef decorationPath = footprintRoundedPath(decorationRect, radius - inset);
    footprintDecoration.path = decorationPath;
    CGPathRelease(decorationPath);
    [CATransaction commit];
}

static void footprintApplyGeometry(NSRect zone) {
    footprintDisplayedZone = zone;
    NSRect host = footprintPanel.frame;
    NSRect local = NSOffsetRect(zone, -NSMinX(host), -NSMinY(host));
    footprintLayout(local, host.size, footprintLastStyle.usesBlur, footprintLastStyle.borderWidth);
}

static void footprintStopGeometry(void) {
    [footprintGeometryTimer invalidate];
    footprintGeometryTimer = nil;
}

static void footprintStartGeometry(NSRect from, NSRect target, double duration, double rate) {
    RGRect startFrame = rgRectFromNS(from), targetFrame = rgRectFromNS(target);
    CFTimeInterval start = CACurrentMediaTime();
    footprintGeometryTimer = [NSTimer timerWithTimeInterval:1 / rate repeats:YES block:^(NSTimer *timer) {
        @autoreleasepool {
            double time = (CACurrentMediaTime() - start) / duration;
            if (time >= 1) {
                footprintApplyGeometry(target);
                footprintStopGeometry();
            } else {
                RGRect frame;
                rg_footprint_interpolate(startFrame, targetFrame, time, &frame);
                footprintApplyGeometry(NSMakeRect(frame.x, frame.y, frame.w, frame.h));
            }
            [footprintPanel displayIfNeeded];
            [CATransaction flush];
        }
    }];
    [NSRunLoop.mainRunLoop addTimer:footprintGeometryTimer forMode:NSRunLoopCommonModes];
}

// footprintFade animates the root's opacity to target over duration seconds, from
// where it is now, and calls completion when the animation has finished. A zero
// duration sets it at once and calls completion at once. A new fade replaces the
// one in progress.
static void footprintFade(CGFloat target, CGFloat duration, void (^completion)(void)) {
    CALayer *layer = footprintRoot.layer;
    CGFloat from = layer.presentationLayer ? layer.presentationLayer.opacity : layer.opacity;
    [layer removeAnimationForKey:@"footprintFade"];
    if (!(duration > 0)) {
        layer.opacity = target;
        if (completion) { completion(); }
        return;
    }
    CABasicAnimation *fade = [CABasicAnimation animationWithKeyPath:@"opacity"];
    fade.fromValue = @(from);
    fade.toValue = @(target);
    fade.duration = duration;
    [CATransaction begin];
    if (completion) { [CATransaction setCompletionBlock:completion]; }
    layer.opacity = target;
    [layer addAnimation:fade forKey:@"footprintFade"];
    [CATransaction commit];
}

void rg_footprint_show(double x, double y, double w, double h, RGFootprintStyle style) {
    @autoreleasepool {
        if (!(w > 0) || !(h > 0)) { rg_footprint_hide(); return; }
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count) { rg_footprint_hide(); return; }
        CGFloat top = NSMaxY(screens[0].frame);
        RGRect zoneRect = convert(NSMakeRect(x, y, w, h), top);
        NSRect target = NSMakeRect(zoneRect.x, zoneRect.y, zoneRect.w, zoneRect.h);
        CGFloat pad = style.usesBlur ? footprintShadowPadding : 0;
        NSScreen *display = screens[0];
        CGFloat bestArea = 0;
        for (NSScreen *screen in screens) {
            NSRect overlap = NSIntersectionRect(screen.frame, target);
            CGFloat area = overlap.size.width * overlap.size.height;
            if (area > bestArea) {
                bestArea = area;
                display = screen;
            }
        }
        uint32_t displayID = [display.deviceDescription[@"NSScreenNumber"] unsignedIntValue];
        if (style.animationSeconds > 0 && footprintPanel && footprintDisplayID != displayID) {
            // A transient window can keep its old display's Space. Start the
            // new panel on the destination display.
            rg_footprint_close();
        }
        footprintStopGeometry();
        CALayer *layer = footprintRoot.layer;
        bool fresh = !footprintPanel.isVisible || (layer.presentationLayer ?: layer).opacity == 0;
        NSRect from = target;
        if (style.animationSeconds > 0) {
            RGRect start = style.animationStart;
            if (!fresh) {
                from = footprintDisplayedZone;
            } else if (start.w > 0 && start.h > 0) {
                RGRect converted = convert(NSMakeRect(start.x, start.y, start.w, start.h), top);
                from = NSMakeRect(converted.x, converted.y, converted.w, converted.h);
            }
        }
        bool animating = !NSEqualRects(from, target);
        NSRect host = animating ? NSUnionRect(display.frame, NSUnionRect(from, target)) : target;
        host = NSInsetRect(host, -pad, -pad);
        footprintCreate(host);
        footprintDisplayID = displayID;

        // A show cancels a hide that is still fading out.
        footprintGeneration++;
        footprintShowing = true;
        footprintHolding = false;
        footprintPanel.level = NSModalPanelWindowLevel;
        footprintLastStyle = style;
        footprintHasStyle = true;
        footprintPanel.appearance = style.usesBlur ? footprintAppearance(style.blurAppearance) : nil;
        [footprintPanel setFrame:host display:NO];
        footprintApplyGeometry(from);
        footprintApplyLook();
        footprintFade(style.alpha, style.fadeIn, nil);
        [footprintPanel orderFrontRegardless];
        [footprintPanel displayIfNeeded];
        [CATransaction flush];
        if (animating) {
            footprintStartGeometry(from, target, style.animationSeconds, fmax(60, display.maximumFramesPerSecond));
        }
    }
}

bool rg_footprint_hold(uint32_t windowID) {
    @autoreleasepool {
        if (!windowID || !footprintShowing || !footprintPanel.isVisible || !footprintLastStyle.usesBlur) {
            return false;
        }
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, (CGWindowID)windowID);
        NSDictionary *target = [(NSArray *)list firstObject];
        NSNumber *level = target[(NSString *)kCGWindowLayer];
        if (level != nil) {
            footprintHolding = true;
            footprintShadowView.hidden = YES;
            footprintPanel.level = level.integerValue;
            [footprintPanel orderWindow:NSWindowBelow relativeTo:(NSInteger)windowID];
            [CATransaction flush];
        }
        bool held = level != nil;
        if (list != NULL) { CFRelease(list); }
        return held;
    }
}

void rg_footprint_hide(void) {
    @autoreleasepool {
        if (!footprintPanel) { return; }
        footprintStopGeometry();
        footprintShowing = false;
        double fadeOut = footprintHolding ? 0 : footprintLastStyle.fadeOut;
        footprintHolding = false;
        footprintGeneration++;
        if (!footprintPanel.isVisible) {
            footprintFade(0, 0, nil);
            [CATransaction flush];
            return;
        }
        unsigned long generation = footprintGeneration;
        footprintFade(0, fadeOut, ^{
            // Order out only if no show has come since this hide began.
            if (generation == footprintGeneration && !footprintShowing) {
                [footprintPanel orderOut:nil];
            }
        });
        [CATransaction flush];
    }
}

void rg_footprint_close(void) {
    @autoreleasepool {
        if (!footprintPanel) { return; }
        footprintStopGeometry();
        footprintShowing = false;
        footprintHolding = false;
        footprintGeneration++;
        [footprintRoot.layer removeAllAnimations];
        [footprintPanel orderOut:nil];
        [footprintPanel close];
        [footprintPanel release];
        footprintPanel = nil;
        footprintRoot = nil;
        footprintShadowView = nil;
        footprintShadowContainer = nil;
        footprintCutout = nil;
        footprintShadow = nil;
        footprintSurface = nil;
        footprintEffect = nil;
        footprintDecoration = nil;
        footprintHasStyle = false;
        [CATransaction flush];
    }
}

// rg_footprint_accessibility reads the display's reduce-motion and
// reduce-transparency flags from NSWorkspace.
void rg_footprint_accessibility(bool *reduceMotion, bool *reduceTransparency) {
    @autoreleasepool {
        NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
        if (reduceMotion) { *reduceMotion = workspace.accessibilityDisplayShouldReduceMotion; }
        if (reduceTransparency) { *reduceTransparency = workspace.accessibilityDisplayShouldReduceTransparency; }
    }
}

// rg_footprint_window_id writes the window number of the overlay when it exists.
int rg_footprint_window_id(uint32_t *windowID) {
    @autoreleasepool {
        if (!windowID || !footprintPanel) { return 0; }
        *windowID = (uint32_t)footprintPanel.windowNumber;
        return 1;
    }
}

void rg_haptic_alignment(void) {
    @autoreleasepool {
        [[NSHapticFeedbackManager defaultPerformer] performFeedbackPattern:NSHapticFeedbackPatternAlignment
                                                           performanceTime:NSHapticFeedbackPerformanceTimeNow];
    }
}

// Menu bar status item (listen --menu-bar). rg_status_start creates an NSStatusItem
// with a template symbol and an empty menu. Go then sends the whole menu with
// rg_status_set_menu as a flat entry list, and the window-action items and the
// fixed Ignore, Todo and Quit items all come from that list. The menu is tracked
// modally inside NSApp's sendEvent, so the listener loop is blocked while it is
// open. A click records its tag and the bundle identifier that the menu named at
// open, in a small queue that rg_status_take drains.
//
// Fixed item tags: 1 Ignore the app, 2 Enable Todo Mode, 3 Use the app as Todo App,
// 4 Reflow Todo, 5 Quit, 6 Launch at Login, 7 Use as Todo Window, 8 Settings…
// (see the settings window below). Tags 10, 11 and 12 are separators. The
// unauthorized menu, shown while Accessibility access is missing, uses tags 20
// (disabled notice), 21 (Authorize) and 22 (separator), with 5 for Quit.
// Window-action items have tags from RG_STATUS_TAG_ACTION_BASE (1000) to
// RG_STATUS_TAG_SUBMENU_BASE (2000), and submenus have tags from
// RG_STATUS_TAG_SUBMENU_BASE on; Go assigns them. When the menu opens, Go decides
// what it shows (see rgStatusRefresh and presentMenu).
#define RG_STATUS_TAG_IGNORE_APP 1
#define RG_STATUS_TAG_USE_TODO_APP 3
#define RG_STATUS_TAG_SEPARATOR_IGNORE 10
#define RG_STATUS_TAG_SEPARATOR_TODO 11
#define RG_STATUS_TAG_LAUNCH_AT_LOGIN 6
#define RG_STATUS_TAG_USE_TODO_WINDOW 7
#define RG_STATUS_TAG_ACTION_BASE 1000
#define RG_STATUS_TAG_SUBMENU_BASE 2000
#define RG_STATUS_TAG_PREVIOUS_DISPLAY 1004
#define RG_STATUS_TAG_NEXT_DISPLAY 1005
#define RG_STATUS_QUEUE_CAPACITY 16

typedef struct {
    int tag;
    char bundleID[512];
    uint32_t windowID;
} RGStatusClick;

static NSStatusItem *statusItem = nil;
static NSMenu *statusMenu = nil;
static id statusTarget = nil;
// statusRemovedByUser is set when the item leaves the menu bar while it is started,
// which is the user removing it. Stop removes the observer first, so Go's own
// removal does not set it.
static bool statusRemovedByUser = false;
// statusActionKeys maps an action item's tag to its @[keyEquivalent, modifierMask].
// The key equivalents are shown only while the menu is open and shortcuts are not
// paused, as upstream's updateWindowActionMenuItems does.
static NSMutableDictionary<NSNumber *, NSArray *> *statusActionKeys = nil;
static RGStatusClick statusQueue[RG_STATUS_QUEUE_CAPACITY];
static int statusQueueHead = 0;
static int statusQueueCount = 0;

static BOOL rgStatusIsActionTag(NSInteger tag) {
    return tag >= RG_STATUS_TAG_ACTION_BASE && tag < RG_STATUS_TAG_SUBMENU_BASE;
}

// rgStatusHasFocusedWindow reports whether the frontmost application has a focused
// window, read through the same Accessibility call the listener's actions use.
static BOOL rgStatusHasFocusedWindow(uint32_t *windowID) {
    RGRect out;
    void *handle = NULL;
    char bundle[512];
    bool available = false;
    int processID = 0;
    char err[256];
    if (rg_focused_open(&out, &handle, bundle, sizeof bundle, &available, &processID, err, sizeof err) != 0) {
        return NO;
    }
    if (windowID) { rg_window_id(handle, windowID); }
    rg_focused_close(handle);
    return YES;
}

// rgStatusApplyActionItems sets the enabled, hidden and key-equivalent state of the
// action items directly in menu from the Go decision, as upstream's
// updateWindowActionMenuItems does for each menu when it opens.
static void rgStatusApplyActionItems(NSMenu *menu, bool actionEnabled, bool hideDisplayMoves, bool showKeyEquivalents) {
    for (NSMenuItem *item in menu.itemArray) {
        if (!rgStatusIsActionTag(item.tag)) continue;
        item.enabled = actionEnabled;
        if (item.tag == RG_STATUS_TAG_PREVIOUS_DISPLAY || item.tag == RG_STATUS_TAG_NEXT_DISPLAY) {
            item.hidden = hideDisplayMoves;
        }
        NSArray *key = statusActionKeys[@(item.tag)];
        if (showKeyEquivalents && key) {
            item.keyEquivalent = key[0];
            item.keyEquivalentModifierMask = [key[1] unsignedLongLongValue];
        } else {
            item.keyEquivalent = @"";
            item.keyEquivalentModifierMask = 0;
        }
    }
}

// rgStatusClearActions removes the key equivalents of the action items in menu and
// enables them again, as upstream's menuDidClose does.
static void rgStatusClearActions(NSMenu *menu) {
    for (NSMenuItem *item in menu.itemArray) {
        if (!rgStatusIsActionTag(item.tag)) continue;
        item.keyEquivalent = @"";
        item.keyEquivalentModifierMask = 0;
        item.enabled = YES;
    }
}

// rgStatusApplyRootItems applies the Go presentation of the fixed root items: each
// item's visibility, enabled and check state, title, and the application (and
// window) a click names.
static void rgStatusApplyRootItems(NSMenu *menu, const RGMenuPresentationItem *items, int count) {
    for (int i = 0; i < count; i++) {
        const RGMenuPresentationItem *state = &items[i];
        NSMenuItem *item = [menu itemWithTag:state->tag];
        if (!item) continue;
        item.hidden = state->hidden;
        item.enabled = state->enabled;
        if (state->state >= 0) {
            item.state = state->state ? NSControlStateValueOn : NSControlStateValueOff;
        }
        if (state->hasTitle) {
            item.title = rgText(state->title);
        }
        NSString *bundleID = state->hasBundleID ? rgText(state->bundleID) : @"";
        if (bundleID.length) {
            item.representedObject = state->windowID != 0 ? @[bundleID, @(state->windowID)] : bundleID;
        } else {
            item.representedObject = nil;
        }
    }
}

// rgStatusApply asks Go what the menu shows for the given opening state and applies it.
static int rgStatusApply(NSMenu *menu, BOOL root, BOOL focused, uint32_t focusedID, char *bundle, bool available, const char *name) {
    RGMenuPresentationItem items[16];
    bool actionEnabled = focused;
    bool hideDisplayMoves = false;
    bool showKeyEquivalents = false;
    int count = rg_status_present(root, focused, focusedID, bundle, available, (char *)name,
        (int)[NSScreen screens].count, items, 16, &actionEnabled, &hideDisplayMoves, &showKeyEquivalents);
    rgStatusApplyActionItems(menu, actionEnabled, hideDisplayMoves, showKeyEquivalents);
    if (!root) return count;
    rgStatusApplyRootItems(menu, items, count);
    return count;
}

// rgStatusRefresh applies the Go decision for the menu that is opening. It gathers
// what only the moment of opening can tell: the focused window, and for the root
// menu the frontmost application and its display name. The frontmost application is
// read through Accessibility, as the listener's shortcut pause does, since
// NSWorkspace is not kept current by this thread's event pump. A submenu applies only
// its action items, as upstream does.
static void rgStatusRefresh(NSMenu *menu) {
    BOOL root = menu == statusMenu;
    uint32_t focusedID = 0;
    BOOL focused = rgStatusHasFocusedWindow(root ? &focusedID : NULL);
    char bundle[512];
    bundle[0] = '\0';
    bool available = false;
    NSString *name = nil;
    if (root) {
        rg_frontmost_bundle_id(bundle, sizeof bundle, &available, true);
        NSString *bundleID = available ? rgText(bundle) : @"";
        if (bundleID.length) {
            NSRunningApplication *app = [[NSRunningApplication runningApplicationsWithBundleIdentifier:bundleID] firstObject];
            name = app.localizedName;
        }
    }
    rgStatusApply(menu, root, focused, focusedID, bundle, available, name.UTF8String);
}

@interface RGStatusTarget : NSObject <NSMenuDelegate>
- (void)menuItemClicked:(NSMenuItem *)item;
@end

@implementation RGStatusTarget
- (void)observeValueForKeyPath:(NSString *)keyPath ofObject:(id)object change:(NSDictionary<NSKeyValueChangeKey, id> *)change context:(void *)context {
    if (![keyPath isEqualToString:@"isVisible"]) {
        [super observeValueForKeyPath:keyPath ofObject:object change:change context:context];
        return;
    }
    BOOL wasVisible = [change[NSKeyValueChangeOldKey] boolValue];
    BOOL nowVisible = [change[NSKeyValueChangeNewKey] boolValue];
    if (wasVisible && !nowVisible) { statusRemovedByUser = true; }
}

- (void)menuWillOpen:(NSMenu *)menu {
    rgStatusRefresh(menu);
}

- (void)menuDidClose:(NSMenu *)menu {
    rgStatusClearActions(menu);
}

- (void)menuItemClicked:(NSMenuItem *)item {
    RGStatusClick click;
    memset(&click, 0, sizeof click);
    click.tag = (int)item.tag;
    NSString *bundleID = [item.representedObject isKindOfClass:[NSString class]] ? item.representedObject : nil;
    if (item.tag == RG_STATUS_TAG_USE_TODO_WINDOW && item.representedObject != nil) {
        NSArray *choice = item.representedObject;
        bundleID = choice[0];
        click.windowID = [choice[1] unsignedIntValue];
    }
    const char *utf8 = bundleID.UTF8String;
    if (utf8) snprintf(click.bundleID, sizeof click.bundleID, "%s", utf8);
    if (statusQueueCount < RG_STATUS_QUEUE_CAPACITY) {
        statusQueue[(statusQueueHead + statusQueueCount) % RG_STATUS_QUEUE_CAPACITY] = click;
        statusQueueCount++;
    }
}
@end

int rg_status_start(char *err, int errlen) {
    @autoreleasepool {
        if (statusItem) { seterr(err, errlen, "menu bar status item is already started"); return -1; }
        rgEnsureApplication();
        NSStatusItem *item = [[NSStatusBar systemStatusBar] statusItemWithLength:NSVariableStatusItemLength];
        if (!item) { seterr(err, errlen, "could not create the menu bar status item"); return -1; }
        statusItem = [item retain];
        statusItem.behavior = NSStatusItemBehaviorRemovalAllowed;
        NSStatusBarButton *button = statusItem.button;
        NSImage *image = nil;
        if (@available(macOS 11.0, *)) {
            image = [NSImage imageWithSystemSymbolName:@"rectangle.split.2x1" accessibilityDescription:@"rectanglego"];
        }
        if (button) {
            button.toolTip = @"rectanglego";
            if (image) {
                image.template = YES;
                button.image = image;
            } else {
                button.title = @"▭";
            }
        }

        statusTarget = [[RGStatusTarget alloc] init];
        [statusItem addObserver:statusTarget forKeyPath:@"isVisible" options:(NSKeyValueObservingOptionOld | NSKeyValueObservingOptionNew) context:NULL];
        statusMenu = [[NSMenu alloc] initWithTitle:@"rectanglego"];
        statusMenu.autoenablesItems = NO;
        statusMenu.delegate = statusTarget;
        statusItem.menu = statusMenu;
        return 0;
    }
}

void rg_status_stop(void) {
    @autoreleasepool {
        if (!statusItem) { return; }
        [statusItem removeObserver:statusTarget forKeyPath:@"isVisible"];
        [[NSStatusBar systemStatusBar] removeStatusItem:statusItem];
        statusRemovedByUser = false;
        statusItem.menu = nil;
        [statusItem release];
        statusItem = nil;
        statusMenu.delegate = nil;
        [statusMenu release];
        statusMenu = nil;
        [statusTarget release];
        statusTarget = nil;
        [statusActionKeys release];
        statusActionKeys = nil;
        statusQueueHead = 0;
        statusQueueCount = 0;
    }
}

// rg_status_set_menu replaces the menu with entries, in order. A submenuBegin entry
// opens a submenu that the next submenuEnd closes. Each submenu uses the same
// delegate as the root menu. Key equivalents are kept per action tag and applied
// only when the menu opens.
void rg_status_set_menu(const RGMenuEntry *entries, int count) {
    @autoreleasepool {
        if (!statusMenu) { return; }
        [statusMenu removeAllItems];
        [statusActionKeys release];
        statusActionKeys = [[NSMutableDictionary alloc] init];
        NSMutableArray<NSMenu *> *stack = [NSMutableArray arrayWithObject:statusMenu];
        for (int i = 0; i < count && entries; i++) {
            const RGMenuEntry *e = &entries[i];
            NSMenu *current = stack.lastObject;
            NSString *title = rgText(e->title);
            switch (e->kind) {
            case RG_MENU_ITEM: {
                NSMenuItem *item = [[[NSMenuItem alloc] initWithTitle:title action:@selector(menuItemClicked:) keyEquivalent:@""] autorelease];
                item.tag = e->tag;
                item.target = statusTarget;
                item.hidden = e->hidden;
                item.enabled = !e->disabled;
                if (e->image && e->imageLen > 0) {
                    // Upstream draws the template image at 18x12.
                    NSImage *image = [[[NSImage alloc] initWithData:[NSData dataWithBytes:e->image length:e->imageLen]] autorelease];
                    image.size = NSMakeSize(18, 12);
                    image.template = YES;
                    item.image = image;
                }
                NSString *key = rgText(e->keyEquivalent);
                if (rgStatusIsActionTag(e->tag) && key.length > 0) {
                    statusActionKeys[@(e->tag)] = @[key, @(e->modifierMask)];
                } else if (key.length > 0) {
                    // A fixed item, such as Settings…, keeps its key equivalent.
                    item.keyEquivalent = key;
                    item.keyEquivalentModifierMask = e->modifierMask;
                }
                [current addItem:item];
                break;
            }
            case RG_MENU_SEPARATOR: {
                NSMenuItem *separator = [NSMenuItem separatorItem];
                separator.tag = e->tag;
                separator.hidden = e->hidden;
                [current addItem:separator];
                break;
            }
            case RG_MENU_SUBMENU_BEGIN: {
                NSMenuItem *parent = [[[NSMenuItem alloc] initWithTitle:title action:nil keyEquivalent:@""] autorelease];
                parent.tag = e->tag;
                parent.hidden = e->hidden;
                NSMenu *submenu = [[[NSMenu alloc] initWithTitle:title] autorelease];
                submenu.autoenablesItems = NO;
                submenu.delegate = statusTarget;
                [current addItem:parent];
                [current setSubmenu:submenu forItem:parent];
                [stack addObject:submenu];
                break;
            }
            case RG_MENU_SUBMENU_END:
                if (stack.count > 1) [stack removeLastObject];
                break;
            }
        }
    }
}

// rg_status_take returns 1 and writes the oldest queued click, with its bundle
// identifier (empty when the menu named none), or returns 0 when none is queued.
int rg_status_take(int *tag, char *bundleID, int bundleIDLen, uint32_t *windowID) {
    if (!tag || !windowID || !bundleID || bundleIDLen < 1 || statusQueueCount == 0) { return 0; }
    RGStatusClick click = statusQueue[statusQueueHead];
    statusQueueHead = (statusQueueHead + 1) % RG_STATUS_QUEUE_CAPACITY;
    statusQueueCount--;
    *tag = click.tag;
    *windowID = click.windowID;
    snprintf(bundleID, bundleIDLen, "%s", click.bundleID);
    return 1;
}

// rgTopLeftRect converts an AppKit frame to the top-left coordinates of the window list.
static RGRect rgTopLeftRect(NSRect frame) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    CGFloat primaryHeight = screens.count > 0 ? screens[0].frame.size.height : 0;
    return (RGRect){frame.origin.x, primaryHeight - NSMaxY(frame), frame.size.width, frame.size.height};
}

// rgWindowListEntry reads one of this process's windows from the window server.
static bool rgWindowListEntry(uint32_t number, RGRect *bounds, int *layer, bool *onscreen) {
    CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, number);
    if (!list) { return false; }
    bool found = false;
    for (NSDictionary *info in (NSArray *)list) {
        if ([info[(NSString *)kCGWindowNumber] unsignedIntValue] != number) { continue; }
        CGRect r = CGRectZero;
        CGRectMakeWithDictionaryRepresentation((CFDictionaryRef)info[(NSString *)kCGWindowBounds], &r);
        if (bounds) { *bounds = (RGRect){r.origin.x, r.origin.y, r.size.width, r.size.height}; }
        if (layer) { *layer = [info[(NSString *)kCGWindowLayer] intValue]; }
        if (onscreen) { *onscreen = [info[(NSString *)kCGWindowIsOnscreen] boolValue]; }
        found = true;
    }
    CFRelease(list);
    return found;
}

// Test-only state for rg_status_test_arm; see native_darwin.h.
static bool rgStatusTestArmed = false;
static double rgStatusTestDelay = 0;
static RGStatusMenuProbe rgStatusTestResult;

void rg_status_test_arm(double delay) {
    rgStatusTestArmed = true;
    rgStatusTestDelay = delay;
    memset(&rgStatusTestResult, 0, sizeof rgStatusTestResult);
}

int rg_status_test_probe(RGStatusMenuProbe *out) {
    if (!out) { return 0; }
    *out = rgStatusTestResult;
    return rgStatusTestResult.recorded ? 1 : 0;
}

static void rgStatusTestRecord(NSMenu *menu) {
    RGStatusMenuProbe *p = &rgStatusTestResult;
    p->recorded = true;
    p->itemVisible = statusItem.isVisible;
    p->appActive = NSApp.isActive;
    p->menuItems = (int)menu.numberOfItems;
    int visible = 0;
    for (NSMenuItem *item in menu.itemArray) {
        if (!item.hidden && !item.separatorItem) { visible++; }
    }
    p->visibleItems = visible;
    NSWindow *buttonWindow = statusItem.button.window;
    if (buttonWindow) {
        // The menu bar may host the button's window outside this process, so the
        // window list need not show it; AppKit's frame is used instead.
        p->buttonBounds = rgTopLeftRect(buttonWindow.frame);
    }
    CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID);
    if (!list) { return; }
    int pid = getpid();
    double best = 0;
    for (NSDictionary *info in (NSArray *)list) {
        if ([info[(NSString *)kCGWindowOwnerPID] intValue] != pid) { continue; }
        if ([info[(NSString *)kCGWindowLayer] intValue] != (int)CGWindowLevelForKey(kCGPopUpMenuWindowLevelKey)) { continue; }
        CGRect r = CGRectZero;
        CGRectMakeWithDictionaryRepresentation((CFDictionaryRef)info[(NSString *)kCGWindowBounds], &r);
        p->menuWindows++;
        if (r.size.width * r.size.height > best) {
            best = r.size.width * r.size.height;
            p->menuBounds = (RGRect){r.origin.x, r.origin.y, r.size.width, r.size.height};
        }
    }
    CFRelease(list);
}

int rg_status_test_present(bool root, bool focused, uint32_t focusedWindowID, const char *bundleID, bool bundleIDAvailable, const char *appName) {
    @autoreleasepool {
        if (!statusMenu) { return -1; }
        NSMenu *menu = statusMenu;
        if (!root) {
            menu = nil;
            for (NSMenuItem *item in statusMenu.itemArray) {
                if (item.submenu) { menu = item.submenu; break; }
            }
            if (!menu) { return -1; }
        }
        char bundle[512];
        snprintf(bundle, sizeof bundle, "%s", bundleID ? bundleID : "");
        int count = rgStatusApply(menu, root, focused, focusedWindowID, bundle, bundleIDAvailable, appName);
        rgStatusClearActions(menu);
        return count;
    }
}

// rg_status_click performs the status button's click (listen --menu-bar), which
// opens the menu modally, so the call returns when the menu closes. Clicks made in
// it are queued for rg_status_take, which the listener drains afterwards.
void rg_status_click(void) {
    @autoreleasepool {
        if (!statusItem || !statusItem.button) { return; }
        id observer = nil;
        NSTimer *fallback = nil;
        if (rgStatusTestArmed) {
            rgStatusTestArmed = false;
            rgStatusTestResult.clicked = true;
            NSMenu *menu = statusItem.menu;
            double delay = rgStatusTestDelay;
            observer = [[NSNotificationCenter defaultCenter] addObserverForName:NSMenuDidBeginTrackingNotification object:menu queue:nil usingBlock:^(NSNotification *note) {
                rgStatusTestResult.began = true;
                NSTimer *probe = [NSTimer timerWithTimeInterval:delay repeats:NO block:^(NSTimer *timer) {
                    rgStatusTestRecord(menu);
                    [menu cancelTrackingWithoutAnimation];
                }];
                [[NSRunLoop currentRunLoop] addTimer:probe forMode:NSRunLoopCommonModes];
            }];
            fallback = [NSTimer timerWithTimeInterval:delay + 2 repeats:NO block:^(NSTimer *timer) {
                [menu cancelTrackingWithoutAnimation];
            }];
            [[NSRunLoop currentRunLoop] addTimer:fallback forMode:NSRunLoopCommonModes];
        }
        [statusItem.button performClick:nil];
        [fallback invalidate];
        if (observer) { [[NSNotificationCenter defaultCenter] removeObserver:observer]; }
    }
}

// rg_status_take_removed returns 1 once after the user removed the status item from
// the menu bar, and clears the flag.
int rg_status_take_removed(void) {
    if (!statusRemovedByUser) { return 0; }
    statusRemovedByUser = false;
    return 1;
}

// Settings window (listen --menu-bar, settings_window.go). Go builds the model, a
// JSON object of tabs, each with toggle, popup, slider, number, choices, button,
// label and section rows, and this code
// only renders it: an NSTabViewController in toolbar style, as upstream's
// SettingsTabViewController, whose window title follows the selected tab. The
// window is created once and kept, so Settings… always brings the same window
// forward; closing it only orders it out. The selected tab is kept across
// openings, as upstream's static currentTab. A model with the same tabs and
// controls is applied in place; one with others rebuilds the content.
//
// A user change is queued as the control ID and a string value ("true" or "false"
// for a toggle, the option value for a popup, the whole number for a slider or a
// number field, the checked values joined by commas for choices, and the chosen
// path or "" for a button), and Go drains the queue on the listener loop, writes
// the --config file, reloads, and sends the model again. A slider queues its value
// when the drag ends, as upstream's onEditingChanged commit does, and a number
// field when editing ends. A popup or button with a confirm entry asks in a sheet
// first, and a cancelled popup choice shows the selection again. A button with a
// panel runs an open panel (JSON files) or a save panel as a sheet, and queues
// only a chosen path. A hidden row stays in the structure and is only hidden, so
// a row that appears or goes away does not rebuild the tab. Each tab scrolls when
// it is taller than RG_SETTINGS_MAX_HEIGHT.
//
// A shortcut row is a recorder (RGSettingsRecorder) and a clear button. Clicking
// the recorder makes it the first responder and starts recording, which suspends
// the listener's registered shortcuts until it stops (rgHotkeysSuspend). The next
// key press in this window is queued as its virtual keycode and the Control,
// Option, Shift and Command bits of its modifier flags; Escape without modifiers
// cancels, and Delete without modifiers clears ("", as the clear button does).
// Recording stops on that press, on a click elsewhere in the window (RGSettingsWindow
// sees it, as most views do not take focus when clicked), and when the window stops
// being key or closes. Auto-repeats are ignored, so holding the Space or Return that
// started recording does not record it. Go maps and validates the chord; the recorder never
// registers anything.
#define RG_SETTINGS_QUEUE_CAPACITY 32
#define RG_SETTINGS_WIDTH 500.0
#define RG_SETTINGS_MAX_HEIGHT 620.0

// RGSettingsFlippedClipView keeps a tab's rows pinned to the top of its scroll view.
@interface RGSettingsFlippedClipView : NSClipView
@end
@implementation RGSettingsFlippedClipView
- (BOOL)isFlipped { return YES; }
@end

@interface RGSettingsTabController : NSTabViewController
@end

// RGSettingsWindow adds the window keys an accessory app has no menu for: Command-W
// closes the window, and Control-Tab and Control-Shift-Tab move between the tabs
// (the toolbar tabs have no key of their own). Escape is not handled here: upstream's
// settings window does not close on it, and a sheet or an open popup takes it first.
@interface RGSettingsWindow : NSWindow
@end

@interface RGSettingsTarget : NSObject
- (void)toggleChanged:(NSButton *)sender;
- (void)popupChanged:(NSPopUpButton *)sender;
- (void)sliderChanged:(NSSlider *)sender;
- (void)numberChanged:(NSTextField *)sender;
- (void)choiceChanged:(NSButton *)sender;
- (void)buttonClicked:(NSButton *)sender;
- (void)clearShortcut:(NSButton *)sender;
@end

@interface RGSettingsRecorder : NSButton
@property (nonatomic, copy) NSString *chord;
@property (nonatomic, copy) NSString *placeholder;
@property (nonatomic, copy) NSString *prompt;
@property (nonatomic, readonly) BOOL recording;
- (void)stopRecording;
- (void)showTitle;
- (void)pressed:(id)sender;
- (BOOL)record:(NSEvent *)event;
@end

static NSWindow *settingsWindow = nil;
static RGSettingsTabController *settingsTabs = nil;
static RGSettingsTarget *settingsTarget = nil;
// settingsSignature names the model's tabs and controls, so an update with the same
// structure is applied in place.
static NSString *settingsSignature = nil;
// settingsControls maps a control ID to its NSControl, settingsNotes to its caption,
// settingsValueLabels to a slider's value label, and settingsModelControls to the
// control's last model entry.
static NSMutableDictionary<NSString *, NSControl *> *settingsControls = nil;
static NSMutableDictionary<NSString *, NSTextField *> *settingsNotes = nil;
static NSMutableDictionary<NSString *, NSTextField *> *settingsValueLabels = nil;
static NSMutableDictionary<NSString *, NSDictionary *> *settingsModelControls = nil;
// settingsRows maps a control ID to its whole row, which a hidden entry hides, and
// settingsChoiceBoxes maps a choices control to its checkboxes in option order.
static NSMutableDictionary<NSString *, NSView *> *settingsRows = nil;
static NSMutableDictionary<NSString *, NSArray<NSButton *> *> *settingsChoiceBoxes = nil;
// settingsClearButtons maps a shortcut row to its clear button.
static NSMutableDictionary<NSString *, NSButton *> *settingsClearButtons = nil;
static NSMutableArray<NSTextField *> *settingsNotices = nil;
static NSString *settingsSelectedTab = nil;
static NSMutableArray<NSArray<NSString *> *> *settingsQueue = nil;
// settingsQuiet is set by a test: the window is then ordered behind other windows,
// and the process is not activated.
static BOOL settingsQuiet = NO;

static void rgSettingsFocusFirstControl(NSWindow *window);

static void rgSettingsQueue(NSString *controlID, NSString *value) {
    if (!settingsQueue) settingsQueue = [[NSMutableArray alloc] init];
    if (settingsQueue.count >= RG_SETTINGS_QUEUE_CAPACITY || !controlID || !value) return;
    [settingsQueue addObject:@[controlID, value]];
}

static NSString *rgSettingsString(id value) {
    return [value isKindOfClass:[NSString class]] ? value : @"";
}

static BOOL rgSettingsBool(id value) {
    return [value respondsToSelector:@selector(boolValue)] ? [value boolValue] : NO;
}

static double rgSettingsNumber(id value) {
    return [value respondsToSelector:@selector(doubleValue)] ? [value doubleValue] : 0;
}

static NSArray *rgSettingsArray(id value) {
    return [value isKindOfClass:[NSArray class]] ? value : @[];
}

static NSString *rgSettingsSliderText(double value, NSString *unit) {
    return unit.length ? [NSString stringWithFormat:@"%.0f %@", round(value), unit] : [NSString stringWithFormat:@"%.0f", round(value)];
}

static const NSEventModifierFlags rgRecorderModifierMask =
    NSEventModifierFlagControl | NSEventModifierFlagOption | NSEventModifierFlagShift | NSEventModifierFlagCommand;

// rgRecorderModifierText is the held modifiers as MASShortcut shows them.
static NSString *rgRecorderModifierText(NSEventModifierFlags flags) {
    NSMutableString *text = [NSMutableString string];
    if (flags & NSEventModifierFlagControl) [text appendString:@"⌃"];
    if (flags & NSEventModifierFlagOption) [text appendString:@"⌥"];
    if (flags & NSEventModifierFlagShift) [text appendString:@"⇧"];
    if (flags & NSEventModifierFlagCommand) [text appendString:@"⌘"];
    return text;
}

@implementation RGSettingsRecorder {
    BOOL _recording;
}

- (BOOL)recording { return _recording; }
- (BOOL)acceptsFirstResponder { return self.enabled; }
- (BOOL)canBecomeKeyView { return self.enabled; }

- (void)dealloc {
    [[NSNotificationCenter defaultCenter] removeObserver:self];
    if (_recording) rgHotkeysResume();
    [_chord release];
    [_placeholder release];
    [_prompt release];
    [super dealloc];
}

- (void)showTitle {
    if (_recording) return;
    self.title = self.chord.length ? self.chord : (self.placeholder ?: @"");
}

- (void)viewWillMoveToWindow:(NSWindow *)window {
    [self stopRecording];
    NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
    [center removeObserver:self];
    if (window) {
        [center addObserver:self selector:@selector(windowStopped:) name:NSWindowDidResignKeyNotification object:window];
        [center addObserver:self selector:@selector(windowStopped:) name:NSWindowWillCloseNotification object:window];
    }
    [super viewWillMoveToWindow:window];
}

- (void)windowStopped:(NSNotification *)note {
    [self stopRecording];
}

- (void)startRecording {
    if (_recording || !self.enabled || !self.window) return;
    if (self.window.firstResponder != self && ![self.window makeFirstResponder:self]) return;
    _recording = YES;
    rgHotkeysSuspend();
    self.title = self.prompt ?: @"";
}

- (void)stopRecording {
    if (!_recording) return;
    _recording = NO;
    rgHotkeysResume();
    [self showTitle];
}

- (void)setEnabled:(BOOL)enabled {
    if (!enabled) [self stopRecording];
    [super setEnabled:enabled];
}

- (void)mouseDown:(NSEvent *)event {
    if (_recording) {
        [self stopRecording];
        return;
    }
    [self startRecording];
}

- (BOOL)resignFirstResponder {
    [self stopRecording];
    return [super resignFirstResponder];
}

// record takes one key press while recording and reports whether it used it.
- (BOOL)record:(NSEvent *)event {
    if (!_recording || event.type != NSEventTypeKeyDown || self.window.firstResponder != self) return NO;
    if (event.isARepeat) return YES;
    NSEventModifierFlags flags = event.modifierFlags & rgRecorderModifierMask;
    unsigned short code = event.keyCode;
    if (flags == 0 && code == 53) {
        [self stopRecording];
        return YES;
    }
    NSString *value = (flags == 0 && (code == 51 || code == 117))
        ? @""
        : [NSString stringWithFormat:@"%u %lu", (unsigned)code, (unsigned long)flags];
    NSString *controlID = [[self.identifier copy] autorelease];
    [self stopRecording];
    rgSettingsQueue(controlID, value);
    return YES;
}

- (void)keyDown:(NSEvent *)event {
    if ([self record:event]) return;
    // Space or Return starts recording from the keyboard, as a click does.
    if (!_recording && !event.isARepeat && (event.keyCode == 49 || event.keyCode == 36) && (event.modifierFlags & rgRecorderModifierMask) == 0) {
        [self startRecording];
        return;
    }
    [super keyDown:event];
}

// Chords with Command reach the window's views as key equivalents before keyDown;
// while recording they are recorded instead of running a menu item or a button.
- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if ([self record:event]) return YES;
    return [super performKeyEquivalent:event];
}

- (void)flagsChanged:(NSEvent *)event {
    if (_recording) {
        NSString *held = rgRecorderModifierText(event.modifierFlags & rgRecorderModifierMask);
        self.title = held.length ? held : (self.prompt ?: @"");
        return;
    }
    [super flagsChanged:event];
}

// pressed is the button's action, which an Accessibility press or performClick
// sends: it starts recording, or stops it, as a click does.
- (void)pressed:(id)sender {
    if (_recording) {
        [self stopRecording];
    } else {
        [self startRecording];
    }
}
@end

// rgSettingsFit sizes the window to the selected tab's content, keeping its top
// edge, as upstream's tab controller resizes to each tab.
static void rgSettingsFit(BOOL animate) {
    NSTabViewItem *item = settingsTabs.tabView.selectedTabViewItem;
    if (!settingsWindow || !item) return;
    NSSize content = item.viewController.preferredContentSize;
    if (content.height <= 0) return;
    NSRect frame = settingsWindow.frame;
    NSRect next = [settingsWindow frameRectForContentRect:NSMakeRect(0, 0, content.width, content.height)];
    next.origin.x = frame.origin.x;
    next.origin.y = NSMaxY(frame) - next.size.height;
    if (NSEqualRects(next, frame)) return;
    [settingsWindow setFrame:next display:YES animate:animate && settingsWindow.visible];
}

@implementation RGSettingsTabController
- (void)tabView:(NSTabView *)tabView didSelectTabViewItem:(NSTabViewItem *)item {
    [super tabView:tabView didSelectTabViewItem:item];
    [settingsSelectedTab release];
    settingsSelectedTab = [item.identifier copy];
    self.view.window.title = item.label;
    rgSettingsFit(YES);
    rgSettingsFocusFirstControl(self.view.window);
}
@end

@implementation RGSettingsWindow
- (void)sendEvent:(NSEvent *)event {
    // A click anywhere but on the recording recorder ends its recording. A click on
    // the recorder itself reaches its mouseDown:, which stops it.
    if ((event.type == NSEventTypeLeftMouseDown || event.type == NSEventTypeRightMouseDown) &&
        [self.firstResponder isKindOfClass:[RGSettingsRecorder class]] &&
        [self.contentView.superview hitTest:event.locationInWindow] != self.firstResponder) {
        [(RGSettingsRecorder *)self.firstResponder stopRecording];
    }
    [super sendEvent:event];
}

- (BOOL)performKeyEquivalent:(NSEvent *)event {
    // A recorder that is recording takes every chord, Command-W and Control-Tab too.
    if ([self.firstResponder isKindOfClass:[RGSettingsRecorder class]] && [(RGSettingsRecorder *)self.firstResponder record:event]) return YES;
    if (event.type == NSEventTypeKeyDown) {
        NSEventModifierFlags flags = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask & ~(NSEventModifierFlagCapsLock | NSEventModifierFlagNumericPad | NSEventModifierFlagFunction);
        NSString *key = event.charactersIgnoringModifiers.lowercaseString;
        if (flags == NSEventModifierFlagCommand && [key isEqualToString:@"w"]) {
            [self performClose:nil];
            return YES;
        }
        BOOL controlTab = (flags & ~NSEventModifierFlagShift) == NSEventModifierFlagControl && event.keyCode == 48;
        NSTabViewController *tabs = [self.contentViewController isKindOfClass:[NSTabViewController class]] ? (NSTabViewController *)self.contentViewController : nil;
        if (controlTab && tabs.tabViewItems.count > 1) {
            NSInteger count = (NSInteger)tabs.tabViewItems.count;
            NSInteger step = (flags & NSEventModifierFlagShift) ? -1 : 1;
            tabs.selectedTabViewItemIndex = (tabs.selectedTabViewItemIndex + step + count) % count;
            return YES;
        }
    }
    return [super performKeyEquivalent:event];
}
@end

// rgSettingsFirstKeyControl returns the first visible, enabled control under view in
// reading order, or nil.
static NSView *rgSettingsFirstKeyControl(NSView *view) {
    if (view.hidden) return nil;
    if ([view isKindOfClass:[NSControl class]] && ((NSControl *)view).enabled && view.acceptsFirstResponder && ![view isKindOfClass:[NSTextField class]]) return view;
    for (NSView *child in view.subviews) {
        NSView *found = rgSettingsFirstKeyControl(child);
        if (found) return found;
    }
    return nil;
}

// rgSettingsFocusFirstControl makes the selected tab's first control the window's
// initial first responder, where Tab starts. It also takes focus when nothing in the
// window has it yet, so a keyboard user can start at once.
static void rgSettingsFocusFirstControl(NSWindow *window) {
    NSView *root = settingsTabs.tabView.selectedTabViewItem.viewController.view;
    NSView *first = root ? rgSettingsFirstKeyControl(root) : nil;
    if (!window || !first) return;
    window.initialFirstResponder = first;
    NSResponder *current = window.firstResponder;
    BOOL inContent = [current isKindOfClass:[NSView class]] && [(NSView *)current isDescendantOf:root];
    if (!inContent) [window makeFirstResponder:first];
}

@implementation RGSettingsTarget
- (NSString *)controlID:(NSControl *)control {
    return control.identifier;
}

- (void)toggleChanged:(NSButton *)sender {
    rgSettingsQueue([self controlID:sender], sender.state == NSControlStateValueOn ? @"true" : @"false");
}

// selectModelValueOf shows the model's selection again in popup.
- (void)selectModelValueOf:(NSPopUpButton *)popup {
    NSString *selected = rgSettingsString(settingsModelControls[popup.identifier][@"selected"]);
    for (NSMenuItem *item in popup.itemArray) {
        if ([item.representedObject isEqual:selected]) { [popup selectItem:item]; return; }
    }
}

- (void)popupChanged:(NSPopUpButton *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    NSString *value = sender.selectedItem.representedObject;
    if (!value || [value isEqual:rgSettingsString(model[@"selected"])]) return;
    NSDictionary *confirm = [model[@"confirm"] isKindOfClass:[NSDictionary class]] ? model[@"confirm"] : nil;
    if (!confirm || !sender.window) {
        rgSettingsQueue(controlID, value);
        return;
    }
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = rgSettingsString(confirm[@"message"]);
    alert.informativeText = rgSettingsString(confirm[@"info"]);
    [alert addButtonWithTitle:rgSettingsString(confirm[@"ok"])];
    [alert addButtonWithTitle:rgSettingsString(confirm[@"cancel"])];
    NSString *chosen = [[value copy] autorelease];
    [alert beginSheetModalForWindow:sender.window completionHandler:^(NSModalResponse response) {
        if (response == NSAlertFirstButtonReturn) {
            rgSettingsQueue(controlID, chosen);
        } else {
            [self selectModelValueOf:sender];
        }
    }];
}

- (void)sliderChanged:(NSSlider *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    settingsValueLabels[controlID].stringValue = rgSettingsSliderText(sender.doubleValue, rgSettingsString(model[@"unit"]));
    // A drag reports every step; only its end, or a change from the keyboard or
    // Accessibility, is a commit.
    NSEventType type = NSApp.currentEvent ? NSApp.currentEvent.type : NSEventTypeApplicationDefined;
    if (type == NSEventTypeLeftMouseDragged || type == NSEventTypeLeftMouseDown) return;
    rgSettingsQueue(controlID, [NSString stringWithFormat:@"%.0f", round(sender.doubleValue)]);
}

- (void)numberChanged:(NSTextField *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    NSString *text = [sender.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
    if (text.length == 0) {
        sender.doubleValue = rgSettingsNumber(model[@"number"]);
        return;
    }
    double value = round(text.doubleValue);
    if (value == round(rgSettingsNumber(model[@"number"]))) return;
    rgSettingsQueue(controlID, [NSString stringWithFormat:@"%.0f", value]);
}

- (void)choiceChanged:(NSButton *)sender {
    NSString *controlID = [self controlID:sender];
    NSArray *options = rgSettingsArray(settingsModelControls[controlID][@"options"]);
    NSArray<NSButton *> *boxes = settingsChoiceBoxes[controlID];
    NSMutableArray<NSString *> *values = [NSMutableArray array];
    for (NSUInteger i = 0; i < boxes.count && i < options.count; i++) {
        if (boxes[i].state == NSControlStateValueOn && [options[i] isKindOfClass:[NSDictionary class]]) {
            [values addObject:rgSettingsString(options[i][@"value"])];
        }
    }
    rgSettingsQueue(controlID, [values componentsJoinedByString:@","]);
}

// runPanelFor runs the button's file panel as a sheet, or queues the click.
- (void)runPanelFor:(NSString *)controlID window:(NSWindow *)window {
    NSDictionary *model = settingsModelControls[controlID];
    NSString *panelKind = rgSettingsString(model[@"panel"]);
    NSSavePanel *panel = nil;
    if ([panelKind isEqualToString:@"open"]) {
        NSOpenPanel *open = [NSOpenPanel openPanel];
        open.canChooseDirectories = NO;
        open.allowsMultipleSelection = NO;
        panel = open;
    } else if ([panelKind isEqualToString:@"save"]) {
        panel = [NSSavePanel savePanel];
        panel.nameFieldStringValue = rgSettingsString(model[@"fileName"]);
    } else {
        rgSettingsQueue(controlID, @"");
        return;
    }
    NSString *dir = rgSettingsString(model[@"dir"]);
    if (dir.length) panel.directoryURL = [NSURL fileURLWithPath:dir isDirectory:YES];
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    panel.allowedFileTypes = @[@"json"];
#pragma clang diagnostic pop
    NSString *queuedID = [[controlID copy] autorelease];
    void (^done)(NSModalResponse) = ^(NSModalResponse response) {
        if (response == NSModalResponseOK && panel.URL.path.length) rgSettingsQueue(queuedID, panel.URL.path);
    };
    if (window) {
        [panel beginSheetModalForWindow:window completionHandler:done];
    } else {
        done([panel runModal]);
    }
}

- (void)clearShortcut:(NSButton *)sender {
    rgSettingsQueue([self controlID:sender], @"");
}

- (void)buttonClicked:(NSButton *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    NSDictionary *confirm = [model[@"confirm"] isKindOfClass:[NSDictionary class]] ? model[@"confirm"] : nil;
    NSWindow *window = sender.window;
    if (!confirm || !window) {
        [self runPanelFor:controlID window:window];
        return;
    }
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = rgSettingsString(confirm[@"message"]);
    alert.informativeText = rgSettingsString(confirm[@"info"]);
    [alert addButtonWithTitle:rgSettingsString(confirm[@"ok"])];
    [alert addButtonWithTitle:rgSettingsString(confirm[@"cancel"])];
    NSString *queuedID = [[controlID copy] autorelease];
    [alert beginSheetModalForWindow:window completionHandler:^(NSModalResponse response) {
        if (response != NSAlertFirstButtonReturn) return;
        // The alert's sheet is still closing; the panel's sheet follows it.
        dispatch_async(dispatch_get_main_queue(), ^{ [self runPanelFor:queuedID window:window]; });
    }];
}

@end

static NSTextField *rgSettingsCaption(NSString *text) {
    NSTextField *label = [NSTextField wrappingLabelWithString:text ?: @""];
    label.font = [NSFont systemFontOfSize:[NSFont smallSystemFontSize]];
    label.textColor = [NSColor secondaryLabelColor];
    label.preferredMaxLayoutWidth = RG_SETTINGS_WIDTH - 60;
    return label;
}

// rgSettingsApplyControl shows one model entry in its control.
static void rgSettingsApplyControl(NSDictionary *control) {
    NSString *controlID = rgSettingsString(control[@"id"]);
    NSView *rowView = settingsRows[controlID];
    if (!rowView) return;
    NSDictionary *previous = [[settingsModelControls[controlID] retain] autorelease];
    settingsModelControls[controlID] = control;
    rowView.hidden = rgSettingsBool(control[@"hidden"]);
    BOOL enabled = rgSettingsBool(control[@"enabled"]);
    NSString *kind = rgSettingsString(control[@"kind"]);
    if ([kind isEqualToString:@"choices"]) {
        NSArray *options = rgSettingsArray(control[@"options"]);
        NSArray *values = rgSettingsArray(control[@"values"]);
        NSArray<NSButton *> *boxes = settingsChoiceBoxes[controlID];
        for (NSUInteger i = 0; i < boxes.count; i++) {
            NSDictionary *option = i < options.count && [options[i] isKindOfClass:[NSDictionary class]] ? options[i] : @{};
            boxes[i].title = rgSettingsString(option[@"title"]);
            boxes[i].accessibilityLabel = [NSString stringWithFormat:@"%@: %@", rgSettingsString(control[@"title"]), boxes[i].title];
            boxes[i].state = [values containsObject:rgSettingsString(option[@"value"])] ? NSControlStateValueOn : NSControlStateValueOff;
            boxes[i].enabled = enabled;
        }
    }
    NSControl *view = settingsControls[controlID];
    view.enabled = enabled;
    if ([kind isEqualToString:@"label"]) {
        settingsValueLabels[controlID].stringValue = rgSettingsString(control[@"text"]);
    } else if ([kind isEqualToString:@"number"]) {
        NSTextField *field = (NSTextField *)view;
        NSNumberFormatter *formatter = field.formatter;
        formatter.minimum = @(rgSettingsNumber(control[@"min"]));
        formatter.maximum = @(rgSettingsNumber(control[@"max"]));
        // A field with typed text not sent yet keeps it; otherwise it shows the model,
        // also while it has focus, so a converted value replaces the one sent.
        NSString *typed = field.currentEditor ? field.currentEditor.string : field.stringValue;
        BOOL unsent = field.currentEditor && typed.doubleValue != round(rgSettingsNumber(previous[@"number"]));
        if (!unsent) field.doubleValue = round(rgSettingsNumber(control[@"number"]));
        settingsValueLabels[controlID].stringValue = rgSettingsString(control[@"unit"]);
    } else if ([kind isEqualToString:@"toggle"]) {
        ((NSButton *)view).state = rgSettingsBool(control[@"on"]) ? NSControlStateValueOn : NSControlStateValueOff;
    } else if ([kind isEqualToString:@"popup"]) {
        NSPopUpButton *popup = (NSPopUpButton *)view;
        [popup removeAllItems];
        NSString *selected = rgSettingsString(control[@"selected"]);
        for (id option in rgSettingsArray(control[@"options"])) {
            if (![option isKindOfClass:[NSDictionary class]]) continue;
            NSMenuItem *item = [[[NSMenuItem alloc] initWithTitle:rgSettingsString(option[@"title"]) action:nil keyEquivalent:@""] autorelease];
            item.representedObject = rgSettingsString(option[@"value"]);
            item.enabled = !rgSettingsBool(option[@"disabled"]);
            [popup.menu addItem:item];
            if ([item.representedObject isEqual:selected]) [popup selectItem:item];
        }
    } else if ([kind isEqualToString:@"shortcut"]) {
        RGSettingsRecorder *recorder = (RGSettingsRecorder *)view;
        recorder.chord = rgSettingsString(control[@"text"]);
        recorder.placeholder = rgSettingsString(control[@"placeholder"]);
        recorder.prompt = rgSettingsString(control[@"prompt"]);
        [recorder showTitle];
        NSButton *clear = settingsClearButtons[controlID];
        clear.hidden = recorder.chord.length == 0;
        clear.enabled = enabled;
    } else if ([kind isEqualToString:@"slider"]) {
        NSSlider *slider = (NSSlider *)view;
        slider.minValue = rgSettingsNumber(control[@"min"]);
        slider.maxValue = rgSettingsNumber(control[@"max"]);
        slider.doubleValue = rgSettingsNumber(control[@"number"]);
        settingsValueLabels[controlID].stringValue = rgSettingsSliderText(slider.doubleValue, rgSettingsString(control[@"unit"]));
    }
    NSTextField *note = settingsNotes[controlID];
    NSString *noteText = rgSettingsString(control[@"note"]);
    note.stringValue = noteText;
    note.hidden = noteText.length == 0;
}

// rgSettingsRow builds one control's row and registers its views.
static NSView *rgSettingsRow(NSDictionary *control) {
    NSString *controlID = rgSettingsString(control[@"id"]);
    NSString *kind = rgSettingsString(control[@"kind"]);
    NSString *title = rgSettingsString(control[@"title"]);
    NSControl *view = nil;
    NSView *line = nil;
    if ([kind isEqualToString:@"toggle"]) {
        NSButton *box = [NSButton checkboxWithTitle:title target:settingsTarget action:@selector(toggleChanged:)];
        box.accessibilityLabel = title;
        view = box;
        line = box;
    } else if ([kind isEqualToString:@"popup"]) {
        NSPopUpButton *popup = [[[NSPopUpButton alloc] initWithFrame:NSZeroRect pullsDown:NO] autorelease];
        popup.autoenablesItems = NO;
        popup.target = settingsTarget;
        popup.action = @selector(popupChanged:);
        popup.accessibilityLabel = title;
        // Upstream's longest mode title is wider than the window, so the popup is
        // capped and truncates its title.
        [popup setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
        [popup.widthAnchor constraintLessThanOrEqualToConstant:280].active = YES;
        view = popup;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], popup]];
    } else if ([kind isEqualToString:@"slider"]) {
        NSSlider *slider = [NSSlider sliderWithValue:0 minValue:0 maxValue:1 target:settingsTarget action:@selector(sliderChanged:)];
        slider.continuous = YES;
        slider.accessibilityLabel = title;
        [slider.widthAnchor constraintEqualToConstant:200].active = YES;
        NSTextField *value = [NSTextField labelWithString:@""];
        value.alignment = NSTextAlignmentRight;
        value.accessibilityElement = NO;
        [value.widthAnchor constraintEqualToConstant:50].active = YES;
        settingsValueLabels[controlID] = value;
        view = slider;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], slider, value]];
    } else if ([kind isEqualToString:@"number"]) {
        NSTextField *field = [NSTextField textFieldWithString:@""];
        NSNumberFormatter *formatter = [[[NSNumberFormatter alloc] init] autorelease];
        formatter.allowsFloats = NO;
        formatter.usesGroupingSeparator = NO;
        field.formatter = formatter;
        field.alignment = NSTextAlignmentRight;
        field.target = settingsTarget;
        field.action = @selector(numberChanged:);
        field.cell.sendsActionOnEndEditing = YES;
        field.accessibilityLabel = title;
        [field.widthAnchor constraintEqualToConstant:80].active = YES;
        NSTextField *unit = [NSTextField labelWithString:@""];
        settingsValueLabels[controlID] = unit;
        view = field;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], field, unit]];
    } else if ([kind isEqualToString:@"shortcut"]) {
        RGSettingsRecorder *recorder = [[[RGSettingsRecorder alloc] initWithFrame:NSZeroRect] autorelease];
        recorder.bezelStyle = NSBezelStyleRounded;
        recorder.target = recorder;
        recorder.action = @selector(pressed:);
        recorder.accessibilityLabel = title;
        [recorder.widthAnchor constraintEqualToConstant:160].active = YES;
        NSButton *clear = [NSButton buttonWithTitle:@"" target:settingsTarget action:@selector(clearShortcut:)];
        clear.bordered = NO;
        if (@available(macOS 11.0, *)) {
            clear.image = [NSImage imageWithSystemSymbolName:@"xmark.circle.fill" accessibilityDescription:nil];
        } else {
            clear.title = @"×";
        }
        clear.imagePosition = NSImageOnly;
        clear.identifier = controlID;
        clear.accessibilityLabel = title;
        settingsClearButtons[controlID] = clear;
        NSTextField *label = [NSTextField labelWithString:title];
        label.lineBreakMode = NSLineBreakByTruncatingTail;
        [label setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
        // A fixed title column lines the recorders up, as upstream's table does.
        [label.widthAnchor constraintEqualToConstant:240].active = YES;
        view = recorder;
        NSStackView *stack = [NSStackView stackViewWithViews:@[label, recorder, clear]];
        stack.detachesHiddenViews = NO;
        line = stack;
    } else if ([kind isEqualToString:@"choices"]) {
        NSMutableArray<NSView *> *views = [NSMutableArray arrayWithObject:[NSTextField labelWithString:title]];
        NSMutableArray<NSButton *> *boxes = [NSMutableArray array];
        for (NSUInteger i = 0; i < rgSettingsArray(control[@"options"]).count; i++) {
            NSButton *box = [NSButton checkboxWithTitle:@"" target:settingsTarget action:@selector(choiceChanged:)];
            box.identifier = controlID;
            // Each box is read as its group's title and its own option.
            id option = rgSettingsArray(control[@"options"])[i];
            NSString *optionTitle = [option isKindOfClass:[NSDictionary class]] ? rgSettingsString(option[@"title"]) : @"";
            box.accessibilityLabel = optionTitle.length ? [NSString stringWithFormat:@"%@: %@", title, optionTitle] : title;
            [boxes addObject:box];
            [views addObject:box];
        }
        settingsChoiceBoxes[controlID] = boxes;
        line = [NSStackView stackViewWithViews:views];
        ((NSStackView *)line).spacing = 12;
    } else if ([kind isEqualToString:@"button"]) {
        NSButton *button = [NSButton buttonWithTitle:title target:settingsTarget action:@selector(buttonClicked:)];
        if (@available(macOS 11.0, *)) {
            NSString *symbol = rgSettingsString(control[@"symbol"]);
            if (symbol.length) {
                button.image = [NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil];
                button.imagePosition = NSImageLeading;
            }
        }
        button.accessibilityLabel = title;
        view = button;
        line = button;
    } else if ([kind isEqualToString:@"label"]) {
        NSTextField *value = [NSTextField labelWithString:@""];
        value.textColor = [NSColor secondaryLabelColor];
        value.accessibilityLabel = title;
        settingsValueLabels[controlID] = value;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], value]];
    } else if ([kind isEqualToString:@"section"]) {
        if (title.length == 0) {
            NSBox *separator = [[[NSBox alloc] initWithFrame:NSZeroRect] autorelease];
            separator.boxType = NSBoxSeparator;
            [separator.widthAnchor constraintEqualToConstant:RG_SETTINGS_WIDTH - 60].active = YES;
            line = separator;
        } else {
            NSTextField *heading = [NSTextField labelWithString:title];
            heading.font = [NSFont boldSystemFontOfSize:[NSFont systemFontSize]];
            NSMutableArray<NSView *> *views = [NSMutableArray array];
            if (@available(macOS 11.0, *)) {
                NSString *symbol = rgSettingsString(control[@"symbol"]);
                NSImage *image = symbol.length ? [NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil] : nil;
                if (image) {
                    NSImageView *icon = [NSImageView imageViewWithImage:image];
                    icon.accessibilityElement = NO;
                    [views addObject:icon];
                }
            }
            [views addObject:heading];
            line = [NSStackView stackViewWithViews:views];
            heading.accessibilityRole = NSAccessibilityStaticTextRole;
        }
    } else {
        return nil;
    }
    if (view) {
        view.identifier = controlID;
        settingsControls[controlID] = view;
    }
    NSTextField *note = rgSettingsCaption(@"");
    settingsNotes[controlID] = note;
    NSStackView *row = [NSStackView stackViewWithViews:@[line, note]];
    row.orientation = NSUserInterfaceLayoutOrientationVertical;
    row.alignment = NSLayoutAttributeLeading;
    row.spacing = 2;
    row.detachesHiddenViews = YES;
    settingsRows[controlID] = row;
    rgSettingsApplyControl(control);
    return row;
}

// rgSettingsSize sizes a tab's view to fit its rows at the window width.
static void rgSettingsSize(NSViewController *controller) {
    NSView *root = controller.view;
    NSView *rows = [root isKindOfClass:[NSScrollView class]] ? ((NSScrollView *)root).documentView : root;
    [rows layoutSubtreeIfNeeded];
    NSSize fit = rows.fittingSize;
    NSSize size = NSMakeSize(RG_SETTINGS_WIDTH, MIN(fit.height, RG_SETTINGS_MAX_HEIGHT));
    controller.preferredContentSize = size;
}

static NSString *rgSettingsSignatureOf(NSArray *tabs) {
    NSMutableArray<NSString *> *parts = [NSMutableArray array];
    for (id tab in tabs) {
        if (![tab isKindOfClass:[NSDictionary class]]) continue;
        [parts addObject:rgSettingsString(tab[@"id"])];
        for (id control in rgSettingsArray(tab[@"controls"])) {
            if (![control isKindOfClass:[NSDictionary class]]) continue;
            [parts addObject:[NSString stringWithFormat:@"%@:%@", rgSettingsString(control[@"id"]), rgSettingsString(control[@"kind"])]];
        }
        [parts addObject:@"|"];
    }
    return [parts componentsJoinedByString:@","];
}

// rgSettingsBuild replaces the window's tabs with the model's.
static void rgSettingsBuild(NSArray *tabs, NSString *notice) {
    [settingsControls removeAllObjects];
    [settingsNotes removeAllObjects];
    [settingsValueLabels removeAllObjects];
    [settingsModelControls removeAllObjects];
    [settingsRows removeAllObjects];
    [settingsChoiceBoxes removeAllObjects];
    [settingsClearButtons removeAllObjects];
    [settingsNotices removeAllObjects];
    while (settingsTabs.tabViewItems.count > 0) {
        [settingsTabs removeTabViewItem:settingsTabs.tabViewItems.lastObject];
    }
    NSInteger selectIndex = 0;
    for (id tab in tabs) {
        if (![tab isKindOfClass:[NSDictionary class]]) continue;
        NSMutableArray<NSView *> *rows = [NSMutableArray array];
        NSTextField *noticeLabel = rgSettingsCaption(notice);
        noticeLabel.hidden = notice.length == 0;
        [settingsNotices addObject:noticeLabel];
        [rows addObject:noticeLabel];
        for (id control in rgSettingsArray(tab[@"controls"])) {
            if (![control isKindOfClass:[NSDictionary class]]) continue;
            NSView *row = rgSettingsRow(control);
            if (row) [rows addObject:row];
        }
        NSStackView *stack = [NSStackView stackViewWithViews:rows];
        stack.orientation = NSUserInterfaceLayoutOrientationVertical;
        stack.alignment = NSLayoutAttributeLeading;
        stack.spacing = 14;
        stack.edgeInsets = NSEdgeInsetsMake(20, 30, 24, 30);
        stack.detachesHiddenViews = YES;
        [stack.widthAnchor constraintEqualToConstant:RG_SETTINGS_WIDTH].active = YES;
        NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 0, RG_SETTINGS_WIDTH, 100)] autorelease];
        scroll.contentView = [[[RGSettingsFlippedClipView alloc] init] autorelease];
        scroll.hasVerticalScroller = YES;
        scroll.autohidesScrollers = YES;
        scroll.drawsBackground = NO;
        stack.translatesAutoresizingMaskIntoConstraints = NO;
        scroll.documentView = stack;
        [stack.topAnchor constraintEqualToAnchor:scroll.contentView.topAnchor].active = YES;
        [stack.leadingAnchor constraintEqualToAnchor:scroll.contentView.leadingAnchor].active = YES;
        NSViewController *controller = [[[NSViewController alloc] init] autorelease];
        controller.view = scroll;
        NSString *title = rgSettingsString(tab[@"title"]);
        controller.title = title;
        rgSettingsSize(controller);
        NSTabViewItem *item = [NSTabViewItem tabViewItemWithViewController:controller];
        item.label = title;
        item.identifier = rgSettingsString(tab[@"id"]);
        if (@available(macOS 11.0, *)) {
            item.image = [NSImage imageWithSystemSymbolName:rgSettingsString(tab[@"symbol"]) accessibilityDescription:title];
        }
        if (settingsSelectedTab && [item.identifier isEqual:settingsSelectedTab]) {
            selectIndex = (NSInteger)settingsTabs.tabViewItems.count;
        }
        [settingsTabs addTabViewItem:item];
    }
    if (settingsTabs.tabViewItems.count > 0) {
        settingsTabs.selectedTabViewItemIndex = selectIndex;
        settingsWindow.title = settingsTabs.tabViewItems[selectIndex].label;
        rgSettingsFit(NO);
        // Tab order follows the visual order of the rows, including after a rebuild.
        settingsWindow.autorecalculatesKeyViewLoop = YES;
        [settingsWindow recalculateKeyViewLoop];
        rgSettingsFocusFirstControl(settingsWindow);
    }
}

// rgSettingsApply shows the model in the window, building it when its structure
// changed. It returns NO when the model does not parse.
static BOOL rgSettingsApply(const char *json) {
    if (!json) return NO;
    NSData *data = [NSData dataWithBytes:json length:strlen(json)];
    id model = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    if (![model isKindOfClass:[NSDictionary class]]) return NO;
    NSArray *tabs = rgSettingsArray(model[@"tabs"]);
    NSString *notice = rgSettingsString(model[@"notice"]);
    NSString *signature = rgSettingsSignatureOf(tabs);
    if (![signature isEqual:settingsSignature]) {
        [settingsSignature release];
        settingsSignature = [signature copy];
        rgSettingsBuild(tabs, notice);
        return YES;
    }
    for (NSTextField *label in settingsNotices) {
        label.stringValue = notice;
        label.hidden = notice.length == 0;
    }
    for (id tab in tabs) {
        if (![tab isKindOfClass:[NSDictionary class]]) continue;
        for (id control in rgSettingsArray(tab[@"controls"])) {
            if ([control isKindOfClass:[NSDictionary class]]) rgSettingsApplyControl(control);
        }
    }
    // A caption that appeared or went away changes a tab's height.
    for (NSTabViewItem *item in settingsTabs.tabViewItems) {
        rgSettingsSize(item.viewController);
    }
    rgSettingsFit(YES);
    return YES;
}

int rg_settings_show(const char *model, char *err, int errlen) {
    @autoreleasepool {
        rgEnsureApplication();
        BOOL created = NO;
        if (!settingsWindow) {
            settingsControls = [[NSMutableDictionary alloc] init];
            settingsNotes = [[NSMutableDictionary alloc] init];
            settingsValueLabels = [[NSMutableDictionary alloc] init];
            settingsModelControls = [[NSMutableDictionary alloc] init];
            settingsRows = [[NSMutableDictionary alloc] init];
            settingsChoiceBoxes = [[NSMutableDictionary alloc] init];
            settingsClearButtons = [[NSMutableDictionary alloc] init];
            settingsNotices = [[NSMutableArray alloc] init];
            settingsTarget = [[RGSettingsTarget alloc] init];
            settingsTabs = [[RGSettingsTabController alloc] init];
            settingsTabs.tabStyle = NSTabViewControllerTabStyleToolbar;
            settingsWindow = [[RGSettingsWindow windowWithContentViewController:settingsTabs] retain];
            settingsWindow.styleMask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable;
            settingsWindow.releasedWhenClosed = NO;
            if (@available(macOS 11.0, *)) {
                settingsWindow.toolbarStyle = NSWindowToolbarStylePreference;
            }
            created = YES;
        }
        if (!rgSettingsApply(model)) {
            seterr(err, errlen, "settings window: the model is not a JSON object");
            return -1;
        }
        if (created) [settingsWindow center];
        if (settingsQuiet) {
            [settingsWindow orderBack:nil];
        } else {
            [NSApp activateIgnoringOtherApps:YES];
            [settingsWindow makeKeyAndOrderFront:nil];
        }
        return 0;
    }
}

void rg_settings_update(const char *model) {
    @autoreleasepool {
        if (!settingsWindow) return;
        rgSettingsApply(model);
    }
}

int rg_settings_take(char *controlID, int idLen, char *value, int valueLen, int *idNeeded, int *valueNeeded) {
    if (!controlID || idLen < 1 || !value || valueLen < 1 || !idNeeded || !valueNeeded || settingsQueue.count == 0) return 0;
    @autoreleasepool {
        NSArray<NSString *> *change = settingsQueue.firstObject;
        const char *idText = change[0].UTF8String ?: "", *valueText = change[1].UTF8String ?: "";
        size_t idSize = strlen(idText) + 1, valueSize = strlen(valueText) + 1;
        if (idSize > INT_MAX || valueSize > INT_MAX) {
            [settingsQueue removeObjectAtIndex:0];
            return 0;
        }
        *idNeeded = (int)idSize;
        *valueNeeded = (int)valueSize;
        // A change that does not fit stays queued, so the caller can take it whole.
        if (idSize > (size_t)idLen || valueSize > (size_t)valueLen) return -1;
        memcpy(controlID, idText, idSize);
        memcpy(value, valueText, valueSize);
        [settingsQueue removeObjectAtIndex:0];
        return 1;
    }
}

void rg_settings_queue_for_test(const char *controlID, const char *value) {
    if (!controlID || !value) return;
    @autoreleasepool {
        rgSettingsQueue([NSString stringWithUTF8String:controlID], [NSString stringWithUTF8String:value]);
    }
}

// rg_settings_key_loop writes the accessibility label of every view in the settings
// window's key view loop, starting at the initial first responder, one per line. It
// is what Tab visits when full keyboard access is on, in order, and lets a test check the loop without synthesizing
// input. It returns the line count.
int rg_settings_key_loop(char *buf, int len) {
    if (!buf || len < 1) return 0;
    buf[0] = 0;
    @autoreleasepool {
        NSView *start = (NSView *)settingsWindow.initialFirstResponder;
        if (![start isKindOfClass:[NSView class]]) return 0;
        NSMutableString *text = [NSMutableString string];
        int count = 0, lines = 0;
        NSView *view = start;
        do {
            // The loop also holds views that never take focus; list the controls.
            if ([view isKindOfClass:[NSControl class]] && ((NSControl *)view).enabled && !view.hiddenOrHasHiddenAncestor && view.acceptsFirstResponder) {
                NSString *label = view.accessibilityLabel.length ? view.accessibilityLabel : NSStringFromClass([view class]);
                [text appendFormat:@"%@\n", label];
                lines++;
            }
            count++;
            view = view.nextKeyView;
        } while (view && view != start && count < 200);
        snprintf(buf, len, "%s", text.UTF8String);
        return lines;
    }
}

// rg_settings_send_key hands a key-down with the keyCode and modifier flags (an
// NSEventModifierFlags mask) to the settings window's performKeyEquivalent: only, in
// this process, so no input reaches another application. It returns 1 when the window
// handled it. rg_settings_is_visible and rg_settings_title let a test see the result.
int rg_settings_send_key(int keyCode, unsigned long flags, const char *chars) {
    @autoreleasepool {
        if (!settingsWindow) return 0;
        NSString *text = [NSString stringWithUTF8String:chars ? chars : ""];
        NSEvent *event = [NSEvent keyEventWithType:NSEventTypeKeyDown location:NSZeroPoint modifierFlags:(NSEventModifierFlags)flags timestamp:0 windowNumber:settingsWindow.windowNumber context:nil characters:text charactersIgnoringModifiers:text isARepeat:NO keyCode:(unsigned short)keyCode];
        return [settingsWindow performKeyEquivalent:event] ? 1 : 0;
    }
}

int rg_settings_is_visible(void) { return settingsWindow.visible ? 1 : 0; }

int rg_settings_press_focused(void) {
    @autoreleasepool {
        NSResponder *responder = settingsWindow.firstResponder;
        // A window that never became key keeps itself as first responder; then the
        // initial first responder is where Tab would start.
        if (![responder isKindOfClass:[NSButton class]]) {
            responder = settingsWindow.initialFirstResponder;
            if (![responder isKindOfClass:[NSButton class]] || ![settingsWindow makeFirstResponder:responder]) return 0;
        }
        [(NSButton *)responder performClick:nil];
        return 1;
    }
}

void rg_settings_title(char *buf, int len) {
    if (buf && len > 0) snprintf(buf, len, "%s", settingsWindow.title.UTF8String ?: "");
}

void rg_settings_set_quiet(int quiet) { settingsQuiet = quiet != 0; }

// rg_settings_app_active handles this process's pending events for a moment, which is
// how AppKit learns of an activation, and reports whether the process is active.
int rg_settings_app_active(void) {
    @autoreleasepool {
        NSDate *until = [NSDate dateWithTimeIntervalSinceNow:0.3];
        NSEvent *event;
        while ((event = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:until inMode:NSDefaultRunLoopMode dequeue:YES])) {
            [NSApp sendEvent:event];
        }
        return NSApp.active || NSRunningApplication.currentApplication.active ? 1 : 0;
    }
}

// rg_settings_deliver_key hands the settings window a key-down, or with down 0 a
// flags-changed event, in this process only. As NSApplication does, a key-down with
// Control or Command goes to performKeyEquivalent: first; everything else, and an
// unhandled chord, goes to sendEvent:. It returns 1 when performKeyEquivalent: took
// the event, 2 when it went to sendEvent:, or 0 without a window.
int rg_settings_deliver_key(int down, int keyCode, unsigned long flags, const char *chars, int repeat) {
    @autoreleasepool {
        if (!settingsWindow) return 0;
        NSString *text = down ? [NSString stringWithUTF8String:chars ? chars : ""] : @"";
        NSEvent *event = [NSEvent keyEventWithType:down ? NSEventTypeKeyDown : NSEventTypeFlagsChanged location:NSZeroPoint modifierFlags:(NSEventModifierFlags)flags timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:settingsWindow.windowNumber context:nil characters:text charactersIgnoringModifiers:text isARepeat:repeat != 0 keyCode:(unsigned short)keyCode];
        if (!event) return 0;
        if (down && (flags & (NSEventModifierFlagControl | NSEventModifierFlagCommand)) && [settingsWindow performKeyEquivalent:event]) return 1;
        [settingsWindow sendEvent:event];
        return 2;
    }
}

// rg_settings_click sends the settings window a left click, in this process only,
// on the recorder with controlID, selecting its tab first, or with an empty
// controlID on the window's empty bottom-left corner. It returns 1 when the click
// point hits the intended view. It sends no click to any other kind of control,
// whose tracking loop would wait for the real mouse.
int rg_settings_click(const char *controlID) {
    @autoreleasepool {
        if (!settingsWindow || !controlID) return 0;
        NSView *target = nil;
        NSPoint point = NSMakePoint(5, 5);
        if (controlID[0]) {
            target = settingsControls[[NSString stringWithUTF8String:controlID]];
            if (![target isKindOfClass:[RGSettingsRecorder class]]) return 0;
            NSArray<NSTabViewItem *> *items = settingsTabs.tabViewItems;
            for (NSUInteger i = 0; i < items.count; i++) {
                if ([target isDescendantOf:items[i].viewController.view]) settingsTabs.selectedTabViewItemIndex = (NSInteger)i;
            }
            [settingsWindow layoutIfNeeded];
            [target scrollRectToVisible:target.bounds];
            [settingsWindow layoutIfNeeded];
            point = [target convertPoint:NSMakePoint(NSMidX(target.bounds), NSMidY(target.bounds)) toView:nil];
        }
        NSView *hit = [settingsWindow.contentView.superview hitTest:point];
        if (target ? hit != target : [hit isKindOfClass:[NSControl class]]) return 0;
        NSEventType types[] = { NSEventTypeLeftMouseDown, NSEventTypeLeftMouseUp };
        for (int i = 0; i < 2; i++) {
            NSEvent *event = [NSEvent mouseEventWithType:types[i] location:point modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:settingsWindow.windowNumber context:nil eventNumber:0 clickCount:1 pressure:i ? 0 : 1];
            [settingsWindow sendEvent:event];
        }
        return 1;
    }
}

// rg_settings_row writes the title of the recorder with controlID and its row's
// caption ("" when hidden). It returns 1 while it records, 0 when idle, or -1 when
// there is no such recorder.
int rg_settings_row(const char *controlID, char *title, int titleLen, char *note, int noteLen) {
    if (!controlID || !title || titleLen < 1 || !note || noteLen < 1) return -1;
    @autoreleasepool {
        NSString *key = [NSString stringWithUTF8String:controlID];
        RGSettingsRecorder *recorder = (RGSettingsRecorder *)settingsControls[key];
        if (![recorder isKindOfClass:[RGSettingsRecorder class]]) return -1;
        NSTextField *caption = settingsNotes[key];
        snprintf(title, titleLen, "%s", recorder.title.UTF8String ?: "");
        snprintf(note, noteLen, "%s", caption.hidden ? "" : (caption.stringValue.UTF8String ?: ""));
        return recorder.recording ? 1 : 0;
    }
}

// rg_settings_resign_key posts the notification AppKit posts when the settings
// window stops being key.
void rg_settings_resign_key(void) {
    @autoreleasepool {
        if (settingsWindow) [[NSNotificationCenter defaultCenter] postNotificationName:NSWindowDidResignKeyNotification object:settingsWindow];
    }
}

void rg_settings_close(void) {
    @autoreleasepool {
        [settingsWindow close];
        [settingsQueue removeAllObjects];
    }
}

// rg_open_file opens path with its default application, as Finder does on a
// double-click. It returns 1 when NSWorkspace accepts the file, 0 when it does not,
// and -1 when path is missing or not valid UTF-8, which names no file to open.
int rg_open_file(const char *path) {
    @autoreleasepool {
        NSString *string = path ? [NSString stringWithUTF8String:path] : nil;
        if (!string) { return -1; }
        NSURL *url = [NSURL fileURLWithPath:string];
        return [[NSWorkspace sharedWorkspace] openURL:url] ? 1 : 0;
    }
}

// Accessibility onboarding (listen --menu-bar). rg_accessibility_trusted reports
// AXIsProcessTrusted. rg_accessibility_prompt calls AXIsProcessTrustedWithOptions
// with the prompt option, which shows the system prompt, and returns the trust state.
// rg_open_accessibility_settings opens the Accessibility pane of System Settings and
// returns 1 when NSWorkspace accepts the URL. rg_pump_events runs the application
// event loop for up to timeout_ms, so the status menu's clicks are queued while the
// onboarding waits. No hotkey or tap is registered at that point.
int rg_accessibility_trusted(void) {
    return AXIsProcessTrusted() ? 1 : 0;
}

int rg_accessibility_prompt(void) {
    @autoreleasepool {
        NSDictionary *options = @{ (__bridge NSString *)kAXTrustedCheckOptionPrompt : @YES };
        return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)options) ? 1 : 0;
    }
}

int rg_open_accessibility_settings(void) {
    @autoreleasepool {
        NSURL *url = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"];
        if (!url) return 0;
        return [[NSWorkspace sharedWorkspace] openURL:url] ? 1 : 0;
    }
}

void rg_pump_events(int timeout_ms) {
    @autoreleasepool {
        rgEnsureApplication();
        NSDate *until = [NSDate dateWithTimeIntervalSinceNow:(NSTimeInterval)timeout_ms / 1000.0];
        NSEvent *ev = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:until inMode:NSDefaultRunLoopMode dequeue:YES];
        if (ev) [NSApp sendEvent:ev];
    }
}

// Mouse-button shortcuts (upstream MouseButtonShortcutMonitor and
// MouseButtonShortcutRouter). An active session tap on the main run loop routes
// other-mouse events through rg_mouse_route, a C copy of the router in
// mouse_button_shortcut.go, which must decide synchronously so it can swallow.
// The Go controller installs the tap only while bindings exist or a swallowed
// press is held. The tap, the bindings and the queue are all touched from the main
// thread, so they need no lock. A bind bumps the generation, and a queued press
// from an older generation is dropped when it is taken.
#define RG_MOUSE_CAP 32
#define RG_MOUSE_QUEUE 64
#define RG_MOUSE_MASK_COMMAND (1u << 8)
#define RG_MOUSE_MASK_SHIFT (1u << 9)
#define RG_MOUSE_MASK_OPTION (1u << 11)
#define RG_MOUSE_MASK_CONTROL (1u << 12)
typedef struct { RGMousePress press; uint32_t generation; } RGMouseQueued;
static CFMachPortRef mbTap;
static CFRunLoopSourceRef mbSource;
static uint32_t mbHeld;
static RGMouseBinding mbBound[RG_MOUSE_CAP];
static int mbBoundCount;
static uint32_t mbGeneration;
static RGMouseQueued mbQueue[RG_MOUSE_QUEUE];
static int mbQueueHead;
static int mbQueueCount;

int rg_mouse_route(int event, int button, uint32_t mods, const RGMouseBinding *bound, int count, uint32_t *held, int *index) {
    if (index) *index = -1;
    if (!held) return RG_MOUSE_PASS;
    bool inRange = button >= 2 && button <= 31;
    uint32_t bit = inRange ? (1u << button) : 0;
    switch (event) {
    case RG_MOUSE_EVENT_DOWN:
        if (inRange) *held &= ~bit;
        if (!inRange) return RG_MOUSE_PASS;
        for (int i = 0; i < count; i++) {
            if (bound[i].button == button && bound[i].mods == mods) {
                *held |= bit;
                if (index) *index = i;
                return RG_MOUSE_TRIGGER;
            }
        }
        return RG_MOUSE_PASS;
    case RG_MOUSE_EVENT_DRAGGED:
        return inRange && (*held & bit) ? RG_MOUSE_SWALLOW : RG_MOUSE_PASS;
    case RG_MOUSE_EVENT_UP:
        if (inRange && (*held & bit)) {
            *held &= ~bit;
            return RG_MOUSE_SWALLOW;
        }
        return RG_MOUSE_PASS;
    }
    return RG_MOUSE_PASS;
}

// rgMouseCarbonMods maps device flags to the Carbon bit layout of the shortcut
// bindings. Caps lock, Fn and the numeric pad are ignored, as the keyboard path does.
static uint32_t rgMouseCarbonMods(CGEventFlags flags) {
    uint32_t mods = 0;
    if (flags & kCGEventFlagMaskCommand) mods |= RG_MOUSE_MASK_COMMAND;
    if (flags & kCGEventFlagMaskShift) mods |= RG_MOUSE_MASK_SHIFT;
    if (flags & kCGEventFlagMaskAlternate) mods |= RG_MOUSE_MASK_OPTION;
    if (flags & kCGEventFlagMaskControl) mods |= RG_MOUSE_MASK_CONTROL;
    return mods;
}

static CGEventRef onMouseButtonEvent(CGEventTapProxy proxy, CGEventType type, CGEventRef event, void *userData) {
    (void)proxy; (void)userData;
    if (type == kCGEventTapDisabledByTimeout || type == kCGEventTapDisabledByUserInput) {
        // A release may have been lost with the disabled tap, so held buttons are forgotten.
        mbHeld = 0;
        if (mbTap) CGEventTapEnable(mbTap, true);
        return event;
    }
    int kind;
    switch (type) {
    case kCGEventOtherMouseDown: kind = RG_MOUSE_EVENT_DOWN; break;
    case kCGEventOtherMouseDragged: kind = RG_MOUSE_EVENT_DRAGGED; break;
    case kCGEventOtherMouseUp: kind = RG_MOUSE_EVENT_UP; break;
    default: return event;
    }
    int button = (int)CGEventGetIntegerValueField(event, kCGMouseEventButtonNumber);
    uint32_t mods = rgMouseCarbonMods(CGEventGetFlags(event));
    int index = -1;
    int decision = rg_mouse_route(kind, button, mods, mbBound, mbBoundCount, &mbHeld, &index);
    if (decision == RG_MOUSE_TRIGGER && mbQueueCount < RG_MOUSE_QUEUE) {
        RGMouseQueued queued;
        CGPoint location = CGEventGetLocation(event);
        int64_t windowID = CGEventGetIntegerValueField(event, kCGMouseEventWindowUnderMousePointerThatCanHandleThisEvent);
        queued.press.index = index;
        queued.press.x = location.x;
        queued.press.y = location.y;
        queued.press.windowID = windowID > 0 ? (uint32_t)windowID : 0;
        queued.generation = mbGeneration;
        mbQueue[(mbQueueHead + mbQueueCount) % RG_MOUSE_QUEUE] = queued;
        mbQueueCount++;
    }
    return decision == RG_MOUSE_PASS ? event : NULL;
}

int rg_mouse_buttons_start(char *err, int errlen) {
    @autoreleasepool {
        if (mbTap) { seterr(err, errlen, "mouse button shortcut listener is already started"); return -1; }
        CGEventMask mask = CGEventMaskBit(kCGEventOtherMouseDown) | CGEventMaskBit(kCGEventOtherMouseDragged) | CGEventMaskBit(kCGEventOtherMouseUp);
        mbTap = CGEventTapCreate(kCGSessionEventTap, kCGHeadInsertEventTap, kCGEventTapOptionDefault,
                                 mask, onMouseButtonEvent, NULL);
        if (!mbTap) { seterr(err, errlen, "could not create the mouse button event tap; grant Input Monitoring and Accessibility access and retry"); return -1; }
        mbSource = CFMachPortCreateRunLoopSource(kCFAllocatorDefault, mbTap, 0);
        if (!mbSource) {
            CFMachPortInvalidate(mbTap); CFRelease(mbTap); mbTap = NULL;
            seterr(err, errlen, "could not create a run loop source for the mouse event tap");
            return -1;
        }
        CFRunLoopAddSource(CFRunLoopGetMain(), mbSource, kCFRunLoopCommonModes);
        mbHeld = 0;
        mbQueueHead = 0;
        mbQueueCount = 0;
        return 0;
    }
}

void rg_mouse_buttons_stop(void) {
    if (mbSource) {
        CFRunLoopRemoveSource(CFRunLoopGetMain(), mbSource, kCFRunLoopCommonModes);
        CFRelease(mbSource); mbSource = NULL;
    }
    if (mbTap) {
        CFMachPortInvalidate(mbTap);
        CFRelease(mbTap); mbTap = NULL;
    }
    mbHeld = 0;
    mbQueueHead = 0;
    mbQueueCount = 0;
}

int rg_mouse_buttons_bind(const RGMouseBinding *bindings, int count) {
    if (count < 0 || count > RG_MOUSE_CAP || (count > 0 && !bindings)) return -1;
    for (int i = 0; i < count; i++) mbBound[i] = bindings[i];
    mbBoundCount = count;
    mbGeneration++;
    return 0;
}

int rg_mouse_buttons_held(void) {
    return mbHeld != 0 ? 1 : 0;
}

int rg_mouse_buttons_take(RGMousePress *out) {
    while (mbQueueCount > 0) {
        RGMouseQueued queued = mbQueue[mbQueueHead];
        mbQueueHead = (mbQueueHead + 1) % RG_MOUSE_QUEUE;
        mbQueueCount--;
        if (queued.generation != mbGeneration) continue;
        if (out) *out = queued.press;
        return 1;
    }
    return 0;
}

// rg_window_list_open lists the on-screen windows in stacking order, front first, with
// the fields upstream's window info carries. With a non-zero windowID only that window
// is listed.
int rg_window_list_open(uint32_t windowID, RGListedWindow **outWindows, int *outCount, char *err, int errlen) {
    @autoreleasepool {
        if (!outWindows || !outCount) { seterr(err, errlen, "invalid window list request"); return -1; }
        *outWindows = NULL; *outCount = 0;
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
        if (!list) { seterr(err, errlen, "the window list is unavailable"); return -1; }
        CFIndex total = CFArrayGetCount(list);
        RGListedWindow *out = calloc(total > 0 ? total : 1, sizeof(RGListedWindow));
        if (!out) { CFRelease(list); seterr(err, errlen, "could not allocate the window list"); return -1; }
        int count = 0;
        for (CFIndex i = 0; i < total; i++) {
            CFDictionaryRef info = (CFDictionaryRef)CFArrayGetValueAtIndex(list, i);
            CFNumberRef number = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowNumber);
            int64_t listed = 0;
            if (!number || !CFNumberGetValue(number, kCFNumberSInt64Type, &listed)) continue;
            if (windowID != 0 && (uint32_t)listed != windowID) continue;
            CFDictionaryRef boundsRef = (CFDictionaryRef)CFDictionaryGetValue(info, kCGWindowBounds);
            CGRect bounds;
            if (!boundsRef || !CGRectMakeWithDictionaryRepresentation(boundsRef, &bounds)) continue;
            RGListedWindow *record = &out[count];
            record->windowID = (uint32_t)listed;
            record->processID = 0;
            record->level = 0;
            record->alpha = 0;
            record->ownerName[0] = '\0';
            CFNumberRef pid = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowOwnerPID);
            if (pid) { int value = 0; if (CFNumberGetValue(pid, kCFNumberIntType, &value)) record->processID = value; }
            CFNumberRef layer = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowLayer);
            if (layer) { int value = 0; if (CFNumberGetValue(layer, kCFNumberIntType, &value)) record->level = value; }
            CFNumberRef alpha = (CFNumberRef)CFDictionaryGetValue(info, kCGWindowAlpha);
            if (alpha) { double value = 0; if (CFNumberGetValue(alpha, kCFNumberDoubleType, &value)) record->alpha = value; }
            CFStringRef owner = (CFStringRef)CFDictionaryGetValue(info, kCGWindowOwnerName);
            if (owner && CFGetTypeID(owner) == CFStringGetTypeID()) rgCopyUTF8Prefix(owner, record->ownerName, (int)sizeof record->ownerName);
            record->bounds = (RGRect){bounds.origin.x, bounds.origin.y, bounds.size.width, bounds.size.height};
            count++;
        }
        CFRelease(list);
        *outWindows = out; *outCount = count;
        return 0;
    }
}

void rg_window_list_free(RGListedWindow *windows) { free(windows); }

// rg_ax_window_at_point resolves the window under (x, y) through the Accessibility
// element at the point, as the title bar hit test does, but it returns the window
// itself. It never activates the application.
int rg_ax_window_at_point(double x, double y, void **handle, uint32_t *windowID, int *processID, RGRect *frame, char *err, int errlen) {
    @autoreleasepool {
        if (!handle || !windowID || !processID || !frame) { seterr(err, errlen, "invalid window lookup output"); return -1; }
        *handle = NULL; *windowID = 0; *processID = 0; memset(frame, 0, sizeof(*frame));
        AXUIElementRef system = AXUIElementCreateSystemWide();
        AXUIElementSetMessagingTimeout(system, 0.1f);
        AXUIElementRef hit = NULL;
        AXError copied = AXUIElementCopyElementAtPosition(system, (float)x, (float)y, &hit);
        CFRelease(system);
        if (copied != kAXErrorSuccess || !hit) {
            if (hit) CFRelease(hit);
            seterr(err, errlen, "no accessibility element under the pointer");
            return -1;
        }
        AXUIElementRef leaf = deepestElementAt(hit, CGPointMake(x, y));
        CFRelease(hit);
        pid_t pid = 0;
        if (AXUIElementGetPid(leaf, &pid) != kAXErrorSuccess || pid <= 0) {
            CFRelease(leaf);
            seterr(err, errlen, "pointer element has no owning process");
            return -1;
        }
        AXUIElementRef win = windowElementFor(leaf);
        CFRelease(leaf);
        if (!win) { seterr(err, errlen, "no window under the pointer"); return -1; }
        NSRect windowFrame;
        if (!hitRect(win, &windowFrame)) { CFRelease(win); seterr(err, errlen, "window frame under the pointer is not readable"); return -1; }
        CGWindowID id = 0;
        *windowID = _AXUIElementGetWindow(win, &id) == kAXErrorSuccess ? (uint32_t)id : 0;
        *frame = rgRectFromNS(windowFrame);
        *processID = (int)pid;
        *handle = (void *)win; // Retained by windowElementFor; released by rg_focused_close.
        return 0;
    }
}

int rg_pid_windows_open(int processID, RGPidWindow **outWindows, int *outCount, char *err, int errlen) {
    @autoreleasepool {
        if (!outWindows || !outCount || processID <= 0) { seterr(err, errlen, "invalid application window request"); return -1; }
        *outWindows = NULL; *outCount = 0;
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)processID);
        if (!app) { seterr(err, errlen, "could not open the application's Accessibility object"); return -1; }
        AXUIElementSetMessagingTimeout(app, 0.1f);
        CFTypeRef raw = NULL;
        if (!readValue(app, kAXWindowsAttribute, &raw) || CFGetTypeID(raw) != CFArrayGetTypeID()) {
            if (raw) CFRelease(raw);
            CFRelease(app);
            seterr(err, errlen, "the application's window list is unavailable");
            return -1;
        }
        CFArrayRef elements = (CFArrayRef)raw;
        CFIndex total = CFArrayGetCount(elements);
        RGPidWindow *out = calloc(total > 0 ? total : 1, sizeof(RGPidWindow));
        if (!out) { CFRelease(elements); CFRelease(app); seterr(err, errlen, "could not allocate the application's window records"); return -1; }
        int count = 0;
        for (CFIndex i = 0; i < total; i++) {
            AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
            if (!window || CFGetTypeID(window) != AXUIElementGetTypeID()) continue;
            CFTypeRef role = NULL;
            bool isWindow = readValue(window, kAXRoleAttribute, &role) && CFEqual(role, kAXWindowRole);
            if (role) CFRelease(role);
            if (!isWindow) continue;
            NSRect frame = NSZeroRect;
            readRect(window, &frame); // An unreadable frame stays empty; the identifier still matches.
            CGWindowID id = 0;
            RGPidWindow *record = &out[count];
            record->handle = (void *)CFRetain(window);
            record->windowID = _AXUIElementGetWindow(window, &id) == kAXErrorSuccess ? (uint32_t)id : 0;
            record->frame = rgRectFromNS(frame);
            count++;
        }
        CFRelease(elements); CFRelease(app);
        *outWindows = out; *outCount = count;
        return 0;
    }
}

void rg_pid_windows_free(RGPidWindow *windows) { free(windows); }

int rg_frontmost_pid(int *processID) {
    @autoreleasepool {
        if (!processID) return -1;
        *processID = 0;
        AXUIElementRef system = AXUIElementCreateSystemWide();
        AXUIElementSetMessagingTimeout(system, 0.1f);
        CFTypeRef app = NULL;
        bool found = readValue(system, kAXFocusedApplicationAttribute, &app);
        CFRelease(system);
        if (!found) return -1;
        if (CFGetTypeID(app) != AXUIElementGetTypeID()) { CFRelease(app); return -1; }
        pid_t pid = 0;
        AXError e = AXUIElementGetPid((AXUIElementRef)app, &pid);
        CFRelease(app);
        if (e != kAXErrorSuccess || pid <= 0) return -1;
        *processID = (int)pid;
        return 0;
    }
}

int rg_pid_bundle_id(int processID, char *bundleID, int bundleIDLen, bool *available) {
    @autoreleasepool {
        if (!bundleID || bundleIDLen < 1 || !available) return -1;
        bundleID[0] = '\0';
        *available = false;
        NSRunningApplication *app = processID > 0 ? [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)processID] : nil;
        NSString *identifier = app.bundleIdentifier;
        if (identifier) {
            const char *utf8 = identifier.UTF8String;
            size_t needed = [identifier lengthOfBytesUsingEncoding:NSUTF8StringEncoding];
            if (utf8 && needed > 0 && needed < (size_t)bundleIDLen && strlen(utf8) == needed) {
                memcpy(bundleID, utf8, needed + 1);
                *available = true;
            }
        }
        return 0;
    }
}

void rg_beep(void) {
    @autoreleasepool { NSBeep(); }
}

// RGSizeWarningPanel is upstream WindowSizeWarning, a non-activating panel that never
// becomes key or main, so the notice never takes the keyboard from the window it reports.
@interface RGSizeWarningPanel : NSPanel
@end

@implementation RGSizeWarningPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

// sizeWarningPanel is created on the first show and kept for the process.
static RGSizeWarningPanel *sizeWarningPanel = nil;
// sizeWarningTitle is the notice's text, set on each show in the display language.
static NSTextField *sizeWarningTitle = nil;
// sizeWarningGeneration counts the shows and hides, so the dismissal of an older show
// does nothing once a newer show or a hide has happened, as upstream cancels it.
static unsigned long sizeWarningGeneration = 0;
// sizeWarningDuration is the auto-hide delay in seconds, upstream's show default.
static const double sizeWarningDuration = 3.0;
// sizeWarningInset is the gap between the notice and the bottom of the visible frame,
// and the width the notice leaves free across the visible frame, upstream's 32 points.
static const CGFloat sizeWarningInset = 32;
static const CGFloat sizeWarningHeight = 48;

static void sizeWarningCreate(void) {
    if (sizeWarningPanel) { return; }
    rgEnsureApplication();
    RGSizeWarningPanel *panel = [[RGSizeWarningPanel alloc] initWithContentRect:NSZeroRect
                                                                      styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                                                                        backing:NSBackingStoreBuffered
                                                                          defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.level = NSFloatingWindowLevel;
    panel.hasShadow = YES;
    panel.releasedWhenClosed = NO;
    panel.hidesOnDeactivate = NO;
    panel.ignoresMouseEvents = YES;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorIgnoresCycle;

    NSVisualEffectView *container = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    container.material = NSVisualEffectMaterialHUDWindow;
    container.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    container.state = NSVisualEffectStateActive;
    container.wantsLayer = YES;
    container.layer.cornerRadius = 14;
    container.layer.masksToBounds = YES;

    NSImage *icon = nil;
    if (@available(macOS 11.0, *)) {
        NSImageSymbolConfiguration *config = [NSImageSymbolConfiguration configurationWithPointSize:24 weight:NSFontWeightRegular];
        icon = [[NSImage imageWithSystemSymbolName:@"arrow.down.forward.and.arrow.up.backward.rectangle" accessibilityDescription:nil] imageWithSymbolConfiguration:config];
    }
    NSImageView *imageView = [NSImageView imageViewWithImage:(icon ? icon : [[[NSImage alloc] init] autorelease])];
    imageView.contentTintColor = [NSColor labelColor];
    [imageView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];

    NSTextField *title = [NSTextField labelWithString:@""];
    title.font = [NSFont systemFontOfSize:14 weight:NSFontWeightMedium];
    title.textColor = [NSColor labelColor];
    sizeWarningTitle = title;

    NSStackView *stack = [NSStackView stackViewWithViews:@[imageView, title]];
    stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    stack.alignment = NSLayoutAttributeCenterY;
    stack.spacing = 10;
    stack.edgeInsets = NSEdgeInsetsMake(12, 16, 12, 16);
    stack.translatesAutoresizingMaskIntoConstraints = NO;

    [container addSubview:stack];
    [NSLayoutConstraint activateConstraints:@[
        [stack.leadingAnchor constraintEqualToAnchor:container.leadingAnchor],
        [stack.trailingAnchor constraintEqualToAnchor:container.trailingAnchor],
        [stack.topAnchor constraintEqualToAnchor:container.topAnchor],
        [stack.bottomAnchor constraintEqualToAnchor:container.bottomAnchor],
        [container.heightAnchor constraintEqualToConstant:sizeWarningHeight],
    ]];
    panel.contentView = container;
    [container release];
    sizeWarningPanel = panel;
}

void rg_size_warning_show(RGRect visible, const char *text) {
    @autoreleasepool {
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count || !(visible.w > 0) || !(visible.h > 0)) { rg_size_warning_hide(); return; }
        sizeWarningCreate();
        sizeWarningTitle.stringValue = rgText(text);
        CGFloat top = NSMaxY(screens[0].frame);
        RGRect vr = convert(NSMakeRect(visible.x, visible.y, visible.w, visible.h), top);
        NSRect area = NSMakeRect(vr.x, vr.y, vr.w, vr.h);

        // A show cancels the dismissal of an earlier show.
        sizeWarningGeneration++;
        CGFloat fitting = sizeWarningPanel.contentView.fittingSize.width;
        CGFloat width = MIN(fitting, area.size.width - sizeWarningInset);
        NSRect frame = NSMakeRect(NSMidX(area) - width / 2,
                                  MIN(NSMinY(area) + sizeWarningInset, NSMaxY(area) - sizeWarningHeight),
                                  width,
                                  sizeWarningHeight);
        [sizeWarningPanel setFrame:frame display:YES];
        [sizeWarningPanel orderFrontRegardless];

        unsigned long generation = sizeWarningGeneration;
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(sizeWarningDuration * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
            if (generation == sizeWarningGeneration) { rg_size_warning_hide(); }
        });
    }
}

void rg_size_warning_hide(void) {
    @autoreleasepool {
        sizeWarningGeneration++;
        if (sizeWarningPanel) { [sizeWarningPanel orderOut:nil]; }
    }
}

// Panel probes are test hooks for the opt-in RECTANGLEGO_NATIVE_PANELS check. They read
// this process's own panels and window list and change nothing.
int rg_panel_probe(int kind, RGPanelProbe *out) {
    @autoreleasepool {
        if (!out) { return 0; }
        memset(out, 0, sizeof(*out));
        NSPanel *panel = nil;
        CALayer *layer = nil;
        switch (kind) {
        case RG_PANEL_FOOTPRINT: panel = footprintPanel; layer = footprintRoot.layer; break;
        case RG_PANEL_SIZE_WARNING: panel = sizeWarningPanel; layer = sizeWarningPanel.contentView.layer; break;
        case RG_PANEL_STACK_BADGE: panel = stackBadgePanel; layer = stackBadgeContent.layer; break;
        default: return 0;
        }
        out->appActive = NSApp && NSApp.isActive;
        if (!panel) { return 0; }
        out->windowNumber = (uint32_t)panel.windowNumber;
        out->visible = panel.isVisible;
        out->key = panel.isKeyWindow;
        out->main = panel.isMainWindow;
        out->canBecomeKey = panel.canBecomeKeyWindow;
        out->ignoresMouse = panel.ignoresMouseEvents;
        out->nonactivating = (panel.styleMask & NSWindowStyleMaskNonactivatingPanel) != 0;
        out->level = (int)panel.level;
        out->windowAlpha = panel.alphaValue;
        CALayer *shown = layer.presentationLayer ?: layer;
        out->contentOpacity = shown ? shown.opacity : 1;
        NSAppearanceName name = [panel.contentView.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
        out->dark = [name isEqualToString:NSAppearanceNameDarkAqua];
        out->appearanceSet = panel.appearance != nil;
        if (kind == RG_PANEL_FOOTPRINT) {
            out->blurShown = !footprintEffect.hidden && !footprintShadowView.hidden;
            out->blurMaterial = (int)footprintEffect.material;
            CGColorRef fill = footprintDecoration.fillColor;
            if (fill) {
                NSColor *color = [[NSColor colorWithCGColor:fill] colorUsingColorSpace:[NSColorSpace deviceRGBColorSpace]];
                out->fill = (RGFootprintColor){color.redComponent, color.greenComponent, color.blueComponent, color.alphaComponent};
            }
            out->borderWidth = footprintDecoration.lineWidth;
            out->rows = 0;
        } else if (kind == RG_PANEL_STACK_BADGE) {
            out->rows = (int)stackBadgeRowViews.count;
        }
        return 1;
    }
}

int rg_own_windows(RGOwnWindow *out, int capacity) {
    @autoreleasepool {
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID);
        if (!list) { return 0; }
        int pid = getpid(), count = 0;
        for (NSDictionary *info in (NSArray *)list) {
            if ([info[(NSString *)kCGWindowOwnerPID] intValue] != pid) { continue; }
            if (count < capacity && out) {
                CGRect bounds = CGRectZero;
                CGRectMakeWithDictionaryRepresentation((CFDictionaryRef)info[(NSString *)kCGWindowBounds], &bounds);
                out[count] = (RGOwnWindow){
                    .windowNumber = [info[(NSString *)kCGWindowNumber] unsignedIntValue],
                    .layer = [info[(NSString *)kCGWindowLayer] intValue],
                    .alpha = [info[(NSString *)kCGWindowAlpha] doubleValue],
                    .onscreen = [info[(NSString *)kCGWindowIsOnscreen] boolValue],
                    .bounds = {bounds.origin.x, bounds.origin.y, bounds.size.width, bounds.size.height},
                };
            }
            count++;
        }
        CFRelease(list);
        return count;
    }
}

int rg_test_memory(uint64_t *resident, uint64_t *footprint) {
    task_vm_info_data_t info;
    mach_msg_type_number_t count = TASK_VM_INFO_COUNT;
    if (task_info(mach_task_self(), TASK_VM_INFO, (task_info_t)&info, &count) != KERN_SUCCESS) { return -1; }
    if (resident) { *resident = info.resident_size; }
    if (footprint) { *footprint = info.phys_footprint; }
    return 0;
}

void rg_test_spin(double seconds) {
    @autoreleasepool {
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, seconds, false);
    }
}

// Welcome window (upstream WelcomeView). A titled, closable window with its title
// hidden and its titlebar transparent, 380 points wide: the heading, the subtitle, the
// Recommended and Spectacle buttons (200 by 38 points, Recommended with the menu bar
// symbol and as the default button, so Return chooses it), and the two captions.
// rg_welcome_run runs it modally and returns 1 for Recommended, 2 for Spectacle, and 0
// when the window is closed, which upstream treats as Recommended. The window is never
// activated by the listener beyond this modal, and it is released before returning.
#define RG_WELCOME_RECOMMENDED 1
#define RG_WELCOME_SPECTACLE 2

@interface RGWelcomeTarget : NSObject <NSWindowDelegate>
- (void)recommended:(id)sender;
- (void)spectacle:(id)sender;
@end

@implementation RGWelcomeTarget
- (void)recommended:(id)sender { [NSApp stopModalWithCode:RG_WELCOME_RECOMMENDED]; }
- (void)spectacle:(id)sender { [NSApp stopModalWithCode:RG_WELCOME_SPECTACLE]; }
- (void)windowWillClose:(NSNotification *)notification {
    if ([NSApp modalWindow] == notification.object) { [NSApp stopModalWithCode:0]; }
}
@end

static NSTextField *rgWelcomeText(NSString *text, NSFont *font, CGFloat width) {
    NSTextField *label = [NSTextField wrappingLabelWithString:text];
    label.font = font;
    label.textColor = [NSColor secondaryLabelColor];
    label.alignment = NSTextAlignmentCenter;
    label.preferredMaxLayoutWidth = width;
    [label.widthAnchor constraintEqualToConstant:width].active = YES;
    return label;
}

static NSButton *rgWelcomeButton(NSString *title, id target, SEL action, BOOL prominent) {
    NSButton *button = [NSButton buttonWithTitle:title target:target action:action];
    button.controlSize = NSControlSizeLarge;
    button.bezelStyle = NSBezelStyleRounded;
    button.translatesAutoresizingMaskIntoConstraints = NO;
    [button.widthAnchor constraintEqualToConstant:200].active = YES;
    [button.heightAnchor constraintEqualToConstant:38].active = YES;
    if (prominent) {
        button.keyEquivalent = @"\r";
        button.bezelColor = [NSColor controlAccentColor];
    }
    return button;
}

// Test-only state for rg_welcome_test_arm; see native_darwin.h.
static int rgWelcomeTestPress = -1;
static double rgWelcomeTestDelay = 0;
static RGWelcomeProbe rgWelcomeTestResult;

void rg_welcome_test_arm(int press, double delay) {
    rgWelcomeTestPress = press;
    rgWelcomeTestDelay = delay;
    memset(&rgWelcomeTestResult, 0, sizeof rgWelcomeTestResult);
}

int rg_welcome_test_probe(RGWelcomeProbe *out) {
    if (!out) { return 0; }
    *out = rgWelcomeTestResult;
    return rgWelcomeTestResult.recorded ? 1 : 0;
}

static void rgWelcomeTestRecord(NSWindow *window, NSButton *recommendedButton, NSButton *spectacleButton, NSString *heading) {
    RGWelcomeProbe *p = &rgWelcomeTestResult;
    p->recorded = true;
    p->modal = [NSApp modalWindow] == window;
    p->key = window.isKeyWindow;
    p->appActive = NSApp.isActive;
    p->titled = (window.styleMask & NSWindowStyleMaskTitled) != 0;
    p->closable = (window.styleMask & NSWindowStyleMaskClosable) != 0;
    p->titleHidden = window.titleVisibility == NSWindowTitleHidden;
    p->transparentTitlebar = window.titlebarAppearsTransparent;
    p->windowNumber = (uint32_t)window.windowNumber;
    p->listed = rgWindowListEntry(p->windowNumber, &p->bounds, &p->layer, &p->onscreen);
    NSScreen *main = [NSScreen mainScreen];
    if (main) { p->screenFrame = rgTopLeftRect(main.frame); }
    p->recommendedHasImage = recommendedButton.image != nil;
    p->recommendedDefault = [recommendedButton.keyEquivalent isEqualToString:@"\r"];
    p->spectacleDefault = [spectacleButton.keyEquivalent isEqualToString:@"\r"];
    int buttons = 0;
    NSMutableArray<NSView *> *pending = [NSMutableArray arrayWithObject:window.contentView];
    while (pending.count > 0) {
        NSView *view = pending.lastObject;
        [pending removeLastObject];
        if ([view isKindOfClass:[NSButton class]]) { buttons++; }
        [pending addObjectsFromArray:view.subviews];
    }
    p->buttonCount = buttons;
    snprintf(p->heading, sizeof p->heading, "%s", heading.UTF8String ?: "");
    snprintf(p->recommended, sizeof p->recommended, "%s", recommendedButton.title.UTF8String ?: "");
    snprintf(p->spectacle, sizeof p->spectacle, "%s", spectacleButton.title.UTF8String ?: "");
}

static void rgWelcomeTestPressNow(int press, NSWindow *window, NSButton *recommendedButton, NSButton *spectacleButton) {
    switch (press) {
    case 1: [recommendedButton performClick:nil]; break;
    case 2: [spectacleButton performClick:nil]; break;
    case 3: {
        NSEvent *key = [NSEvent keyEventWithType:NSEventTypeKeyDown location:NSZeroPoint modifierFlags:0
                                       timestamp:[[NSProcessInfo processInfo] systemUptime] windowNumber:window.windowNumber
                                         context:nil characters:@"\r" charactersIgnoringModifiers:@"\r" isARepeat:NO keyCode:36];
        if (![window performKeyEquivalent:key]) { [NSApp stopModalWithCode:-1]; }
        break;
    }
    default: [window performClose:nil]; break;
    }
}

int rg_welcome_run(const char *heading, const char *subtitle, const char *recommended, const char *spectacle, const char *conflict, const char *cycles) {
    @autoreleasepool {
        rgEnsureApplication();
        RGWelcomeTarget *target = [[RGWelcomeTarget alloc] init];

        NSImage *icon = nil;
        if (@available(macOS 11.0, *)) {
            icon = [NSImage imageWithSystemSymbolName:@"rectangle.split.2x1" accessibilityDescription:nil];
            icon.template = YES;
        }
        NSButton *recommendedButton = rgWelcomeButton(rgText(recommended), target, @selector(recommended:), YES);
        if (icon) {
            recommendedButton.image = icon;
            recommendedButton.imagePosition = NSImageLeading;
        }
        NSButton *spectacleButton = rgWelcomeButton(rgText(spectacle), target, @selector(spectacle:), NO);

        NSTextField *headingLabel = [NSTextField labelWithString:rgText(heading)];
        headingLabel.font = [NSFont systemFontOfSize:26 weight:NSFontWeightBold];
        headingLabel.alignment = NSTextAlignmentCenter;
        NSTextField *subtitleLabel = rgWelcomeText(rgText(subtitle), [NSFont systemFontOfSize:13], 332);
        NSTextField *conflictLabel = rgWelcomeText(rgText(conflict), [NSFont systemFontOfSize:10], 332);
        NSTextField *cyclesLabel = rgWelcomeText(rgText(cycles), [NSFont systemFontOfSize:10], 332);

        NSStackView *buttons = [NSStackView stackViewWithViews:@[recommendedButton, spectacleButton]];
        buttons.orientation = NSUserInterfaceLayoutOrientationVertical;
        buttons.alignment = NSLayoutAttributeCenterX;
        buttons.spacing = 10;
        buttons.edgeInsets = NSEdgeInsetsMake(8, 0, 8, 0);

        NSStackView *captions = [NSStackView stackViewWithViews:@[conflictLabel, cyclesLabel]];
        captions.orientation = NSUserInterfaceLayoutOrientationVertical;
        captions.alignment = NSLayoutAttributeCenterX;
        captions.spacing = 8;

        NSStackView *root = [NSStackView stackViewWithViews:@[headingLabel, subtitleLabel, buttons, captions]];
        root.orientation = NSUserInterfaceLayoutOrientationVertical;
        root.alignment = NSLayoutAttributeCenterX;
        root.spacing = 16;
        root.edgeInsets = NSEdgeInsetsMake(24, 24, 24, 24);
        NSSize fit = root.fittingSize;
        root.frame = NSMakeRect(0, 0, 380, fit.height);

        NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 380, fit.height)
                                                       styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable)
                                                         backing:NSBackingStoreBuffered
                                                           defer:NO];
        window.releasedWhenClosed = NO;
        window.titleVisibility = NSWindowTitleHidden;
        window.titlebarAppearsTransparent = YES;
        window.delegate = target;
        window.contentView = root;
        [window center];

        [NSApp activateIgnoringOtherApps:YES];
        [window makeKeyAndOrderFront:nil];
        NSTimer *testTimer = nil;
        if (rgWelcomeTestPress >= 0) {
            int press = rgWelcomeTestPress;
            rgWelcomeTestPress = -1;
            NSString *headingText = headingLabel.stringValue;
            testTimer = [NSTimer timerWithTimeInterval:rgWelcomeTestDelay repeats:NO block:^(NSTimer *timer) {
                rgWelcomeTestRecord(window, recommendedButton, spectacleButton, headingText);
                rgWelcomeTestPressNow(press, window, recommendedButton, spectacleButton);
            }];
            [[NSRunLoop currentRunLoop] addTimer:testTimer forMode:NSModalPanelRunLoopMode];
        }
        NSInteger response = [NSApp runModalForWindow:window];
        [testTimer invalidate];
        window.delegate = nil;
        [window orderOut:nil];
        [window release];
        [target release];

        if (response == RG_WELCOME_RECOMMENDED) { return 1; }
        if (response == RG_WELCOME_SPECTACLE) { return 2; }
        return 0;
    }
}

// rg_preferred_languages writes the user's preferred languages, one per line in
// NSLocale's order, and returns 1, or 0 when out cannot hold them.
int rg_preferred_languages(char *out, int outLen) {
    @autoreleasepool {
        if (!out || outLen < 1) { return 0; }
        NSString *joined = [[NSLocale preferredLanguages] componentsJoinedByString:@"\n"];
        const char *utf8 = joined.UTF8String;
        if (!utf8) { out[0] = 0; return 0; }
        snprintf(out, outLen, "%s", utf8);
        return 1;
    }
}

// Stage Manager. The reads follow upstream StageUtil: preferences are read through
// CFPreferencesCopyValue for the current user and any host, which is what
// UserDefaults(suiteName:) reads, and nothing is written.
static bool rgStageBool(CFStringRef key, CFStringRef domain, bool *value) {
    CFPropertyListRef raw = CFPreferencesCopyValue(key, domain, kCFPreferencesCurrentUser, kCFPreferencesAnyHost);
    bool found = raw && CFGetTypeID(raw) == CFBooleanGetTypeID();
    if (found) *value = CFBooleanGetValue((CFBooleanRef)raw);
    if (raw) CFRelease(raw);
    return found;
}

int rg_stage_state(bool *enabled, bool *stripShow, int *orientation, bool *rtl) {
    @autoreleasepool {
        if (!enabled || !stripShow || !orientation || !rtl) return -1;
        *enabled = false; *stripShow = false; *orientation = 0; *rtl = false;
        if (@available(macOS 13.0, *)) {
            bool globallyEnabled = false;
            if (rgStageBool(CFSTR("GloballyEnabled"), CFSTR("com.apple.WindowManager"), &globallyEnabled)) *enabled = globallyEnabled;
            bool autoHide = false;
            if (rgStageBool(CFSTR("AutoHide"), CFSTR("com.apple.WindowManager"), &autoHide)) *stripShow = !autoHide;
        }
        CFPropertyListRef orientationValue = CFPreferencesCopyValue(CFSTR("orientation"), CFSTR("com.apple.dock"), kCFPreferencesCurrentUser, kCFPreferencesAnyHost);
        if (orientationValue && CFGetTypeID(orientationValue) == CFStringGetTypeID()) {
            if (CFStringCompare((CFStringRef)orientationValue, CFSTR("left"), 0) == kCFCompareEqualTo) *orientation = 1;
            else if (CFStringCompare((CFStringRef)orientationValue, CFSTR("right"), 0) == kCFCompareEqualTo) *orientation = 2;
        }
        if (orientationValue) CFRelease(orientationValue);
        NSString *language = [NSLocale currentLocale].languageCode;
        *rtl = language && [NSLocale characterDirectionForLanguage:language] == NSLocaleLanguageDirectionRightToLeft;
        return 0;
    }
}

static bool rgStageInside(NSRect frame, const RGRect *display) {
    if (!display) return true;
    return frame.origin.x >= display->x && frame.origin.y >= display->y &&
        NSMaxX(frame) <= display->x + display->w && NSMaxY(frame) <= display->y + display->h;
}

int rg_stage_groups(const RGRect *display, uint32_t *ids, int idCap, int *sizes, int groupCap, int *idCount) {
    @autoreleasepool {
        if (!ids || !sizes || !idCount || idCap < 0 || groupCap < 0) return -1;
        *idCount = 0;
        int pid = 0;
        if (rg_running_app_pid("com.apple.WindowManager", &pid) != 1) return 0;
        AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
        if (!app) return -1;
        AXUIElementSetMessagingTimeout(app, 0.1f);
        CFTypeRef rawChildren = NULL;
        int groups = 0, written = 0;
        if (readValue(app, kAXChildrenAttribute, &rawChildren) && CFGetTypeID(rawChildren) == CFArrayGetTypeID()) {
            CFArrayRef children = (CFArrayRef)rawChildren;
            for (CFIndex i = 0; i < CFArrayGetCount(children); i++) {
                AXUIElementRef strip = (AXUIElementRef)CFArrayGetValueAtIndex(children, i);
                CFTypeRef role = NULL;
                bool isGroup = strip && readValue(strip, kAXRoleAttribute, &role) && CFEqual(role, kAXGroupRole);
                if (role) CFRelease(role);
                NSRect frame = NSZeroRect;
                if (!isGroup || !readRect(strip, &frame) || !rgStageInside(frame, display)) continue;
                CFTypeRef rawLists = NULL;
                if (!readValue(strip, kAXChildrenAttribute, &rawLists) || CFGetTypeID(rawLists) != CFArrayGetTypeID()) {
                    if (rawLists) CFRelease(rawLists);
                    continue;
                }
                CFArrayRef lists = (CFArrayRef)rawLists;
                for (CFIndex j = 0; j < CFArrayGetCount(lists); j++) {
                    AXUIElementRef list = (AXUIElementRef)CFArrayGetValueAtIndex(lists, j);
                    CFTypeRef listRole = NULL;
                    bool isList = list && readValue(list, kAXRoleAttribute, &listRole) && CFEqual(listRole, kAXListRole);
                    if (listRole) CFRelease(listRole);
                    if (!isList) continue;
                    CFTypeRef rawButtons = NULL;
                    if (!readValue(list, kAXChildrenAttribute, &rawButtons) || CFGetTypeID(rawButtons) != CFArrayGetTypeID()) {
                        if (rawButtons) CFRelease(rawButtons);
                        continue;
                    }
                    CFArrayRef buttons = (CFArrayRef)rawButtons;
                    for (CFIndex k = 0; k < CFArrayGetCount(buttons); k++) {
                        AXUIElementRef button = (AXUIElementRef)CFArrayGetValueAtIndex(buttons, k);
                        CFTypeRef rawIDs = NULL;
                        if (!button || !readValue(button, CFSTR("AXWindowsIDs"), &rawIDs) || CFGetTypeID(rawIDs) != CFArrayGetTypeID()) {
                            if (rawIDs) CFRelease(rawIDs);
                            continue;
                        }
                        CFArrayRef windowIDs = (CFArrayRef)rawIDs;
                        int size = 0;
                        for (CFIndex m = 0; m < CFArrayGetCount(windowIDs); m++) {
                            CFNumberRef number = (CFNumberRef)CFArrayGetValueAtIndex(windowIDs, m);
                            int64_t value = 0;
                            if (!number || CFGetTypeID(number) != CFNumberGetTypeID() || !CFNumberGetValue(number, kCFNumberSInt64Type, &value)) continue;
                            if (written < idCap) ids[written] = (uint32_t)value;
                            written++; size++;
                        }
                        if (groups < groupCap) sizes[groups] = size;
                        groups++;
                        CFRelease(rawIDs);
                    }
                    CFRelease(rawButtons);
                }
                CFRelease(rawLists);
            }
            CFRelease(rawChildren);
        }
        CFRelease(app);
        *idCount = written < idCap ? written : idCap;
        return groups;
    }
}

// URL events (upstream issue #18). The app receives rectangle:// and
// rectanglego:// URLs as kAEGetURL Apple events, which AppKit dispatches while
// the listener pumps NSApp in rg_hotkeys_next. The handler queues each URL with
// the frontmost application at receipt. Upstream's application(_:open:) decides
// the confirmation from that application, and reactivates the application that
// was frontmost before this one when this one was frontmost at receipt. The
// queue is drained on the main thread by rg_url_take and is guarded by a mutex,
// as the snap ring is.
#define RG_URL_RING 16
#define RG_URL_CAP 4096
#define RG_URL_BUNDLE_CAP 512
typedef struct {
    char url[RG_URL_CAP];
    char bundle[RG_URL_BUNDLE_CAP];
    bool bundleAvailable;
    bool selfTriggered;
} RGURLEvent;
static RGURLEvent urlRing[RG_URL_RING];
static int urlHead;
static int urlCount;
static pthread_mutex_t urlMutex = PTHREAD_MUTEX_INITIALIZER;
// urlPreviousPID is the process that was frontmost before the latest activation
// of another application, or 0 when none has been seen.
static pid_t urlPreviousPID;

@interface RGURLHandler : NSObject
@end

@implementation RGURLHandler
- (void)handleURLEvent:(NSAppleEventDescriptor *)event withReplyEvent:(NSAppleEventDescriptor *)reply {
    (void)reply;
    NSString *urlString = [[event paramDescriptorForKeyword:keyDirectObject] stringValue];
    NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
    bool selfTriggered = front != nil && front.processIdentifier == getpid();
    if (selfTriggered && urlPreviousPID > 0) {
        NSRunningApplication *previous = [NSRunningApplication runningApplicationWithProcessIdentifier:urlPreviousPID];
        [previous activateWithOptions:0];
    }
    RGURLEvent ev;
    memset(&ev, 0, sizeof(ev));
    // A URL with an embedded NUL is recorded as empty, which the parser rejects.
    const char *utf8 = urlString.UTF8String;
    if (utf8 && [urlString lengthOfBytesUsingEncoding:NSUTF8StringEncoding] == strlen(utf8)) {
        snprintf(ev.url, sizeof(ev.url), "%s", utf8);
    }
    NSString *bundleID = front.bundleIdentifier;
    if (bundleID.UTF8String && strlen(bundleID.UTF8String) < sizeof(ev.bundle)) {
        snprintf(ev.bundle, sizeof(ev.bundle), "%s", bundleID.UTF8String);
        ev.bundleAvailable = true;
    }
    ev.selfTriggered = selfTriggered;
    pthread_mutex_lock(&urlMutex);
    if (urlCount < RG_URL_RING) {
        urlRing[(urlHead + urlCount) % RG_URL_RING] = ev;
        urlCount++;
    }
    pthread_mutex_unlock(&urlMutex);
}

- (void)applicationActivated:(NSNotification *)notification {
    NSRunningApplication *app = notification.userInfo[NSWorkspaceApplicationKey];
    if (app && app.processIdentifier != getpid()) {
        urlPreviousPID = app.processIdentifier;
    }
}
@end

static RGURLHandler *urlHandler;

void rg_url_events_start(void) {
    @autoreleasepool {
        if (urlHandler) { return; }
        rgEnsureApplication();
        urlHandler = [[RGURLHandler alloc] init];
        [[NSAppleEventManager sharedAppleEventManager] setEventHandler:urlHandler
                                                           andSelector:@selector(handleURLEvent:withReplyEvent:)
                                                         forEventClass:kInternetEventClass
                                                            andEventID:kAEGetURL];
        [[[NSWorkspace sharedWorkspace] notificationCenter] addObserver:urlHandler
                                                               selector:@selector(applicationActivated:)
                                                                   name:NSWorkspaceDidActivateApplicationNotification
                                                                 object:nil];
        NSRunningApplication *front = [[NSWorkspace sharedWorkspace] frontmostApplication];
        if (front && front.processIdentifier != getpid()) {
            urlPreviousPID = front.processIdentifier;
        }
    }
}

int rg_url_take(char *url, int urlLen, char *bundle, int bundleLen, bool *bundleAvailable, bool *selfTriggered) {
    if (!url || urlLen <= 0 || !bundle || bundleLen <= 0 || !bundleAvailable || !selfTriggered) return 0;
    pthread_mutex_lock(&urlMutex);
    if (urlCount == 0) {
        pthread_mutex_unlock(&urlMutex);
        return 0;
    }
    RGURLEvent ev = urlRing[urlHead];
    urlHead = (urlHead + 1) % RG_URL_RING;
    urlCount--;
    pthread_mutex_unlock(&urlMutex);
    bool truncated = strlen(ev.url) >= (size_t)urlLen;
    snprintf(url, urlLen, "%s", ev.url);
    snprintf(bundle, bundleLen, "%s", ev.bundleAvailable ? ev.bundle : "");
    *bundleAvailable = ev.bundleAvailable;
    *selfTriggered = ev.selfTriggered;
    return truncated ? 2 : 1;
}

int rg_confirm_url_task(const char *title, const char *message, const char *allow, const char *cancel) {
    @autoreleasepool {
        rgEnsureApplication();
        NSAlert *alert = [[[NSAlert alloc] init] autorelease];
        alert.alertStyle = NSAlertStyleWarning;
        alert.messageText = rgText(title);
        alert.informativeText = rgText(message);
        [alert addButtonWithTitle:rgText(allow)];
        [alert addButtonWithTitle:rgText(cancel)];
        [NSApp activateIgnoringOtherApps:YES];
        NSModalResponse response = [alert runModal];
        return response == NSAlertFirstButtonReturn ? 1 : 0;
    }
}

// rgCopySMAppServiceError writes the description of error to err, or a fixed text
// when there is no error object.
static void rgCopySMAppServiceError(NSError *error, const char *fallback, char *err, int errlen) {
    if (!err || errlen <= 0) return;
    const char *text = error ? [[error localizedDescription] UTF8String] : NULL;
    snprintf(err, errlen, "%s", text ? text : fallback);
}

int rg_smappservice_status(void) {
    @autoreleasepool {
        if (@available(macOS 13.0, *)) {
            return (int)[[SMAppService mainAppService] status];
        }
        return -1;
    }
}

int rg_smappservice_register(char *err, int errlen) {
    @autoreleasepool {
        if (@available(macOS 13.0, *)) {
            NSError *error = nil;
            if ([[SMAppService mainAppService] registerAndReturnError:&error]) return 0;
            rgCopySMAppServiceError(error, "registering the login item failed", err, errlen);
            return -1;
        }
        rgCopySMAppServiceError(nil, "SMAppService requires macOS 13 or later", err, errlen);
        return -1;
    }
}

int rg_smappservice_unregister(char *err, int errlen) {
    @autoreleasepool {
        if (@available(macOS 13.0, *)) {
            NSError *error = nil;
            if ([[SMAppService mainAppService] unregisterAndReturnError:&error]) return 0;
            rgCopySMAppServiceError(error, "unregistering the login item failed", err, errlen);
            return -1;
        }
        rgCopySMAppServiceError(nil, "SMAppService requires macOS 13 or later", err, errlen);
        return -1;
    }
}
