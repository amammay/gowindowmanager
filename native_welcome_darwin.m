#include "native_darwin_internal.h"

// Accessibility onboarding (listen --menu-bar). rg_accessibility_trusted reports
// AXIsProcessTrusted. rg_accessibility_prompt calls AXIsProcessTrustedWithOptions
// with the prompt option, which shows the system prompt, and returns the trust state.
// rg_open_accessibility_settings opens the Accessibility pane of System Settings and
// returns 1 when NSWorkspace accepts the URL. rg_pump_events runs the application
// event loop for up to timeout_ms, so the status menu's clicks are queued while the
// onboarding waits. No hotkey or tap is registered at that point.
int rg_accessibility_trusted(void) {
    return AXIsProcessTrusted() ? 1 : 0;
}

int rg_accessibility_prompt(void) {
    @autoreleasepool {
        NSDictionary *options = @{ (__bridge NSString *)kAXTrustedCheckOptionPrompt : @YES };
        return AXIsProcessTrustedWithOptions((__bridge CFDictionaryRef)options) ? 1 : 0;
    }
}

int rg_open_accessibility_settings(void) {
    @autoreleasepool {
        NSURL *url = [NSURL URLWithString:@"x-apple.systempreferences:com.apple.preference.security?Privacy_Accessibility"];
        if (!url) return 0;
        return [[NSWorkspace sharedWorkspace] openURL:url] ? 1 : 0;
    }
}

void rg_pump_events(int timeout_ms) {
    @autoreleasepool {
        rgEnsureApplication();
        NSDate *until = [NSDate dateWithTimeIntervalSinceNow:(NSTimeInterval)timeout_ms / 1000.0];
        NSEvent *ev = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:until inMode:NSDefaultRunLoopMode dequeue:YES];
        if (ev) [NSApp sendEvent:ev];
    }
}

// Welcome window (upstream WelcomeView). A titled, closable window with its title
// hidden and its titlebar transparent, 380 points wide: the heading, the subtitle, the
// Recommended and Spectacle buttons (200 by 38 points, Recommended with the menu bar
// symbol and as the default button, so Return chooses it), and the two captions.
// rg_welcome_run runs it modally and returns 1 for Recommended, 2 for Spectacle, and 0
// when the window is closed, which upstream treats as Recommended. The window is never
// activated by the listener beyond this modal, and it is released before returning.
#define RG_WELCOME_RECOMMENDED 1
#define RG_WELCOME_SPECTACLE 2

@interface RGWelcomeTarget : NSObject <NSWindowDelegate>
- (void)recommended:(id)sender;
- (void)spectacle:(id)sender;
@end

@implementation RGWelcomeTarget
- (void)recommended:(id)sender { [NSApp stopModalWithCode:RG_WELCOME_RECOMMENDED]; }
- (void)spectacle:(id)sender { [NSApp stopModalWithCode:RG_WELCOME_SPECTACLE]; }
- (void)windowWillClose:(NSNotification *)notification {
    if ([NSApp modalWindow] == notification.object) { [NSApp stopModalWithCode:0]; }
}
@end

static NSTextField *rgWelcomeText(NSString *text, NSFont *font, CGFloat width) {
    NSTextField *label = [NSTextField wrappingLabelWithString:text];
    label.font = font;
    label.textColor = [NSColor secondaryLabelColor];
    label.alignment = NSTextAlignmentCenter;
    label.preferredMaxLayoutWidth = width;
    [label.widthAnchor constraintEqualToConstant:width].active = YES;
    return label;
}

static NSButton *rgWelcomeButton(NSString *title, id target, SEL action, BOOL prominent) {
    NSButton *button = [NSButton buttonWithTitle:title target:target action:action];
    button.controlSize = NSControlSizeLarge;
    button.bezelStyle = NSBezelStyleRounded;
    button.translatesAutoresizingMaskIntoConstraints = NO;
    [button.widthAnchor constraintEqualToConstant:200].active = YES;
    [button.heightAnchor constraintEqualToConstant:38].active = YES;
    if (prominent) {
        button.keyEquivalent = @"\r";
        button.bezelColor = [NSColor controlAccentColor];
    }
    return button;
}

// Test-only state for rg_welcome_test_arm; see native_darwin.h.
static int rgWelcomeTestPress = -1;
static double rgWelcomeTestDelay = 0;
static RGWelcomeProbe rgWelcomeTestResult;

void rg_welcome_test_arm(int press, double delay) {
    rgWelcomeTestPress = press;
    rgWelcomeTestDelay = delay;
    memset(&rgWelcomeTestResult, 0, sizeof rgWelcomeTestResult);
}

int rg_welcome_test_probe(RGWelcomeProbe *out) {
    if (!out) { return 0; }
    *out = rgWelcomeTestResult;
    return rgWelcomeTestResult.recorded ? 1 : 0;
}

static void rgWelcomeTestRecord(NSWindow *window, NSButton *recommendedButton, NSButton *spectacleButton, NSString *heading) {
    RGWelcomeProbe *p = &rgWelcomeTestResult;
    p->recorded = true;
    p->modal = [NSApp modalWindow] == window;
    p->key = window.isKeyWindow;
    p->appActive = NSApp.isActive;
    p->titled = (window.styleMask & NSWindowStyleMaskTitled) != 0;
    p->closable = (window.styleMask & NSWindowStyleMaskClosable) != 0;
    p->titleHidden = window.titleVisibility == NSWindowTitleHidden;
    p->transparentTitlebar = window.titlebarAppearsTransparent;
    p->windowNumber = (uint32_t)window.windowNumber;
    p->listed = rgWindowListEntry(p->windowNumber, &p->bounds, &p->layer, &p->onscreen);
    NSScreen *main = [NSScreen mainScreen];
    if (main) { p->screenFrame = rgTopLeftRect(main.frame); }
    p->recommendedHasImage = recommendedButton.image != nil;
    p->recommendedDefault = [recommendedButton.keyEquivalent isEqualToString:@"\r"];
    p->spectacleDefault = [spectacleButton.keyEquivalent isEqualToString:@"\r"];
    int buttons = 0;
    NSMutableArray<NSView *> *pending = [NSMutableArray arrayWithObject:window.contentView];
    while (pending.count > 0) {
        NSView *view = pending.lastObject;
        [pending removeLastObject];
        if ([view isKindOfClass:[NSButton class]]) { buttons++; }
        [pending addObjectsFromArray:view.subviews];
    }
    p->buttonCount = buttons;
    snprintf(p->heading, sizeof p->heading, "%s", heading.UTF8String ?: "");
    snprintf(p->recommended, sizeof p->recommended, "%s", recommendedButton.title.UTF8String ?: "");
    snprintf(p->spectacle, sizeof p->spectacle, "%s", spectacleButton.title.UTF8String ?: "");
}

static void rgWelcomeTestPressNow(int press, NSWindow *window, NSButton *recommendedButton, NSButton *spectacleButton) {
    switch (press) {
    case 1: [recommendedButton performClick:nil]; break;
    case 2: [spectacleButton performClick:nil]; break;
    case 3: {
        NSEvent *key = [NSEvent keyEventWithType:NSEventTypeKeyDown location:NSZeroPoint modifierFlags:0
                                       timestamp:[[NSProcessInfo processInfo] systemUptime] windowNumber:window.windowNumber
                                         context:nil characters:@"\r" charactersIgnoringModifiers:@"\r" isARepeat:NO keyCode:36];
        if (![window performKeyEquivalent:key]) { [NSApp stopModalWithCode:-1]; }
        break;
    }
    default: [window performClose:nil]; break;
    }
}

int rg_welcome_run(const char *heading, const char *subtitle, const char *recommended, const char *spectacle, const char *conflict, const char *cycles) {
    @autoreleasepool {
        rgEnsureApplication();
        RGWelcomeTarget *target = [[RGWelcomeTarget alloc] init];

        NSImage *icon = nil;
        if (@available(macOS 11.0, *)) {
            icon = [NSImage imageWithSystemSymbolName:@"rectangle.split.2x1" accessibilityDescription:nil];
            icon.template = YES;
        }
        NSButton *recommendedButton = rgWelcomeButton(rgText(recommended), target, @selector(recommended:), YES);
        if (icon) {
            recommendedButton.image = icon;
            recommendedButton.imagePosition = NSImageLeading;
        }
        NSButton *spectacleButton = rgWelcomeButton(rgText(spectacle), target, @selector(spectacle:), NO);

        NSTextField *headingLabel = [NSTextField labelWithString:rgText(heading)];
        headingLabel.font = [NSFont systemFontOfSize:26 weight:NSFontWeightBold];
        headingLabel.alignment = NSTextAlignmentCenter;
        NSTextField *subtitleLabel = rgWelcomeText(rgText(subtitle), [NSFont systemFontOfSize:13], 332);
        NSTextField *conflictLabel = rgWelcomeText(rgText(conflict), [NSFont systemFontOfSize:10], 332);
        NSTextField *cyclesLabel = rgWelcomeText(rgText(cycles), [NSFont systemFontOfSize:10], 332);

        NSStackView *buttons = [NSStackView stackViewWithViews:@[recommendedButton, spectacleButton]];
        buttons.orientation = NSUserInterfaceLayoutOrientationVertical;
        buttons.alignment = NSLayoutAttributeCenterX;
        buttons.spacing = 10;
        buttons.edgeInsets = NSEdgeInsetsMake(8, 0, 8, 0);

        NSStackView *captions = [NSStackView stackViewWithViews:@[conflictLabel, cyclesLabel]];
        captions.orientation = NSUserInterfaceLayoutOrientationVertical;
        captions.alignment = NSLayoutAttributeCenterX;
        captions.spacing = 8;

        NSStackView *root = [NSStackView stackViewWithViews:@[headingLabel, subtitleLabel, buttons, captions]];
        root.orientation = NSUserInterfaceLayoutOrientationVertical;
        root.alignment = NSLayoutAttributeCenterX;
        root.spacing = 16;
        root.edgeInsets = NSEdgeInsetsMake(24, 24, 24, 24);
        NSSize fit = root.fittingSize;
        root.frame = NSMakeRect(0, 0, 380, fit.height);

        NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, 380, fit.height)
                                                       styleMask:(NSWindowStyleMaskTitled | NSWindowStyleMaskClosable)
                                                         backing:NSBackingStoreBuffered
                                                           defer:NO];
        window.releasedWhenClosed = NO;
        window.titleVisibility = NSWindowTitleHidden;
        window.titlebarAppearsTransparent = YES;
        window.delegate = target;
        window.contentView = root;
        [window center];

        [NSApp activateIgnoringOtherApps:YES];
        [window makeKeyAndOrderFront:nil];
        NSTimer *testTimer = nil;
        if (rgWelcomeTestPress >= 0) {
            int press = rgWelcomeTestPress;
            rgWelcomeTestPress = -1;
            NSString *headingText = headingLabel.stringValue;
            testTimer = [NSTimer timerWithTimeInterval:rgWelcomeTestDelay repeats:NO block:^(NSTimer *timer) {
                rgWelcomeTestRecord(window, recommendedButton, spectacleButton, headingText);
                rgWelcomeTestPressNow(press, window, recommendedButton, spectacleButton);
            }];
            [[NSRunLoop currentRunLoop] addTimer:testTimer forMode:NSModalPanelRunLoopMode];
        }
        NSInteger response = [NSApp runModalForWindow:window];
        [testTimer invalidate];
        window.delegate = nil;
        [window orderOut:nil];
        [window release];
        [target release];

        if (response == RG_WELCOME_RECOMMENDED) { return 1; }
        if (response == RG_WELCOME_SPECTACLE) { return 2; }
        return 0;
    }
}
