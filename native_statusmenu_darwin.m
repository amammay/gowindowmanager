#include "native_darwin_internal.h"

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
    if (wasVisible && !nowVisible) { statusRemovedByUser = true; rg_listener_wake(); }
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
        rg_listener_wake();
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
            image = [NSImage imageWithSystemSymbolName:@"rectangle.split.2x1" accessibilityDescription:@"gowindowmanager"];
        }
        if (button) {
            button.toolTip = @"gowindowmanager";
            if (image) {
                image.template = YES;
                button.image = image;
            } else {
                button.title = @"▭";
            }
        }

        statusTarget = [[RGStatusTarget alloc] init];
        [statusItem addObserver:statusTarget forKeyPath:@"isVisible" options:(NSKeyValueObservingOptionOld | NSKeyValueObservingOptionNew) context:NULL];
        statusMenu = [[NSMenu alloc] initWithTitle:@"gowindowmanager"];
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
RGRect rgTopLeftRect(NSRect frame) {
    NSArray<NSScreen *> *screens = [NSScreen screens];
    CGFloat primaryHeight = screens.count > 0 ? screens[0].frame.size.height : 0;
    return (RGRect){frame.origin.x, primaryHeight - NSMaxY(frame), frame.size.width, frame.size.height};
}

// rgWindowListEntry reads one of this process's windows from the window server.
bool rgWindowListEntry(uint32_t number, RGRect *bounds, int *layer, bool *onscreen) {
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
