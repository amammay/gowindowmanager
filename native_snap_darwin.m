#include "native_darwin_internal.h"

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
    // A key press only ends a waiting preview, which the next pass does, so it does
    // not wake the listener on every keystroke.
    if (ev.kind != RG_SNAP_KEYDOWN) rg_listener_wake();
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
