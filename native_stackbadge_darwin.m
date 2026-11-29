#include "native_darwin_internal.h"

// Stack badge list (upstream StackBadgeListPanel and StackBadgeRowView). The panel is
// borderless and non-activating, so showing it never activates the listener or the
// application under the pointer. It becomes key only when the Go side asks, and while
// it is key AppKit delivers its key presses here, where they are queued for the Go side
// to read in rg_stack_badge_take. The queue is touched only on the main thread, as the
// rest of this file is.

#define RG_STACK_BADGE_QUEUE_CAPACITY 32
static RGStackBadgeEvent stackBadgeQueue[RG_STACK_BADGE_QUEUE_CAPACITY];
static int stackBadgeQueueHead = 0;
static int stackBadgeQueueCount = 0;

static void stackBadgeQueueClear(void) { stackBadgeQueueHead = 0; stackBadgeQueueCount = 0; }

static void stackBadgeQueuePush(int kind, int index, int keyCode, uint64_t modifiers) {
    if (stackBadgeQueueCount == RG_STACK_BADGE_QUEUE_CAPACITY) { return; }
    int tail = (stackBadgeQueueHead + stackBadgeQueueCount) % RG_STACK_BADGE_QUEUE_CAPACITY;
    stackBadgeQueue[tail] = (RGStackBadgeEvent){kind, index, keyCode, modifiers};
    stackBadgeQueueCount++;
}

@implementation RGStackBadgePanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (BOOL)canBecomeMainWindow { return NO; }
- (void)keyDown:(NSEvent *)event {
    stackBadgeQueuePush(RG_STACK_BADGE_EVENT_KEY, 0, (int)event.keyCode, (uint64_t)event.modifierFlags);
}
@end

// RGStackBadgeRowView is one window row: the process icon, then the title. It is
// highlighted like a menu row when selected. Hovering does not move the highlight.
@interface RGStackBadgeRowView : NSView {
    NSTextField *label;
    int rowIndex;
}
- (instancetype)initWithFrame:(NSRect)frame index:(int)index title:(NSString *)title icon:(NSImage *)icon;
- (void)setSelected:(BOOL)selected;
@end

@implementation RGStackBadgeRowView
- (instancetype)initWithFrame:(NSRect)frame index:(int)index title:(NSString *)title icon:(NSImage *)icon {
    self = [super initWithFrame:frame];
    if (self) {
        rowIndex = index;
        self.wantsLayer = YES;
        self.layer.cornerRadius = 5;
        self.layer.cornerCurve = kCACornerCurveContinuous;

        NSImageView *iconView = [[NSImageView alloc] initWithFrame:NSMakeRect(6, 3, 16, 16)];
        iconView.image = icon;
        iconView.imageScaling = NSImageScaleProportionallyUpOrDown;
        [self addSubview:iconView];
        [iconView release];

        label = [[NSTextField labelWithString:title] retain];
        label.font = [NSFont systemFontOfSize:13];
        label.textColor = [NSColor labelColor];
        label.lineBreakMode = NSLineBreakByTruncatingTail;
        CGFloat x = 28, height = 16;
        label.frame = NSMakeRect(x, (NSHeight(frame) - height) / 2, NSWidth(frame) - x - 6, height);
        [self addSubview:label];
    }
    return self;
}

- (void)dealloc {
    [label release];
    [super dealloc];
}

- (void)setSelected:(BOOL)selected {
    self.layer.backgroundColor = selected ? [[NSColor selectedContentBackgroundColor] CGColor] : nil;
    label.textColor = selected ? [NSColor selectedMenuItemTextColor] : [NSColor labelColor];
}

- (void)mouseUp:(NSEvent *)event {
    NSPoint point = [self convertPoint:event.locationInWindow fromView:nil];
    if (NSPointInRect(point, self.bounds)) {
        stackBadgeQueuePush(RG_STACK_BADGE_EVENT_CLICK, rowIndex, 0, 0);
    }
}

// The title is not a target of its own, so the click lands on the row.
- (NSView *)hitTest:(NSPoint)point {
    return NSPointInRect([self convertPoint:point fromView:self.superview], self.bounds) ? self : nil;
}

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
@end

RGStackBadgePanel *stackBadgePanel = nil;
NSView *stackBadgeContent = nil;
NSMutableArray *stackBadgeRowViews = nil;

static void stackBadgeCreate(void) {
    if (stackBadgePanel) { return; }
    rgEnsureApplication();
    RGStackBadgePanel *panel = [[RGStackBadgePanel alloc] initWithContentRect:NSZeroRect
                                                                    styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                                                                      backing:NSBackingStoreBuffered
                                                                        defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.level = NSFloatingWindowLevel;
    panel.hasShadow = YES;
    panel.releasedWhenClosed = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.collectionBehavior = NSWindowCollectionBehaviorTransient | NSWindowCollectionBehaviorIgnoresCycle;

    NSVisualEffectView *content = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    content.material = NSVisualEffectMaterialHUDWindow;
    content.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    content.state = NSVisualEffectStateActive;
    content.wantsLayer = YES;
    content.layer.cornerRadius = 8;
    content.layer.cornerCurve = kCACornerCurveContinuous;
    content.layer.masksToBounds = YES;
    panel.contentView = content;
    [content release];

    stackBadgeRowViews = [[NSMutableArray alloc] init];
    stackBadgePanel = panel;
    stackBadgeContent = content;
}

int rg_stack_badge_show(const RGStackBadgeRow *rows, int count, int selected, RGRect frame, char *err, int errlen) {
    @autoreleasepool {
        if (count < 1 || !rows) { seterr(err, errlen, "stack badge has no rows to show"); return -1; }
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count) { seterr(err, errlen, "no screens are available"); return -1; }
        stackBadgeCreate();
        for (NSView *view in stackBadgeRowViews) { [view removeFromSuperview]; }
        [stackBadgeRowViews removeAllObjects];
        stackBadgeQueueClear();

        const CGFloat padding = 4, rowHeight = 22;
        CGFloat width = frame.w;
        CGFloat height = frame.h;
        for (int i = 0; i < count; i++) {
            NSString *title = rgText(rows[i].title);
            NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)rows[i].processID];
            NSImage *icon = app.icon;
            NSRect rowFrame = NSMakeRect(padding, height - padding - (CGFloat)(i + 1) * rowHeight, width - padding * 2, rowHeight);
            RGStackBadgeRowView *row = [[RGStackBadgeRowView alloc] initWithFrame:rowFrame index:i title:title icon:icon];
            [row setSelected:i == selected];
            [stackBadgeContent addSubview:row];
            [stackBadgeRowViews addObject:row];
            [row release];
        }

        CGFloat top = NSMaxY(screens[0].frame);
        RGRect cocoa = convert(NSMakeRect(frame.x, frame.y, width, height), top);
        [stackBadgePanel setFrame:NSMakeRect(cocoa.x, cocoa.y, cocoa.w, cocoa.h) display:YES];
        [stackBadgePanel orderFrontRegardless];
        [stackBadgePanel displayIfNeeded];
        [CATransaction flush];
        return 0;
    }
}

void rg_stack_badge_select(int index) {
    @autoreleasepool {
        if (!stackBadgePanel) { return; }
        for (NSUInteger i = 0; i < stackBadgeRowViews.count; i++) {
            [(RGStackBadgeRowView *)stackBadgeRowViews[i] setSelected:(int)i == index];
        }
        [CATransaction flush];
    }
}

void rg_stack_badge_hide(void) {
    @autoreleasepool {
        stackBadgeQueueClear();
        if (!stackBadgePanel) { return; }
        [stackBadgePanel orderOut:nil];
        [CATransaction flush];
    }
}

int rg_stack_badge_visible(void) {
    @autoreleasepool { return stackBadgePanel && stackBadgePanel.isVisible ? 1 : 0; }
}

int rg_stack_badge_is_key(void) {
    @autoreleasepool { return stackBadgePanel && stackBadgePanel.isKeyWindow ? 1 : 0; }
}

void rg_stack_badge_make_key(void) {
    @autoreleasepool {
        if (!stackBadgePanel) { return; }
        [stackBadgePanel makeKeyAndOrderFront:nil];
    }
}

int rg_stack_badge_take(RGStackBadgeEvent *out) {
    if (!out || stackBadgeQueueCount == 0) { return 0; }
    *out = stackBadgeQueue[stackBadgeQueueHead];
    stackBadgeQueueHead = (stackBadgeQueueHead + 1) % RG_STACK_BADGE_QUEUE_CAPACITY;
    stackBadgeQueueCount--;
    return 1;
}

int rg_stack_badge_title(int processID, uint32_t windowID, char *title, int titleLen, char *owner, int ownerLen) {
    @autoreleasepool {
        if (titleLen > 0) { title[0] = 0; }
        if (ownerLen > 0) { owner[0] = 0; }
        NSRunningApplication *app = [NSRunningApplication runningApplicationWithProcessIdentifier:(pid_t)processID];
        if (app.localizedName) { rgCopyUTF8Prefix((CFStringRef)app.localizedName, owner, ownerLen); }
        AXUIElementRef appElement = AXUIElementCreateApplication((pid_t)processID);
        if (!appElement) { return -1; }
        AXUIElementSetMessagingTimeout(appElement, 0.25f);
        int result = -1;
        CFTypeRef rawWindows = NULL;
        if (readValue(appElement, kAXWindowsAttribute, &rawWindows) && CFGetTypeID(rawWindows) == CFArrayGetTypeID()) {
            CFArrayRef elements = (CFArrayRef)rawWindows;
            CFIndex elementCount = CFArrayGetCount(elements);
            for (CFIndex i = 0; i < elementCount && result != 0; i++) {
                AXUIElementRef candidate = (AXUIElementRef)CFArrayGetValueAtIndex(elements, i);
                if (!candidate || CFGetTypeID(candidate) != AXUIElementGetTypeID()) { continue; }
                CGWindowID candidateID = 0;
                if (_AXUIElementGetWindow(candidate, &candidateID) != kAXErrorSuccess || candidateID != windowID) { continue; }
                AXUIElementSetMessagingTimeout(candidate, 0.25f);
                CFTypeRef rawTitle = NULL;
                if (titleLen > 0 && AXUIElementCopyAttributeValue(candidate, kAXTitleAttribute, &rawTitle) == kAXErrorSuccess && rawTitle && CFGetTypeID(rawTitle) == CFStringGetTypeID()) {
                    rgCopyUTF8Prefix((CFStringRef)rawTitle, title, titleLen);
                }
                if (rawTitle) { CFRelease(rawTitle); }
                result = 0;
            }
            CFRelease(rawWindows);
        } else if (rawWindows) {
            CFRelease(rawWindows);
        }
        CFRelease(appElement);
        return result;
    }
}
