#include "native_darwin_internal.h"
#include <stdatomic.h>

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
// gowindowmanager:// URLs as kAEGetURL Apple events, which AppKit dispatches while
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
    rg_listener_wake();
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

// Accessibility change notifications (see native_darwin.h).
static atomic_uint_fast64_t trustChangeCount;

static void onTrustChanged(CFNotificationCenterRef center, void *observer, CFNotificationName name, const void *object, CFDictionaryRef userInfo) {
    (void)center; (void)observer; (void)name; (void)object; (void)userInfo;
    atomic_fetch_add(&trustChangeCount, 1);
    rg_listener_wake();
}

void rg_trust_notifications_start(void) {
    static bool started = false;
    if (started) return;
    started = true;
    CFNotificationCenterAddObserver(CFNotificationCenterGetDistributedCenter(), &trustChangeCount, onTrustChanged,
                                    CFSTR("com.apple.accessibility.api"), NULL,
                                    CFNotificationSuspensionBehaviorDeliverImmediately);
}

uint64_t rg_trust_notifications_count(void) { return (uint64_t)atomic_load(&trustChangeCount); }
