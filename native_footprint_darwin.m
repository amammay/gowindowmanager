#include "native_darwin_internal.h"

// Drag-snap preview footprint. A port of upstream FootprintWindow: a borderless,
// non-activating panel with a fill, a border, and fades on show and hide. With
// footprintBlur it holds a blurred material (an NSVisualEffectView behind the
// window) tinted by the fill, and a shadow drawn outside the zone; the panel is
// then larger than the zone by the shadow's padding on each side.
//
// During a geometry transition the panel stays fixed on the destination
// display. The timer updates the zone, material, border and shadow together.
// Accessibility is read on each show. A change of system appearance
// re-applies the look at once.
//
// Frames are in the flipped, top-left-origin space of rg_displays. The panel uses
// Cocoa's bottom-left space, so each frame is converted with convert, which is its
// own inverse: the map sends a flipped top edge to top minus the maximum edge in
// both directions.
//
// The listener does not run an NSApp event loop; it pumps Carbon events in
// rg_hotkeys_next. Core Animation runs on the window server, and a fade's
// completion runs when the main thread's run loop turns, which the pump does. Each
// show and hide calls displayIfNeeded and flushes the core animation transaction
// to put the frame on screen now.

// footprintShadowPadding is FootprintStyle.shadowPadding: the margin around the
// zone that the blur's shadow needs, on each side.
static const CGFloat footprintShadowPadding = 96;
// footprintShadowRadius and footprintShadowOffsetY are FootprintStyle's shadow.
static const CGFloat footprintShadowRadius = 32;
static const CGFloat footprintShadowOffsetY = -8;

// RGFootprintPanel ignores the screen constraint, as upstream's FootprintWindow
// overrides constrainFrameRect, so the footprint sits exactly on the zone even
// when it reaches a screen edge.
@implementation RGFootprintPanel
- (NSRect)constrainFrameRect:(NSRect)frameRect toScreen:(NSScreen *)screen {
    return frameRect;
}
@end

static void footprintApplyLook(void);

// RGFootprintRootView is the panel's content view. It applies the look again when
// the effective appearance changes, as upstream's FootprintContentView does.
@implementation RGFootprintRootView
- (void)viewDidChangeEffectiveAppearance {
    [super viewDidChangeEffectiveAppearance];
    footprintApplyLook();
}
@end

RGFootprintPanel *footprintPanel = nil;
// footprintRoot's layer opacity is the footprint's alpha, which the fades animate.
RGFootprintRootView *footprintRoot = nil;
// footprintShadowView's container is masked to the outside of the zone.
NSView *footprintShadowView = nil;
static CALayer *footprintShadowContainer = nil;
static CAShapeLayer *footprintCutout = nil;
static CALayer *footprintShadow = nil;
// footprintSurface is the zone, clipped to the rounded corners. It holds the
// material and the decoration.
static NSView *footprintSurface = nil;
NSVisualEffectView *footprintEffect = nil;
CAShapeLayer *footprintDecoration = nil;
// footprintLastStyle is the style of the latest show, which the look is applied from.
static RGFootprintStyle footprintLastStyle;
static bool footprintHasStyle = false;
// footprintShowing is true from a show until the next hide. footprintGeneration
// counts the shows and hides, so a fade-out that finishes after a newer show or
// hide does not order the panel out.
static bool footprintShowing = false;
static bool footprintHolding = false;
static unsigned long footprintGeneration = 0;
static NSTimer *footprintGeometryTimer = nil;
static NSRect footprintDisplayedZone;
static uint32_t footprintDisplayID = 0;

// footprintCornerRadius matches FootprintStyle.cornerRadius: 16 on macOS 26 and
// later, and 10 before.
static CGFloat footprintCornerRadius(void) {
    if (@available(macOS 26.0, *)) { return 16; }
    return 10;
}

// rgEnsureApplication makes NSApplication exist and, for a plain command
// line process, sets the Accessory policy so that no Dock icon appears. The
// footprint panel and the menu bar status item both need it. A plain
// process reports Prohibited after sharedApplication, which hides windows from
// the Dock and from activation the same way Accessory does, so the policy is
// changed only from Prohibited. Any other policy, set by a bundled host, is left
// alone. The application is never activated, so focus stays with the window the
// user is dragging.
void rgEnsureApplication(void) {
    NSApplication *app = [NSApplication sharedApplication];
    if ([app activationPolicy] == NSApplicationActivationPolicyProhibited) {
        [app setActivationPolicy:NSApplicationActivationPolicyAccessory];
    }
    static bool launched = false;
    if (!launched) { [app finishLaunching]; launched = true; }
}

static NSImage *footprintMaskImage(void) {
    CGFloat radius = footprintCornerRadius();
    NSImage *mask = [NSImage imageWithSize:NSMakeSize(radius * 2 + 1, radius * 2 + 1)
                                   flipped:NO
                            drawingHandler:^BOOL(NSRect rect) {
        [[NSColor whiteColor] setFill];
        [[NSBezierPath bezierPathWithRoundedRect:rect xRadius:radius yRadius:radius] fill];
        return YES;
    }];
    mask.capInsets = NSEdgeInsetsMake(radius, radius, radius, radius);
    mask.resizingMode = NSImageResizingModeStretch;
    return mask;
}

// footprintCreate builds the panel once. The panel is owned by the statics and
// released by rg_footprint_close. The root, the shadow view, the surface and the
// effect view are alloc'd here and released after they are added, so the view
// hierarchy owns them; the statics stay valid for as long as the panel does.
static void footprintCreate(NSRect initialFrame) {
    if (footprintPanel) { return; }
    rgEnsureApplication();
    RGFootprintPanel *panel = [[RGFootprintPanel alloc] initWithContentRect:initialFrame
                                                                  styleMask:(NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel)
                                                                    backing:NSBackingStoreBuffered
                                                                      defer:NO];
    panel.opaque = NO;
    panel.backgroundColor = [NSColor clearColor];
    panel.level = NSModalPanelWindowLevel;
    panel.hasShadow = NO;
    panel.ignoresMouseEvents = YES;
    panel.releasedWhenClosed = NO;
    panel.animationBehavior = NSWindowAnimationBehaviorNone;
    panel.collectionBehavior = NSWindowCollectionBehaviorTransient | NSWindowCollectionBehaviorIgnoresCycle;

    RGFootprintRootView *root = [[RGFootprintRootView alloc] initWithFrame:NSZeroRect];
    root.wantsLayer = YES;
    // Hidden until the first show fades it in.
    root.layer.opacity = 0;

    NSView *shadowView = [[NSView alloc] initWithFrame:NSZeroRect];
    shadowView.wantsLayer = YES;
    CALayer *container = [CALayer layer];
    CAShapeLayer *cutout = [CAShapeLayer layer];
    // The cutout keeps the shadow outside the zone and clears its interior, so a
    // translucent tint shows no shadow through it.
    cutout.fillRule = kCAFillRuleEvenOdd;
    container.mask = cutout;
    CALayer *shadow = [CALayer layer];
    shadow.shadowColor = [NSColor blackColor].CGColor;
    shadow.shadowRadius = footprintShadowRadius;
    shadow.shadowOffset = CGSizeMake(0, footprintShadowOffsetY);
    [container addSublayer:shadow];
    [shadowView.layer addSublayer:container];

    NSVisualEffectView *effect = [[NSVisualEffectView alloc] initWithFrame:NSZeroRect];
    effect.material = NSVisualEffectMaterialFullScreenUI;
    effect.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    effect.state = NSVisualEffectStateActive;
    // AppKit's effect view is drawn outside the surface's own corner clip, so the
    // rounded corners are a mask image, as upstream sets it.
    effect.maskImage = footprintMaskImage();

    NSView *surface = [[NSView alloc] initWithFrame:NSZeroRect];
    surface.wantsLayer = YES;
    surface.layer.cornerRadius = footprintCornerRadius();
    surface.layer.masksToBounds = YES;
    [surface addSubview:effect];
    CAShapeLayer *decoration = [CAShapeLayer layer];
    // AppKit attaches the effect view's backing layer above the existing sublayers,
    // so the decoration is raised above it, as upstream does.
    decoration.zPosition = 1;
    [surface.layer addSublayer:decoration];

    [root addSubview:shadowView];
    [root addSubview:surface];
    panel.contentView = root;

    footprintPanel = panel;
    footprintRoot = root;
    footprintShadowView = shadowView;
    footprintShadowContainer = container;
    footprintCutout = cutout;
    footprintShadow = shadow;
    footprintSurface = surface;
    footprintEffect = effect;
    footprintDecoration = decoration;
    [root release];
    [shadowView release];
    [surface release];
    [effect release];
}

// footprintAppearance maps blurAppearance to the panel's appearance: nil for the
// system, which the panel then inherits.
static NSAppearance *footprintAppearance(int mode) {
    switch (mode) {
    case 1: return [NSAppearance appearanceNamed:NSAppearanceNameAqua];
    case 2: return [NSAppearance appearanceNamed:NSAppearanceNameDarkAqua];
    default: return nil;
    }
}

// footprintIsDark reports whether the panel's effective appearance is dark.
static BOOL footprintIsDark(void) {
    NSAppearanceName name = [footprintRoot.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
    return [name isEqualToString:NSAppearanceNameDarkAqua];
}

// footprintFillColor is the fill of a style color. Its alpha is the tint.
static CGColorRef footprintFillColor(RGFootprintColor c) {
    return [NSColor colorWithRed:c.red green:c.green blue:c.blue alpha:c.alpha].CGColor;
}

// footprintStrokeColor is the border of a style color, in sRGB as upstream's
// borderColor(isDark:) is.
static CGColorRef footprintStrokeColor(RGFootprintColor c) {
    return [NSColor colorWithSRGBRed:c.red green:c.green blue:c.blue alpha:c.alpha].CGColor;
}

// footprintApplyLook sets the fill, border and shadow of the latest style for the
// appearance the panel has now. It runs on each show and when the system
// appearance changes.
static void footprintApplyLook(void) {
    if (!footprintPanel || !footprintHasStyle) { return; }
    int index = footprintIsDark() ? 1 : 0;
    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    footprintDecoration.fillColor = footprintFillColor(footprintLastStyle.fill[index]);
    footprintDecoration.strokeColor = footprintStrokeColor(footprintLastStyle.border[index]);
    footprintDecoration.lineWidth = footprintLastStyle.borderWidth;
    footprintShadow.shadowOpacity = footprintLastStyle.shadowOpacity[index];
    [CATransaction commit];
}

// footprintRoundedPath returns a rounded rectangle path, which the caller releases.
static CGPathRef footprintRoundedPath(CGRect rect, CGFloat radius) {
    CGFloat r = fmax(0, fmin(radius, fmin(rect.size.width, rect.size.height) / 2));
    return CGPathCreateWithRoundedRect(rect, r, r, NULL);
}

// footprintLayout sizes the panel's views and layers in root coordinates.
static void footprintLayout(NSRect local, NSSize hostSize, BOOL usesBlur, CGFloat borderWidth) {
    NSRect bounds = NSMakeRect(0, 0, hostSize.width, hostSize.height);
    NSRect surfaceBounds = NSMakeRect(0, 0, local.size.width, local.size.height);
    CGFloat radius = footprintCornerRadius();

    [CATransaction begin];
    [CATransaction setDisableActions:YES];
    footprintRoot.frame = bounds;
    footprintShadowView.frame = bounds;
    footprintShadowView.hidden = !usesBlur || footprintHolding;
    footprintSurface.frame = local;
    footprintSurface.layer.cornerRadius = radius;
    footprintEffect.frame = surfaceBounds;
    footprintEffect.hidden = !usesBlur;

    // The shadow is the zone's outline, with its interior cut out.
    CGRect shadowBounds = NSRectToCGRect(bounds);
    footprintShadowContainer.frame = shadowBounds;
    footprintShadow.frame = shadowBounds;
    CGPathRef outline = footprintRoundedPath(NSRectToCGRect(local), radius);
    footprintShadow.shadowPath = outline;
    footprintCutout.frame = shadowBounds;
    CGMutablePathRef cutout = CGPathCreateMutable();
    CGPathAddRect(cutout, NULL, shadowBounds);
    CGPathAddPath(cutout, NULL, outline);
    footprintCutout.path = cutout;
    CGPathRelease(cutout);
    CGPathRelease(outline);

    // The decoration is the surface's outline, inset by half the border so the
    // stroke lies inside the zone, as upstream's applyGeometry insets it.
    CGFloat inset = fmin(borderWidth / 2, fmin(local.size.width, local.size.height) / 2);
    CGRect decorationRect = CGRectInset(NSRectToCGRect(surfaceBounds), inset, inset);
    footprintDecoration.frame = NSRectToCGRect(surfaceBounds);
    CGPathRef decorationPath = footprintRoundedPath(decorationRect, radius - inset);
    footprintDecoration.path = decorationPath;
    CGPathRelease(decorationPath);
    [CATransaction commit];
}

static void footprintApplyGeometry(NSRect zone) {
    footprintDisplayedZone = zone;
    NSRect host = footprintPanel.frame;
    NSRect local = NSOffsetRect(zone, -NSMinX(host), -NSMinY(host));
    footprintLayout(local, host.size, footprintLastStyle.usesBlur, footprintLastStyle.borderWidth);
}

static void footprintStopGeometry(void) {
    [footprintGeometryTimer invalidate];
    footprintGeometryTimer = nil;
}

static void footprintStartGeometry(NSRect from, NSRect target, double duration, double rate) {
    RGRect startFrame = rgRectFromNS(from), targetFrame = rgRectFromNS(target);
    CFTimeInterval start = CACurrentMediaTime();
    footprintGeometryTimer = [NSTimer timerWithTimeInterval:1 / rate repeats:YES block:^(NSTimer *timer) {
        @autoreleasepool {
            double time = (CACurrentMediaTime() - start) / duration;
            if (time >= 1) {
                footprintApplyGeometry(target);
                footprintStopGeometry();
            } else {
                RGRect frame;
                rg_footprint_interpolate(startFrame, targetFrame, time, &frame);
                footprintApplyGeometry(NSMakeRect(frame.x, frame.y, frame.w, frame.h));
            }
            [footprintPanel displayIfNeeded];
            [CATransaction flush];
        }
    }];
    [NSRunLoop.mainRunLoop addTimer:footprintGeometryTimer forMode:NSRunLoopCommonModes];
}

// footprintFade animates the root's opacity to target over duration seconds, from
// where it is now, and calls completion when the animation has finished. A zero
// duration sets it at once and calls completion at once. A new fade replaces the
// one in progress.
static void footprintFade(CGFloat target, CGFloat duration, void (^completion)(void)) {
    CALayer *layer = footprintRoot.layer;
    CGFloat from = layer.presentationLayer ? layer.presentationLayer.opacity : layer.opacity;
    [layer removeAnimationForKey:@"footprintFade"];
    if (!(duration > 0)) {
        layer.opacity = target;
        if (completion) { completion(); }
        return;
    }
    CABasicAnimation *fade = [CABasicAnimation animationWithKeyPath:@"opacity"];
    fade.fromValue = @(from);
    fade.toValue = @(target);
    fade.duration = duration;
    [CATransaction begin];
    if (completion) { [CATransaction setCompletionBlock:completion]; }
    layer.opacity = target;
    [layer addAnimation:fade forKey:@"footprintFade"];
    [CATransaction commit];
}

void rg_footprint_show(double x, double y, double w, double h, RGFootprintStyle style) {
    @autoreleasepool {
        if (!(w > 0) || !(h > 0)) { rg_footprint_hide(); return; }
        NSArray<NSScreen *> *screens = [NSScreen screens];
        if (!screens.count) { rg_footprint_hide(); return; }
        CGFloat top = NSMaxY(screens[0].frame);
        RGRect zoneRect = convert(NSMakeRect(x, y, w, h), top);
        NSRect target = NSMakeRect(zoneRect.x, zoneRect.y, zoneRect.w, zoneRect.h);
        CGFloat pad = style.usesBlur ? footprintShadowPadding : 0;
        NSScreen *display = screens[0];
        CGFloat bestArea = 0;
        for (NSScreen *screen in screens) {
            NSRect overlap = NSIntersectionRect(screen.frame, target);
            CGFloat area = overlap.size.width * overlap.size.height;
            if (area > bestArea) {
                bestArea = area;
                display = screen;
            }
        }
        uint32_t displayID = [display.deviceDescription[@"NSScreenNumber"] unsignedIntValue];
        if (style.animationSeconds > 0 && footprintPanel && footprintDisplayID != displayID) {
            // A transient window can keep its old display's Space. Start the
            // new panel on the destination display.
            rg_footprint_close();
        }
        footprintStopGeometry();
        CALayer *layer = footprintRoot.layer;
        bool fresh = !footprintPanel.isVisible || (layer.presentationLayer ?: layer).opacity == 0;
        NSRect from = target;
        if (style.animationSeconds > 0) {
            RGRect start = style.animationStart;
            if (!fresh) {
                from = footprintDisplayedZone;
            } else if (start.w > 0 && start.h > 0) {
                RGRect converted = convert(NSMakeRect(start.x, start.y, start.w, start.h), top);
                from = NSMakeRect(converted.x, converted.y, converted.w, converted.h);
            }
        }
        bool animating = !NSEqualRects(from, target);
        NSRect host = animating ? NSUnionRect(display.frame, NSUnionRect(from, target)) : target;
        host = NSInsetRect(host, -pad, -pad);
        footprintCreate(host);
        footprintDisplayID = displayID;

        // A show cancels a hide that is still fading out.
        footprintGeneration++;
        footprintShowing = true;
        footprintHolding = false;
        footprintPanel.level = NSModalPanelWindowLevel;
        footprintLastStyle = style;
        footprintHasStyle = true;
        footprintPanel.appearance = style.usesBlur ? footprintAppearance(style.blurAppearance) : nil;
        [footprintPanel setFrame:host display:NO];
        footprintApplyGeometry(from);
        footprintApplyLook();
        footprintFade(style.alpha, style.fadeIn, nil);
        [footprintPanel orderFrontRegardless];
        [footprintPanel displayIfNeeded];
        [CATransaction flush];
        if (animating) {
            footprintStartGeometry(from, target, style.animationSeconds, fmax(60, display.maximumFramesPerSecond));
        }
    }
}

bool rg_footprint_hold(uint32_t windowID) {
    @autoreleasepool {
        if (!windowID || !footprintShowing || !footprintPanel.isVisible || !footprintLastStyle.usesBlur) {
            return false;
        }
        CFArrayRef list = CGWindowListCopyWindowInfo(kCGWindowListOptionIncludingWindow, (CGWindowID)windowID);
        NSDictionary *target = [(NSArray *)list firstObject];
        NSNumber *level = target[(NSString *)kCGWindowLayer];
        if (level != nil) {
            footprintHolding = true;
            footprintShadowView.hidden = YES;
            footprintPanel.level = level.integerValue;
            [footprintPanel orderWindow:NSWindowBelow relativeTo:(NSInteger)windowID];
            [CATransaction flush];
        }
        bool held = level != nil;
        if (list != NULL) { CFRelease(list); }
        return held;
    }
}

void rg_footprint_hide(void) {
    @autoreleasepool {
        if (!footprintPanel) { return; }
        footprintStopGeometry();
        footprintShowing = false;
        double fadeOut = footprintHolding ? 0 : footprintLastStyle.fadeOut;
        footprintHolding = false;
        footprintGeneration++;
        if (!footprintPanel.isVisible) {
            footprintFade(0, 0, nil);
            [CATransaction flush];
            return;
        }
        unsigned long generation = footprintGeneration;
        footprintFade(0, fadeOut, ^{
            // Order out only if no show has come since this hide began.
            if (generation == footprintGeneration && !footprintShowing) {
                [footprintPanel orderOut:nil];
            }
        });
        [CATransaction flush];
    }
}

void rg_footprint_close(void) {
    @autoreleasepool {
        if (!footprintPanel) { return; }
        footprintStopGeometry();
        footprintShowing = false;
        footprintHolding = false;
        footprintGeneration++;
        [footprintRoot.layer removeAllAnimations];
        [footprintPanel orderOut:nil];
        [footprintPanel close];
        [footprintPanel release];
        footprintPanel = nil;
        footprintRoot = nil;
        footprintShadowView = nil;
        footprintShadowContainer = nil;
        footprintCutout = nil;
        footprintShadow = nil;
        footprintSurface = nil;
        footprintEffect = nil;
        footprintDecoration = nil;
        footprintHasStyle = false;
        [CATransaction flush];
    }
}

// rg_footprint_accessibility reads the display's reduce-motion and
// reduce-transparency flags from NSWorkspace.
void rg_footprint_accessibility(bool *reduceMotion, bool *reduceTransparency) {
    @autoreleasepool {
        NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
        if (reduceMotion) { *reduceMotion = workspace.accessibilityDisplayShouldReduceMotion; }
        if (reduceTransparency) { *reduceTransparency = workspace.accessibilityDisplayShouldReduceTransparency; }
    }
}

// rg_footprint_window_id writes the window number of the overlay when it exists.
int rg_footprint_window_id(uint32_t *windowID) {
    @autoreleasepool {
        if (!windowID || !footprintPanel) { return 0; }
        *windowID = (uint32_t)footprintPanel.windowNumber;
        return 1;
    }
}

void rg_haptic_alignment(void) {
    @autoreleasepool {
        [[NSHapticFeedbackManager defaultPerformer] performFeedbackPattern:NSHapticFeedbackPatternAlignment
                                                           performanceTime:NSHapticFeedbackPerformanceTimeNow];
    }
}
