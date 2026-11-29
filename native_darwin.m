#include "native_darwin_internal.h"

void seterr(char *e, int n, const char *s) { if (n > 0) snprintf(e, n, "%s", s); }

// rgCopyUTF8Prefix writes the longest UTF-8 prefix of s, made of whole characters, that
// fits buf with its terminator. CFStringGetCString writes nothing when the whole string
// does not fit, so a long title would read as empty.
void rgCopyUTF8Prefix(CFStringRef s, char *buf, int len) {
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
const char *accessibilityGuidance = "Accessibility access is not enabled. In System Settings > Privacy & Security, open Device Control and Data Access (called Accessibility on earlier versions), grant access, and retry.";
RGRect convert(NSRect r, CGFloat top) { return (RGRect){r.origin.x, top - NSMaxY(r), r.size.width, r.size.height}; }
// readValue copies an attribute. A failed copy can still write a retained value (the
// soak in docs/native-validation.md found the focused application leaked this way), so
// it is released and *v is NULL whenever the read fails.
bool readValue(AXUIElementRef el, CFStringRef attr, CFTypeRef *v) {
    *v = NULL;
    if (AXUIElementCopyAttributeValue(el, attr, v) == kAXErrorSuccess && *v) { return true; }
    if (*v) { CFRelease(*v); *v = NULL; }
    return false;
}
bool readRect(AXUIElementRef win, NSRect *r) {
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

bool axBoolValue(AXUIElementRef element, CFStringRef attribute, bool *value) {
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
NSString *rgText(const char *text) {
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
