#include "native_darwin_internal.h"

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
