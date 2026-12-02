#include "native_darwin_internal.h"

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
        rg_listener_wake();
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
