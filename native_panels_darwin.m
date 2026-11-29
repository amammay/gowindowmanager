#include "native_darwin_internal.h"

// RGSizeWarningPanel is upstream WindowSizeWarning, a non-activating panel that never
// becomes key or main, so the notice never takes the keyboard from the window it reports.
@interface RGSizeWarningPanel : NSPanel
@end

@implementation RGSizeWarningPanel
- (BOOL)canBecomeKeyWindow { return NO; }
- (BOOL)canBecomeMainWindow { return NO; }
@end

// sizeWarningPanel is created on the first show and kept for the process.
static RGSizeWarningPanel *sizeWarningPanel = nil;
// sizeWarningTitle is the notice's text, set on each show in the display language.
static NSTextField *sizeWarningTitle = nil;
// sizeWarningGeneration counts the shows and hides, so the dismissal of an older show
// does nothing once a newer show or a hide has happened, as upstream cancels it.
static unsigned long sizeWarningGeneration = 0;
// sizeWarningDuration is the auto-hide delay in seconds, upstream's show default.
static const double sizeWarningDuration = 3.0;
// sizeWarningInset is the gap between the notice and the bottom of the visible frame,
// and the width the notice leaves free across the visible frame, upstream's 32 points.
static const CGFloat sizeWarningInset = 32;
static const CGFloat sizeWarningHeight = 48;

static void sizeWarningCreate(void) {
    if (sizeWarningPanel) { return; }
    rgEnsureApplication();
    RGSizeWarningPanel *panel = [[RGSizeWarningPanel alloc] initWithContentRect:NSZeroRect
                                                                      styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                                                                        backing:NSBackingStoreBuffered
                                                                          defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.level = NSFloatingWindowLevel;
    panel.hasShadow = YES;
    panel.releasedWhenClosed = NO;
    panel.hidesOnDeactivate = NO;
    panel.ignoresMouseEvents = YES;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary | NSWindowCollectionBehaviorIgnoresCycle;

    NSVisualEffectView *container = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    container.material = NSVisualEffectMaterialHUDWindow;
    container.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    container.state = NSVisualEffectStateActive;
    container.wantsLayer = YES;
    container.layer.cornerRadius = 14;
    container.layer.masksToBounds = YES;

    NSImage *icon = nil;
    if (@available(macOS 11.0, *)) {
        NSImageSymbolConfiguration *config = [NSImageSymbolConfiguration configurationWithPointSize:24 weight:NSFontWeightRegular];
        icon = [[NSImage imageWithSystemSymbolName:@"arrow.down.forward.and.arrow.up.backward.rectangle" accessibilityDescription:nil] imageWithSymbolConfiguration:config];
    }
    NSImageView *imageView = [NSImageView imageViewWithImage:(icon ? icon : [[[NSImage alloc] init] autorelease])];
    imageView.contentTintColor = [NSColor labelColor];
    [imageView setContentHuggingPriority:NSLayoutPriorityRequired forOrientation:NSLayoutConstraintOrientationHorizontal];

    NSTextField *title = [NSTextField labelWithString:@""];
    title.font = [NSFont systemFontOfSize:14 weight:NSFontWeightMedium];
    title.textColor = [NSColor labelColor];
    sizeWarningTitle = title;

    NSStackView *stack = [NSStackView stackViewWithViews:@[imageView, title]];
    stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
    stack.alignment = NSLayoutAttributeCenterY;
    stack.spacing = 10;
    stack.edgeInsets = NSEdgeInsetsMake(12, 16, 12, 16);
    stack.translatesAutoresizingMaskIntoConstraints = NO;

    [container addSubview:stack];
    [NSLayoutConstraint activateConstraints:@[
        [stack.leadingAnchor constraintEqualToAnchor:container.leadingAnchor],
        [stack.trailingAnchor constraintEqualToAnchor:container.trailingAnchor],
        [stack.topAnchor constraintEqualToAnchor:container.topAnchor],
        [stack.bottomAnchor constraintEqualToAnchor:container.bottomAnchor],
        [container.heightAnchor constraintEqualToConstant:sizeWarningHeight],
    ]];
    panel.contentView = container;
    [container release];
    sizeWarningPanel = panel;
}

void rg_size_warning_show(RGRect visible, const char *text) {
    @autoreleasepool {
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count || !(visible.w > 0) || !(visible.h > 0)) { rg_size_warning_hide(); return; }
        sizeWarningCreate();
        sizeWarningTitle.stringValue = rgText(text);
        CGFloat top = NSMaxY(screens[0].frame);
        RGRect vr = convert(NSMakeRect(visible.x, visible.y, visible.w, visible.h), top);
        NSRect area = NSMakeRect(vr.x, vr.y, vr.w, vr.h);

        // A show cancels the dismissal of an earlier show.
        sizeWarningGeneration++;
        CGFloat fitting = sizeWarningPanel.contentView.fittingSize.width;
        CGFloat width = MIN(fitting, area.size.width - sizeWarningInset);
        NSRect frame = NSMakeRect(NSMidX(area) - width / 2,
                                  MIN(NSMinY(area) + sizeWarningInset, NSMaxY(area) - sizeWarningHeight),
                                  width,
                                  sizeWarningHeight);
        [sizeWarningPanel setFrame:frame display:YES];
        [sizeWarningPanel orderFrontRegardless];

        unsigned long generation = sizeWarningGeneration;
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(sizeWarningDuration * NSEC_PER_SEC)), dispatch_get_main_queue(), ^{
            if (generation == sizeWarningGeneration) { rg_size_warning_hide(); }
        });
    }
}

void rg_size_warning_hide(void) {
    @autoreleasepool {
        sizeWarningGeneration++;
        if (sizeWarningPanel) { [sizeWarningPanel orderOut:nil]; }
    }
}

// Panel probes are test hooks for the opt-in GOWINDOWMANAGER_NATIVE_PANELS check. They read
// this process's own panels and window list and change nothing.
int rg_panel_probe(int kind, RGPanelProbe *out) {
    @autoreleasepool {
        if (!out) { return 0; }
        memset(out, 0, sizeof(*out));
        NSPanel *panel = nil;
        CALayer *layer = nil;
        switch (kind) {
        case RG_PANEL_FOOTPRINT: panel = footprintPanel; layer = footprintRoot.layer; break;
        case RG_PANEL_SIZE_WARNING: panel = sizeWarningPanel; layer = sizeWarningPanel.contentView.layer; break;
        case RG_PANEL_STACK_BADGE: panel = stackBadgePanel; layer = stackBadgeContent.layer; break;
        default: return 0;
        }
        out->appActive = NSApp && NSApp.isActive;
        if (!panel) { return 0; }
        out->windowNumber = (uint32_t)panel.windowNumber;
        out->visible = panel.isVisible;
        out->key = panel.isKeyWindow;
        out->main = panel.isMainWindow;
        out->canBecomeKey = panel.canBecomeKeyWindow;
        out->ignoresMouse = panel.ignoresMouseEvents;
        out->nonactivating = (panel.styleMask & NSWindowStyleMaskNonactivatingPanel) != 0;
        out->level = (int)panel.level;
        out->windowAlpha = panel.alphaValue;
        CALayer *shown = layer.presentationLayer ?: layer;
        out->contentOpacity = shown ? shown.opacity : 1;
        NSAppearanceName name = [panel.contentView.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
        out->dark = [name isEqualToString:NSAppearanceNameDarkAqua];
        out->appearanceSet = panel.appearance != nil;
        if (kind == RG_PANEL_FOOTPRINT) {
            out->blurShown = !footprintEffect.hidden && !footprintShadowView.hidden;
            out->blurMaterial = (int)footprintEffect.material;
            CGColorRef fill = footprintDecoration.fillColor;
            if (fill) {
                NSColor *color = [[NSColor colorWithCGColor:fill] colorUsingColorSpace:[NSColorSpace deviceRGBColorSpace]];
                out->fill = (RGFootprintColor){color.redComponent, color.greenComponent, color.blueComponent, color.alphaComponent};
            }
            out->borderWidth = footprintDecoration.lineWidth;
            out->rows = 0;
        } else if (kind == RG_PANEL_STACK_BADGE) {
            out->rows = (int)stackBadgeRowViews.count;
        }
        return 1;
    }
}

int rg_own_windows(RGOwnWindow *out, int capacity) {
    @autoreleasepool {
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly, kCGNullWindowID);
        if (!list) { return 0; }
        int pid = getpid(), count = 0;
        for (NSDictionary *info in (NSArray *)list) {
            if ([info[(NSString *)kCGWindowOwnerPID] intValue] != pid) { continue; }
            if (count < capacity && out) {
                CGRect bounds = CGRectZero;
                CGRectMakeWithDictionaryRepresentation((CFDictionaryRef)info[(NSString *)kCGWindowBounds], &bounds);
                out[count] = (RGOwnWindow){
                    .windowNumber = [info[(NSString *)kCGWindowNumber] unsignedIntValue],
                    .layer = [info[(NSString *)kCGWindowLayer] intValue],
                    .alpha = [info[(NSString *)kCGWindowAlpha] doubleValue],
                    .onscreen = [info[(NSString *)kCGWindowIsOnscreen] boolValue],
                    .bounds = {bounds.origin.x, bounds.origin.y, bounds.size.width, bounds.size.height},
                };
            }
            count++;
        }
        CFRelease(list);
        return count;
    }
}

int rg_test_memory(uint64_t *resident, uint64_t *footprint) {
    task_vm_info_data_t info;
    mach_msg_type_number_t count = TASK_VM_INFO_COUNT;
    if (task_info(mach_task_self(), TASK_VM_INFO, (task_info_t)&info, &count) != KERN_SUCCESS) { return -1; }
    if (resident) { *resident = info.resident_size; }
    if (footprint) { *footprint = info.phys_footprint; }
    return 0;
}

void rg_test_spin(double seconds) {
    @autoreleasepool {
        CFRunLoopRunInMode(kCFRunLoopDefaultMode, seconds, false);
    }
}
