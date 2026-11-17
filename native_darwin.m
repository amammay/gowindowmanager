#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <Carbon/Carbon.h>
#include "native_darwin.h"
#include <math.h>
#include <limits.h>
#include <stdint.h>
#include <stdlib.h>
#include <stdio.h>
#include <string.h>

static void seterr(char *e, int n, const char *s) { if (n > 0) snprintf(e, n, "%s", s); }
static const char *accessibilityGuidance = "Accessibility access is not enabled. In System Settings > Privacy & Security, open Device Control and Data Access (called Accessibility on earlier versions), grant access, and retry.";
static RGRect convert(NSRect r, CGFloat top) { return (RGRect){r.origin.x, top - NSMaxY(r), r.size.width, r.size.height}; }
static bool readValue(AXUIElementRef el, CFStringRef attr, CFTypeRef *v) {
    return AXUIElementCopyAttributeValue(el, attr, v) == kAXErrorSuccess && *v;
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

int rg_focused_open(RGRect *out, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID, char *err, int errlen) {
    @autoreleasepool {
        if (!bundleID || bundleIDLen < 1 || !bundleIDAvailable || !processID) { seterr(err, errlen, "invalid bundle identifier output buffer"); return -1; }
        bundleID[0] = '\0';
        *bundleIDAvailable = false;
        if (!AXIsProcessTrusted()) { seterr(err, errlen, accessibilityGuidance); return -1; }
        NSRunningApplication *app = NSWorkspace.sharedWorkspace.frontmostApplication;
        if (!app) { seterr(err, errlen, "could not identify the frontmost application"); return -1; }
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
        if (!readValue(appEl, kAXFocusedWindowAttribute, (CFTypeRef *)&win)) { CFRelease(appEl); seterr(err, errlen, "frontmost application has no focused Accessibility window"); return -1; }
        CFRelease(appEl);
        NSRect original;
        if (!readRect(win,&original)) { CFRelease(win); seterr(err,errlen,"focused window position and size are not readable"); return -1; }
        out->x=original.origin.x; out->y=original.origin.y; out->w=original.size.width; out->h=original.size.height;
        *processID = (int)app.processIdentifier;
        *handle=(void *)win; // CopyAttributeValue returned a retained reference.
        return 0;
    }
}

int rg_focused_apply(void *handle, RGRect target, RGRect *actualOut, char *err, int errlen) {
    @autoreleasepool {
        AXUIElementRef win=(__bridge AXUIElementRef)handle;
        NSRect wanted=NSMakeRect(target.x,target.y,target.w,target.h);
        CGPoint p=wanted.origin; CGSize s=wanted.size;
        AXError e1=kAXErrorFailure,e2=kAXErrorFailure,e3=kAXErrorFailure;
        NSRect actual=NSZeroRect; bool readable=false;
        for (int attempt=0; attempt<2; attempt++) {
            e1=put(win,kAXSizeAttribute,kAXValueCGSizeType,&s);
            e2=put(win,kAXPositionAttribute,kAXValueCGPointType,&p);
            e3=put(win,kAXSizeAttribute,kAXValueCGSizeType,&s);
            readable=readRect(win,&actual);
            if (readable && fabs(NSMinX(actual)-NSMinX(wanted))<=2 && fabs(NSMinY(actual)-NSMinY(wanted))<=2 && fabs(actual.size.width-wanted.size.width)<=2 && fabs(actual.size.height-wanted.size.height)<=2) break;
        }
        if (!readable) { seterr(err,errlen,"window placement was requested but its resulting frame could not be verified"); return -1; }
        if (fabs(NSMinX(actual)-NSMinX(wanted))>2 || fabs(NSMinY(actual)-NSMinY(wanted))>2 || fabs(actual.size.width-wanted.size.width)>2 || fabs(actual.size.height-wanted.size.height)>2) {
            if (actualOut) *actualOut = (RGRect){actual.origin.x, actual.origin.y, actual.size.width, actual.size.height};
            snprintf(err,errlen,"window manager constrained placement (AX errors %d/%d/%d; actual frame differs from requested)",(int)e1,(int)e2,(int)e3); return -2;
        }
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
        CFIndex elementCount = CFArrayGetCount(elements);
        if (elementCount < 0 || elementCount > INT_MAX || (size_t)elementCount > SIZE_MAX / sizeof(RGWindowInfo)) {
            CFRelease(elements); CFRelease(app);
            seterr(err, errlen, "focused application has too many windows to enumerate safely");
            return -1;
        }
        RGWindowInfo *windows = elementCount ? calloc((size_t)elementCount, sizeof(*windows)) : NULL;
        if (elementCount && !windows) {
            CFRelease(elements); CFRelease(app);
            seterr(err, errlen, "could not allocate focused application window records");
            return -1;
        }
        int count = 0;
        for (CFIndex i = 0; i < elementCount; i++) {
            AXUIElementRef window = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
            if (!window || CFGetTypeID(window) != AXUIElementGetTypeID()) continue;
            CFTypeRef role = NULL, subrole = NULL;
            bool roleOK = readValue(window, kAXRoleAttribute, &role) && CFEqual(role, kAXWindowRole);
            if (role) CFRelease(role);
            if (!roleOK) continue;
            bool standard = readValue(window, kAXSubroleAttribute, &subrole) && CFEqual(subrole, kAXStandardWindowSubrole);
            if (subrole) CFRelease(subrole);
            if (!standard) continue;
            bool flag = false;
            if (axBoolValue(window, kAXMinimizedAttribute, &flag) && flag) continue;
            if (axBoolValue(window, CFSTR("AXHidden"), &flag) && flag) continue;
            if (axBoolValue(window, CFSTR("AXFullScreen"), &flag) && flag) continue;
            NSRect frame;
            if (!readRect(window, &frame) || frame.size.width <= 0 || frame.size.height <= 0) continue;
            CFRetain(window);
            windows[count].handle = (void *)window;
            windows[count].frame = (RGRect){frame.origin.x, frame.origin.y, frame.size.width, frame.size.height};
            count++;
        }
        CFRelease(elements); CFRelease(app);
        *outWindows = windows; *outCount = count;
        return 0;
    }
}
void rg_app_windows_records_free(RGWindowInfo *windows) { free(windows); }


static EventHandlerRef hotkeyHandler;
static EventHotKeyRef hotkeyRefs[32];
static int hotkeyCount;
static int pendingHotkey;
static UInt32 hotkeyGeneration;
enum { hotkeyIndexBits = 6, hotkeyIndexMask = (1 << hotkeyIndexBits) - 1 };
static const UInt32 hotkeySignature = 'RGgo';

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
    }
    return first;
}

int rg_hotkeys_start(const unsigned int *keycodes, const unsigned int *modifiers, int count, char *err, int errlen) {
    @autoreleasepool {
        if (!keycodes || !modifiers || count < 1 || count > 32) { seterr(err, errlen, "invalid shortcut list"); return -1; }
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
        hotkeyGeneration++;
        for (int i = 0; i < count; i++) {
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
