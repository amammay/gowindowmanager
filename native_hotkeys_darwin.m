#include "native_darwin_internal.h"
#include <stdatomic.h>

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
void rgHotkeysSuspend(void) {
    if (hotkeysSuspended || !hotkeyHandler) return;
    for (int i = 0; i < hotkeyCount; i++) {
        if (hotkeyRefs[i] && UnregisterEventHotKey(hotkeyRefs[i]) == noErr) hotkeyRefs[i] = NULL;
    }
    pendingHotkey = 0;
    hotkeysSuspended = true;
}

// rgHotkeysResume registers the suspended shortcuts again. A registration started
// while they were suspended has already replaced them, so then it does nothing.
void rgHotkeysResume(void) {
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
            NSLog(@"gowindowmanager: could not register shortcut %d again after recording (OSStatus %d)", i + 1, (int)status);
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

// The listener wake (see rg_listener_wake in native_darwin.h). listenerWakePosted is
// set while a wake event is queued, so a burst of producers posts one event. The
// pump clears it when it dequeues that event, and also whenever a wait times out
// with nothing queued, so a wake event that another pump consumed (a modal panel,
// the onboarding pump) costs at most one idle wait instead of every later wake.
static atomic_bool listenerWakePosted;
static const short listenerWakeSubtype = 0x5247; // 'RG'
static const OSType listenerWakeClass = 'RGwk';
static const UInt32 listenerWakeKind = 1;

void rg_listener_wake(void) {
    if (atomic_exchange(&listenerWakePosted, true)) return;
    @autoreleasepool {
        if (NSApp != nil) {
            NSEvent *ev = [NSEvent otherEventWithType:NSEventTypeApplicationDefined location:NSZeroPoint modifierFlags:0
                                            timestamp:0 windowNumber:0 context:nil subtype:listenerWakeSubtype data1:0 data2:0];
            if (ev) {
                [NSApp postEvent:ev atStart:NO];
                return;
            }
        } else {
            EventRef ev = NULL;
            if (CreateEvent(NULL, listenerWakeClass, listenerWakeKind, 0, kEventAttributeNone, &ev) == noErr) {
                OSStatus status = PostEventToQueue(GetMainEventQueue(), ev, kEventPriorityStandard);
                ReleaseEvent(ev);
                if (status == noErr) return;
            }
        }
        atomic_store(&listenerWakePosted, false);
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
            if (!ev) {
                atomic_store(&listenerWakePosted, false);
            } else if (ev.type == NSEventTypeApplicationDefined && ev.subtype == listenerWakeSubtype) {
                atomic_store(&listenerWakePosted, false);
            } else {
                [NSApp sendEvent:ev];
            }
            int action = pendingHotkey;
            pendingHotkey = 0;
            return action;
        }
        EventRef event = NULL;
        EventTimeout timeout = (EventTimeout)timeout_ms / 1000.0;
        OSStatus status = ReceiveNextEvent(0, NULL, timeout, true, &event);
        if (status == noErr && event) {
            if (GetEventClass(event) == listenerWakeClass && GetEventKind(event) == listenerWakeKind) {
                atomic_store(&listenerWakePosted, false);
                ReleaseEvent(event);
            } else {
                status = SendEventToEventTarget(event, GetEventDispatcherTarget());
                ReleaseEvent(event);
                if (status != noErr && status != eventNotHandledErr) return (int)status;
            }
        } else if (status == eventLoopTimedOutErr) {
            atomic_store(&listenerWakePosted, false);
        } else {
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
