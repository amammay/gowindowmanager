#include "native_darwin_internal.h"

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

bool hitRect(AXUIElementRef el, NSRect *r) { hitBind(el); return readRect(el, r); }

static bool hasRole(AXUIElementRef el, CFStringRef role) {
    CFTypeRef value = NULL;
    bool same = hitRead(el, CFSTR("AXRole"), &value) && CFGetTypeID(value) == CFStringGetTypeID() && CFEqual(value, role);
    if (value) CFRelease(value);
    return same;
}

bool rectContainsPoint(NSRect r, CGPoint p) {
    return p.x >= NSMinX(r) && p.x < NSMaxX(r) && p.y >= NSMinY(r) && p.y < NSMaxY(r);
}

// deepestElementAt returns a retained element: the smallest descendant of start
// whose frame contains p, following at most 32 levels and stopping at a cycle.
AXUIElementRef deepestElementAt(AXUIElementRef start, CGPoint p) {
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
AXUIElementRef windowElementFor(AXUIElementRef el) {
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

RGRect rgRectFromNS(NSRect r) { return (RGRect){r.origin.x, r.origin.y, r.size.width, r.size.height}; }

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
