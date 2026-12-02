#include "native_darwin_internal.h"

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
    rg_listener_wake();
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
                rg_listener_wake();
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
    rg_listener_wake();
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
