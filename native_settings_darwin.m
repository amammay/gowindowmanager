#include "native_darwin_internal.h"

// Settings window (listen --menu-bar, settings_window.go). Go builds the model, a
// JSON object of tabs, each with toggle, popup, slider, number, choices, button,
// label and section rows, and this code
// only renders it: an NSTabViewController in toolbar style, as upstream's
// SettingsTabViewController, whose window title follows the selected tab. The
// window is created once and kept, so Settings… always brings the same window
// forward; closing it only orders it out. The selected tab is kept across
// openings, as upstream's static currentTab. A model with the same tabs and
// controls is applied in place; one with others rebuilds the content.
//
// A user change is queued as the control ID and a string value ("true" or "false"
// for a toggle, the option value for a popup, the whole number for a slider or a
// number field, the checked values joined by commas for choices, and the chosen
// path or "" for a button), and Go drains the queue on the listener loop, writes
// the --config file, reloads, and sends the model again. A slider queues its value
// when the drag ends, as upstream's onEditingChanged commit does, and a number
// field when editing ends. A popup or button with a confirm entry asks in a sheet
// first, and a cancelled popup choice shows the selection again. A button with a
// panel runs an open panel (JSON files) or a save panel as a sheet, and queues
// only a chosen path. A hidden row stays in the structure and is only hidden, so
// a row that appears or goes away does not rebuild the tab. Each tab scrolls when
// it is taller than RG_SETTINGS_MAX_HEIGHT.
//
// A shortcut row is a recorder (RGSettingsRecorder) and a clear button. Clicking
// the recorder makes it the first responder and starts recording, which suspends
// the listener's registered shortcuts until it stops (rgHotkeysSuspend). The next
// key press in this window is queued as its virtual keycode and the Control,
// Option, Shift and Command bits of its modifier flags; Escape without modifiers
// cancels, and Delete without modifiers clears ("", as the clear button does).
// Recording stops on that press, on a click elsewhere in the window (RGSettingsWindow
// sees it, as most views do not take focus when clicked), and when the window stops
// being key or closes. Auto-repeats are ignored, so holding the Space or Return that
// started recording does not record it. Go maps and validates the chord; the recorder never
// registers anything.
#define RG_SETTINGS_QUEUE_CAPACITY 32
#define RG_SETTINGS_WIDTH 500.0
#define RG_SETTINGS_MAX_HEIGHT 620.0

// RGSettingsFlippedClipView keeps a tab's rows pinned to the top of its scroll view.
@interface RGSettingsFlippedClipView : NSClipView
@end
@implementation RGSettingsFlippedClipView
- (BOOL)isFlipped { return YES; }
@end

@interface RGSettingsTabController : NSTabViewController
@end

// RGSettingsWindow adds the window keys an accessory app has no menu for: Command-W
// closes the window, and Control-Tab and Control-Shift-Tab move between the tabs
// (the toolbar tabs have no key of their own). Escape is not handled here: upstream's
// settings window does not close on it, and a sheet or an open popup takes it first.
@interface RGSettingsWindow : NSWindow
@end

@interface RGSettingsTarget : NSObject
- (void)toggleChanged:(NSButton *)sender;
- (void)popupChanged:(NSPopUpButton *)sender;
- (void)sliderChanged:(NSSlider *)sender;
- (void)numberChanged:(NSTextField *)sender;
- (void)choiceChanged:(NSButton *)sender;
- (void)buttonClicked:(NSButton *)sender;
- (void)clearShortcut:(NSButton *)sender;
@end

@interface RGSettingsRecorder : NSButton
@property (nonatomic, copy) NSString *chord;
@property (nonatomic, copy) NSString *placeholder;
@property (nonatomic, copy) NSString *prompt;
@property (nonatomic, readonly) BOOL recording;
- (void)stopRecording;
- (void)showTitle;
- (void)pressed:(id)sender;
- (BOOL)record:(NSEvent *)event;
@end

static NSWindow *settingsWindow = nil;
static RGSettingsTabController *settingsTabs = nil;
static RGSettingsTarget *settingsTarget = nil;
// settingsSignature names the model's tabs and controls, so an update with the same
// structure is applied in place.
static NSString *settingsSignature = nil;
// settingsControls maps a control ID to its NSControl, settingsNotes to its caption,
// settingsValueLabels to a slider's value label, and settingsModelControls to the
// control's last model entry.
static NSMutableDictionary<NSString *, NSControl *> *settingsControls = nil;
static NSMutableDictionary<NSString *, NSTextField *> *settingsNotes = nil;
static NSMutableDictionary<NSString *, NSTextField *> *settingsValueLabels = nil;
static NSMutableDictionary<NSString *, NSDictionary *> *settingsModelControls = nil;
// settingsRows maps a control ID to its whole row, which a hidden entry hides, and
// settingsChoiceBoxes maps a choices control to its checkboxes in option order.
static NSMutableDictionary<NSString *, NSView *> *settingsRows = nil;
static NSMutableDictionary<NSString *, NSArray<NSButton *> *> *settingsChoiceBoxes = nil;
// settingsClearButtons maps a shortcut row to its clear button.
static NSMutableDictionary<NSString *, NSButton *> *settingsClearButtons = nil;
static NSMutableArray<NSTextField *> *settingsNotices = nil;
static NSString *settingsSelectedTab = nil;
static NSMutableArray<NSArray<NSString *> *> *settingsQueue = nil;
// settingsQuiet is set by a test: the window is then ordered behind other windows,
// and the process is not activated.
static BOOL settingsQuiet = NO;

static void rgSettingsFocusFirstControl(NSWindow *window);

static void rgSettingsQueue(NSString *controlID, NSString *value) {
    if (!settingsQueue) settingsQueue = [[NSMutableArray alloc] init];
    if (settingsQueue.count >= RG_SETTINGS_QUEUE_CAPACITY || !controlID || !value) return;
    [settingsQueue addObject:@[controlID, value]];
}

static NSString *rgSettingsString(id value) {
    return [value isKindOfClass:[NSString class]] ? value : @"";
}

static BOOL rgSettingsBool(id value) {
    return [value respondsToSelector:@selector(boolValue)] ? [value boolValue] : NO;
}

static double rgSettingsNumber(id value) {
    return [value respondsToSelector:@selector(doubleValue)] ? [value doubleValue] : 0;
}

static NSArray *rgSettingsArray(id value) {
    return [value isKindOfClass:[NSArray class]] ? value : @[];
}

static NSString *rgSettingsSliderText(double value, NSString *unit) {
    return unit.length ? [NSString stringWithFormat:@"%.0f %@", round(value), unit] : [NSString stringWithFormat:@"%.0f", round(value)];
}

static const NSEventModifierFlags rgRecorderModifierMask =
    NSEventModifierFlagControl | NSEventModifierFlagOption | NSEventModifierFlagShift | NSEventModifierFlagCommand;

// rgRecorderModifierText is the held modifiers as MASShortcut shows them.
static NSString *rgRecorderModifierText(NSEventModifierFlags flags) {
    NSMutableString *text = [NSMutableString string];
    if (flags & NSEventModifierFlagControl) [text appendString:@"⌃"];
    if (flags & NSEventModifierFlagOption) [text appendString:@"⌥"];
    if (flags & NSEventModifierFlagShift) [text appendString:@"⇧"];
    if (flags & NSEventModifierFlagCommand) [text appendString:@"⌘"];
    return text;
}

@implementation RGSettingsRecorder {
    BOOL _recording;
}

- (BOOL)recording { return _recording; }
- (BOOL)acceptsFirstResponder { return self.enabled; }
- (BOOL)canBecomeKeyView { return self.enabled; }

- (void)dealloc {
    [[NSNotificationCenter defaultCenter] removeObserver:self];
    if (_recording) rgHotkeysResume();
    [_chord release];
    [_placeholder release];
    [_prompt release];
    [super dealloc];
}

- (void)showTitle {
    if (_recording) return;
    self.title = self.chord.length ? self.chord : (self.placeholder ?: @"");
}

- (void)viewWillMoveToWindow:(NSWindow *)window {
    [self stopRecording];
    NSNotificationCenter *center = [NSNotificationCenter defaultCenter];
    [center removeObserver:self];
    if (window) {
        [center addObserver:self selector:@selector(windowStopped:) name:NSWindowDidResignKeyNotification object:window];
        [center addObserver:self selector:@selector(windowStopped:) name:NSWindowWillCloseNotification object:window];
    }
    [super viewWillMoveToWindow:window];
}

- (void)windowStopped:(NSNotification *)note {
    [self stopRecording];
}

- (void)startRecording {
    if (_recording || !self.enabled || !self.window) return;
    if (self.window.firstResponder != self && ![self.window makeFirstResponder:self]) return;
    _recording = YES;
    rgHotkeysSuspend();
    self.title = self.prompt ?: @"";
}

- (void)stopRecording {
    if (!_recording) return;
    _recording = NO;
    rgHotkeysResume();
    [self showTitle];
}

- (void)setEnabled:(BOOL)enabled {
    if (!enabled) [self stopRecording];
    [super setEnabled:enabled];
}

- (void)mouseDown:(NSEvent *)event {
    if (_recording) {
        [self stopRecording];
        return;
    }
    [self startRecording];
}

- (BOOL)resignFirstResponder {
    [self stopRecording];
    return [super resignFirstResponder];
}

// record takes one key press while recording and reports whether it used it.
- (BOOL)record:(NSEvent *)event {
    if (!_recording || event.type != NSEventTypeKeyDown || self.window.firstResponder != self) return NO;
    if (event.isARepeat) return YES;
    NSEventModifierFlags flags = event.modifierFlags & rgRecorderModifierMask;
    unsigned short code = event.keyCode;
    if (flags == 0 && code == 53) {
        [self stopRecording];
        return YES;
    }
    NSString *value = (flags == 0 && (code == 51 || code == 117))
        ? @""
        : [NSString stringWithFormat:@"%u %lu", (unsigned)code, (unsigned long)flags];
    NSString *controlID = [[self.identifier copy] autorelease];
    [self stopRecording];
    rgSettingsQueue(controlID, value);
    return YES;
}

- (void)keyDown:(NSEvent *)event {
    if ([self record:event]) return;
    // Space or Return starts recording from the keyboard, as a click does.
    if (!_recording && !event.isARepeat && (event.keyCode == 49 || event.keyCode == 36) && (event.modifierFlags & rgRecorderModifierMask) == 0) {
        [self startRecording];
        return;
    }
    [super keyDown:event];
}

// Chords with Command reach the window's views as key equivalents before keyDown;
// while recording they are recorded instead of running a menu item or a button.
- (BOOL)performKeyEquivalent:(NSEvent *)event {
    if ([self record:event]) return YES;
    return [super performKeyEquivalent:event];
}

- (void)flagsChanged:(NSEvent *)event {
    if (_recording) {
        NSString *held = rgRecorderModifierText(event.modifierFlags & rgRecorderModifierMask);
        self.title = held.length ? held : (self.prompt ?: @"");
        return;
    }
    [super flagsChanged:event];
}

// pressed is the button's action, which an Accessibility press or performClick
// sends: it starts recording, or stops it, as a click does.
- (void)pressed:(id)sender {
    if (_recording) {
        [self stopRecording];
    } else {
        [self startRecording];
    }
}
@end

// rgSettingsFit sizes the window to the selected tab's content, keeping its top
// edge, as upstream's tab controller resizes to each tab.
static void rgSettingsFit(BOOL animate) {
    NSTabViewItem *item = settingsTabs.tabView.selectedTabViewItem;
    if (!settingsWindow || !item) return;
    NSSize content = item.viewController.preferredContentSize;
    if (content.height <= 0) return;
    NSRect frame = settingsWindow.frame;
    NSRect next = [settingsWindow frameRectForContentRect:NSMakeRect(0, 0, content.width, content.height)];
    next.origin.x = frame.origin.x;
    next.origin.y = NSMaxY(frame) - next.size.height;
    if (NSEqualRects(next, frame)) return;
    [settingsWindow setFrame:next display:YES animate:animate && settingsWindow.visible];
}

@implementation RGSettingsTabController
- (void)tabView:(NSTabView *)tabView didSelectTabViewItem:(NSTabViewItem *)item {
    [super tabView:tabView didSelectTabViewItem:item];
    [settingsSelectedTab release];
    settingsSelectedTab = [item.identifier copy];
    self.view.window.title = item.label;
    rgSettingsFit(YES);
    rgSettingsFocusFirstControl(self.view.window);
}
@end

@implementation RGSettingsWindow
- (void)sendEvent:(NSEvent *)event {
    // A click anywhere but on the recording recorder ends its recording. A click on
    // the recorder itself reaches its mouseDown:, which stops it.
    if ((event.type == NSEventTypeLeftMouseDown || event.type == NSEventTypeRightMouseDown) &&
        [self.firstResponder isKindOfClass:[RGSettingsRecorder class]] &&
        [self.contentView.superview hitTest:event.locationInWindow] != self.firstResponder) {
        [(RGSettingsRecorder *)self.firstResponder stopRecording];
    }
    [super sendEvent:event];
}

- (BOOL)performKeyEquivalent:(NSEvent *)event {
    // A recorder that is recording takes every chord, Command-W and Control-Tab too.
    if ([self.firstResponder isKindOfClass:[RGSettingsRecorder class]] && [(RGSettingsRecorder *)self.firstResponder record:event]) return YES;
    if (event.type == NSEventTypeKeyDown) {
        NSEventModifierFlags flags = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask & ~(NSEventModifierFlagCapsLock | NSEventModifierFlagNumericPad | NSEventModifierFlagFunction);
        NSString *key = event.charactersIgnoringModifiers.lowercaseString;
        if (flags == NSEventModifierFlagCommand && [key isEqualToString:@"w"]) {
            [self performClose:nil];
            return YES;
        }
        BOOL controlTab = (flags & ~NSEventModifierFlagShift) == NSEventModifierFlagControl && event.keyCode == 48;
        NSTabViewController *tabs = [self.contentViewController isKindOfClass:[NSTabViewController class]] ? (NSTabViewController *)self.contentViewController : nil;
        if (controlTab && tabs.tabViewItems.count > 1) {
            NSInteger count = (NSInteger)tabs.tabViewItems.count;
            NSInteger step = (flags & NSEventModifierFlagShift) ? -1 : 1;
            tabs.selectedTabViewItemIndex = (tabs.selectedTabViewItemIndex + step + count) % count;
            return YES;
        }
    }
    return [super performKeyEquivalent:event];
}
@end

// rgSettingsFirstKeyControl returns the first visible, enabled control under view in
// reading order, or nil.
static NSView *rgSettingsFirstKeyControl(NSView *view) {
    if (view.hidden) return nil;
    if ([view isKindOfClass:[NSControl class]] && ((NSControl *)view).enabled && view.acceptsFirstResponder && ![view isKindOfClass:[NSTextField class]]) return view;
    for (NSView *child in view.subviews) {
        NSView *found = rgSettingsFirstKeyControl(child);
        if (found) return found;
    }
    return nil;
}

// rgSettingsFocusFirstControl makes the selected tab's first control the window's
// initial first responder, where Tab starts. It also takes focus when nothing in the
// window has it yet, so a keyboard user can start at once.
static void rgSettingsFocusFirstControl(NSWindow *window) {
    NSView *root = settingsTabs.tabView.selectedTabViewItem.viewController.view;
    NSView *first = root ? rgSettingsFirstKeyControl(root) : nil;
    if (!window || !first) return;
    window.initialFirstResponder = first;
    NSResponder *current = window.firstResponder;
    BOOL inContent = [current isKindOfClass:[NSView class]] && [(NSView *)current isDescendantOf:root];
    if (!inContent) [window makeFirstResponder:first];
}

@implementation RGSettingsTarget
- (NSString *)controlID:(NSControl *)control {
    return control.identifier;
}

- (void)toggleChanged:(NSButton *)sender {
    rgSettingsQueue([self controlID:sender], sender.state == NSControlStateValueOn ? @"true" : @"false");
}

// selectModelValueOf shows the model's selection again in popup.
- (void)selectModelValueOf:(NSPopUpButton *)popup {
    NSString *selected = rgSettingsString(settingsModelControls[popup.identifier][@"selected"]);
    for (NSMenuItem *item in popup.itemArray) {
        if ([item.representedObject isEqual:selected]) { [popup selectItem:item]; return; }
    }
}

- (void)popupChanged:(NSPopUpButton *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    NSString *value = sender.selectedItem.representedObject;
    if (!value || [value isEqual:rgSettingsString(model[@"selected"])]) return;
    NSDictionary *confirm = [model[@"confirm"] isKindOfClass:[NSDictionary class]] ? model[@"confirm"] : nil;
    if (!confirm || !sender.window) {
        rgSettingsQueue(controlID, value);
        return;
    }
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = rgSettingsString(confirm[@"message"]);
    alert.informativeText = rgSettingsString(confirm[@"info"]);
    [alert addButtonWithTitle:rgSettingsString(confirm[@"ok"])];
    [alert addButtonWithTitle:rgSettingsString(confirm[@"cancel"])];
    NSString *chosen = [[value copy] autorelease];
    [alert beginSheetModalForWindow:sender.window completionHandler:^(NSModalResponse response) {
        if (response == NSAlertFirstButtonReturn) {
            rgSettingsQueue(controlID, chosen);
        } else {
            [self selectModelValueOf:sender];
        }
    }];
}

- (void)sliderChanged:(NSSlider *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    settingsValueLabels[controlID].stringValue = rgSettingsSliderText(sender.doubleValue, rgSettingsString(model[@"unit"]));
    // A drag reports every step; only its end, or a change from the keyboard or
    // Accessibility, is a commit.
    NSEventType type = NSApp.currentEvent ? NSApp.currentEvent.type : NSEventTypeApplicationDefined;
    if (type == NSEventTypeLeftMouseDragged || type == NSEventTypeLeftMouseDown) return;
    rgSettingsQueue(controlID, [NSString stringWithFormat:@"%.0f", round(sender.doubleValue)]);
}

- (void)numberChanged:(NSTextField *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    NSString *text = [sender.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceCharacterSet]];
    if (text.length == 0) {
        sender.doubleValue = rgSettingsNumber(model[@"number"]);
        return;
    }
    double value = round(text.doubleValue);
    if (value == round(rgSettingsNumber(model[@"number"]))) return;
    rgSettingsQueue(controlID, [NSString stringWithFormat:@"%.0f", value]);
}

- (void)choiceChanged:(NSButton *)sender {
    NSString *controlID = [self controlID:sender];
    NSArray *options = rgSettingsArray(settingsModelControls[controlID][@"options"]);
    NSArray<NSButton *> *boxes = settingsChoiceBoxes[controlID];
    NSMutableArray<NSString *> *values = [NSMutableArray array];
    for (NSUInteger i = 0; i < boxes.count && i < options.count; i++) {
        if (boxes[i].state == NSControlStateValueOn && [options[i] isKindOfClass:[NSDictionary class]]) {
            [values addObject:rgSettingsString(options[i][@"value"])];
        }
    }
    rgSettingsQueue(controlID, [values componentsJoinedByString:@","]);
}

// runPanelFor runs the button's file panel as a sheet, or queues the click.
- (void)runPanelFor:(NSString *)controlID window:(NSWindow *)window {
    NSDictionary *model = settingsModelControls[controlID];
    NSString *panelKind = rgSettingsString(model[@"panel"]);
    NSSavePanel *panel = nil;
    if ([panelKind isEqualToString:@"open"]) {
        NSOpenPanel *open = [NSOpenPanel openPanel];
        open.canChooseDirectories = NO;
        open.allowsMultipleSelection = NO;
        panel = open;
    } else if ([panelKind isEqualToString:@"save"]) {
        panel = [NSSavePanel savePanel];
        panel.nameFieldStringValue = rgSettingsString(model[@"fileName"]);
    } else {
        rgSettingsQueue(controlID, @"");
        return;
    }
    NSString *dir = rgSettingsString(model[@"dir"]);
    if (dir.length) panel.directoryURL = [NSURL fileURLWithPath:dir isDirectory:YES];
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
    panel.allowedFileTypes = @[@"json"];
#pragma clang diagnostic pop
    NSString *queuedID = [[controlID copy] autorelease];
    void (^done)(NSModalResponse) = ^(NSModalResponse response) {
        if (response == NSModalResponseOK && panel.URL.path.length) rgSettingsQueue(queuedID, panel.URL.path);
    };
    if (window) {
        [panel beginSheetModalForWindow:window completionHandler:done];
    } else {
        done([panel runModal]);
    }
}

- (void)clearShortcut:(NSButton *)sender {
    rgSettingsQueue([self controlID:sender], @"");
}

- (void)buttonClicked:(NSButton *)sender {
    NSString *controlID = [self controlID:sender];
    NSDictionary *model = settingsModelControls[controlID];
    NSDictionary *confirm = [model[@"confirm"] isKindOfClass:[NSDictionary class]] ? model[@"confirm"] : nil;
    NSWindow *window = sender.window;
    if (!confirm || !window) {
        [self runPanelFor:controlID window:window];
        return;
    }
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = rgSettingsString(confirm[@"message"]);
    alert.informativeText = rgSettingsString(confirm[@"info"]);
    [alert addButtonWithTitle:rgSettingsString(confirm[@"ok"])];
    [alert addButtonWithTitle:rgSettingsString(confirm[@"cancel"])];
    NSString *queuedID = [[controlID copy] autorelease];
    [alert beginSheetModalForWindow:window completionHandler:^(NSModalResponse response) {
        if (response != NSAlertFirstButtonReturn) return;
        // The alert's sheet is still closing; the panel's sheet follows it.
        dispatch_async(dispatch_get_main_queue(), ^{ [self runPanelFor:queuedID window:window]; });
    }];
}

@end

static NSTextField *rgSettingsCaption(NSString *text) {
    NSTextField *label = [NSTextField wrappingLabelWithString:text ?: @""];
    label.font = [NSFont systemFontOfSize:[NSFont smallSystemFontSize]];
    label.textColor = [NSColor secondaryLabelColor];
    label.preferredMaxLayoutWidth = RG_SETTINGS_WIDTH - 60;
    return label;
}

// rgSettingsApplyControl shows one model entry in its control.
static void rgSettingsApplyControl(NSDictionary *control) {
    NSString *controlID = rgSettingsString(control[@"id"]);
    NSView *rowView = settingsRows[controlID];
    if (!rowView) return;
    NSDictionary *previous = [[settingsModelControls[controlID] retain] autorelease];
    settingsModelControls[controlID] = control;
    rowView.hidden = rgSettingsBool(control[@"hidden"]);
    BOOL enabled = rgSettingsBool(control[@"enabled"]);
    NSString *kind = rgSettingsString(control[@"kind"]);
    if ([kind isEqualToString:@"choices"]) {
        NSArray *options = rgSettingsArray(control[@"options"]);
        NSArray *values = rgSettingsArray(control[@"values"]);
        NSArray<NSButton *> *boxes = settingsChoiceBoxes[controlID];
        for (NSUInteger i = 0; i < boxes.count; i++) {
            NSDictionary *option = i < options.count && [options[i] isKindOfClass:[NSDictionary class]] ? options[i] : @{};
            boxes[i].title = rgSettingsString(option[@"title"]);
            boxes[i].accessibilityLabel = [NSString stringWithFormat:@"%@: %@", rgSettingsString(control[@"title"]), boxes[i].title];
            boxes[i].state = [values containsObject:rgSettingsString(option[@"value"])] ? NSControlStateValueOn : NSControlStateValueOff;
            boxes[i].enabled = enabled;
        }
    }
    NSControl *view = settingsControls[controlID];
    view.enabled = enabled;
    if ([kind isEqualToString:@"label"]) {
        settingsValueLabels[controlID].stringValue = rgSettingsString(control[@"text"]);
    } else if ([kind isEqualToString:@"number"]) {
        NSTextField *field = (NSTextField *)view;
        NSNumberFormatter *formatter = field.formatter;
        formatter.minimum = @(rgSettingsNumber(control[@"min"]));
        formatter.maximum = @(rgSettingsNumber(control[@"max"]));
        // A field with typed text not sent yet keeps it; otherwise it shows the model,
        // also while it has focus, so a converted value replaces the one sent.
        NSString *typed = field.currentEditor ? field.currentEditor.string : field.stringValue;
        BOOL unsent = field.currentEditor && typed.doubleValue != round(rgSettingsNumber(previous[@"number"]));
        if (!unsent) field.doubleValue = round(rgSettingsNumber(control[@"number"]));
        settingsValueLabels[controlID].stringValue = rgSettingsString(control[@"unit"]);
    } else if ([kind isEqualToString:@"toggle"]) {
        ((NSButton *)view).state = rgSettingsBool(control[@"on"]) ? NSControlStateValueOn : NSControlStateValueOff;
    } else if ([kind isEqualToString:@"popup"]) {
        NSPopUpButton *popup = (NSPopUpButton *)view;
        [popup removeAllItems];
        NSString *selected = rgSettingsString(control[@"selected"]);
        for (id option in rgSettingsArray(control[@"options"])) {
            if (![option isKindOfClass:[NSDictionary class]]) continue;
            NSMenuItem *item = [[[NSMenuItem alloc] initWithTitle:rgSettingsString(option[@"title"]) action:nil keyEquivalent:@""] autorelease];
            item.representedObject = rgSettingsString(option[@"value"]);
            item.enabled = !rgSettingsBool(option[@"disabled"]);
            [popup.menu addItem:item];
            if ([item.representedObject isEqual:selected]) [popup selectItem:item];
        }
    } else if ([kind isEqualToString:@"shortcut"]) {
        RGSettingsRecorder *recorder = (RGSettingsRecorder *)view;
        recorder.chord = rgSettingsString(control[@"text"]);
        recorder.placeholder = rgSettingsString(control[@"placeholder"]);
        recorder.prompt = rgSettingsString(control[@"prompt"]);
        [recorder showTitle];
        NSButton *clear = settingsClearButtons[controlID];
        clear.hidden = recorder.chord.length == 0;
        clear.enabled = enabled;
    } else if ([kind isEqualToString:@"slider"]) {
        NSSlider *slider = (NSSlider *)view;
        slider.minValue = rgSettingsNumber(control[@"min"]);
        slider.maxValue = rgSettingsNumber(control[@"max"]);
        slider.doubleValue = rgSettingsNumber(control[@"number"]);
        settingsValueLabels[controlID].stringValue = rgSettingsSliderText(slider.doubleValue, rgSettingsString(control[@"unit"]));
    }
    NSTextField *note = settingsNotes[controlID];
    NSString *noteText = rgSettingsString(control[@"note"]);
    note.stringValue = noteText;
    note.hidden = noteText.length == 0;
}

// rgSettingsRow builds one control's row and registers its views.
static NSView *rgSettingsRow(NSDictionary *control) {
    NSString *controlID = rgSettingsString(control[@"id"]);
    NSString *kind = rgSettingsString(control[@"kind"]);
    NSString *title = rgSettingsString(control[@"title"]);
    NSControl *view = nil;
    NSView *line = nil;
    if ([kind isEqualToString:@"toggle"]) {
        NSButton *box = [NSButton checkboxWithTitle:title target:settingsTarget action:@selector(toggleChanged:)];
        box.accessibilityLabel = title;
        view = box;
        line = box;
    } else if ([kind isEqualToString:@"popup"]) {
        NSPopUpButton *popup = [[[NSPopUpButton alloc] initWithFrame:NSZeroRect pullsDown:NO] autorelease];
        popup.autoenablesItems = NO;
        popup.target = settingsTarget;
        popup.action = @selector(popupChanged:);
        popup.accessibilityLabel = title;
        // Upstream's longest mode title is wider than the window, so the popup is
        // capped and truncates its title.
        [popup setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
        [popup.widthAnchor constraintLessThanOrEqualToConstant:280].active = YES;
        view = popup;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], popup]];
    } else if ([kind isEqualToString:@"slider"]) {
        NSSlider *slider = [NSSlider sliderWithValue:0 minValue:0 maxValue:1 target:settingsTarget action:@selector(sliderChanged:)];
        slider.continuous = YES;
        slider.accessibilityLabel = title;
        [slider.widthAnchor constraintEqualToConstant:200].active = YES;
        NSTextField *value = [NSTextField labelWithString:@""];
        value.alignment = NSTextAlignmentRight;
        value.accessibilityElement = NO;
        [value.widthAnchor constraintEqualToConstant:50].active = YES;
        settingsValueLabels[controlID] = value;
        view = slider;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], slider, value]];
    } else if ([kind isEqualToString:@"number"]) {
        NSTextField *field = [NSTextField textFieldWithString:@""];
        NSNumberFormatter *formatter = [[[NSNumberFormatter alloc] init] autorelease];
        formatter.allowsFloats = NO;
        formatter.usesGroupingSeparator = NO;
        field.formatter = formatter;
        field.alignment = NSTextAlignmentRight;
        field.target = settingsTarget;
        field.action = @selector(numberChanged:);
        field.cell.sendsActionOnEndEditing = YES;
        field.accessibilityLabel = title;
        [field.widthAnchor constraintEqualToConstant:80].active = YES;
        NSTextField *unit = [NSTextField labelWithString:@""];
        settingsValueLabels[controlID] = unit;
        view = field;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], field, unit]];
    } else if ([kind isEqualToString:@"shortcut"]) {
        RGSettingsRecorder *recorder = [[[RGSettingsRecorder alloc] initWithFrame:NSZeroRect] autorelease];
        recorder.bezelStyle = NSBezelStyleRounded;
        recorder.target = recorder;
        recorder.action = @selector(pressed:);
        recorder.accessibilityLabel = title;
        [recorder.widthAnchor constraintEqualToConstant:160].active = YES;
        NSButton *clear = [NSButton buttonWithTitle:@"" target:settingsTarget action:@selector(clearShortcut:)];
        clear.bordered = NO;
        if (@available(macOS 11.0, *)) {
            clear.image = [NSImage imageWithSystemSymbolName:@"xmark.circle.fill" accessibilityDescription:nil];
        } else {
            clear.title = @"×";
        }
        clear.imagePosition = NSImageOnly;
        clear.identifier = controlID;
        clear.accessibilityLabel = title;
        settingsClearButtons[controlID] = clear;
        NSTextField *label = [NSTextField labelWithString:title];
        label.lineBreakMode = NSLineBreakByTruncatingTail;
        [label setContentCompressionResistancePriority:NSLayoutPriorityDefaultLow forOrientation:NSLayoutConstraintOrientationHorizontal];
        // A fixed title column lines the recorders up, as upstream's table does.
        [label.widthAnchor constraintEqualToConstant:240].active = YES;
        view = recorder;
        NSStackView *stack = [NSStackView stackViewWithViews:@[label, recorder, clear]];
        stack.detachesHiddenViews = NO;
        line = stack;
    } else if ([kind isEqualToString:@"choices"]) {
        NSMutableArray<NSView *> *views = [NSMutableArray arrayWithObject:[NSTextField labelWithString:title]];
        NSMutableArray<NSButton *> *boxes = [NSMutableArray array];
        for (NSUInteger i = 0; i < rgSettingsArray(control[@"options"]).count; i++) {
            NSButton *box = [NSButton checkboxWithTitle:@"" target:settingsTarget action:@selector(choiceChanged:)];
            box.identifier = controlID;
            // Each box is read as its group's title and its own option.
            id option = rgSettingsArray(control[@"options"])[i];
            NSString *optionTitle = [option isKindOfClass:[NSDictionary class]] ? rgSettingsString(option[@"title"]) : @"";
            box.accessibilityLabel = optionTitle.length ? [NSString stringWithFormat:@"%@: %@", title, optionTitle] : title;
            [boxes addObject:box];
            [views addObject:box];
        }
        settingsChoiceBoxes[controlID] = boxes;
        line = [NSStackView stackViewWithViews:views];
        ((NSStackView *)line).spacing = 12;
    } else if ([kind isEqualToString:@"button"]) {
        NSButton *button = [NSButton buttonWithTitle:title target:settingsTarget action:@selector(buttonClicked:)];
        if (@available(macOS 11.0, *)) {
            NSString *symbol = rgSettingsString(control[@"symbol"]);
            if (symbol.length) {
                button.image = [NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil];
                button.imagePosition = NSImageLeading;
            }
        }
        button.accessibilityLabel = title;
        view = button;
        line = button;
    } else if ([kind isEqualToString:@"label"]) {
        NSTextField *value = [NSTextField labelWithString:@""];
        value.textColor = [NSColor secondaryLabelColor];
        value.accessibilityLabel = title;
        settingsValueLabels[controlID] = value;
        line = [NSStackView stackViewWithViews:@[[NSTextField labelWithString:title], value]];
    } else if ([kind isEqualToString:@"section"]) {
        if (title.length == 0) {
            NSBox *separator = [[[NSBox alloc] initWithFrame:NSZeroRect] autorelease];
            separator.boxType = NSBoxSeparator;
            [separator.widthAnchor constraintEqualToConstant:RG_SETTINGS_WIDTH - 60].active = YES;
            line = separator;
        } else {
            NSTextField *heading = [NSTextField labelWithString:title];
            heading.font = [NSFont boldSystemFontOfSize:[NSFont systemFontSize]];
            NSMutableArray<NSView *> *views = [NSMutableArray array];
            if (@available(macOS 11.0, *)) {
                NSString *symbol = rgSettingsString(control[@"symbol"]);
                NSImage *image = symbol.length ? [NSImage imageWithSystemSymbolName:symbol accessibilityDescription:nil] : nil;
                if (image) {
                    NSImageView *icon = [NSImageView imageViewWithImage:image];
                    icon.accessibilityElement = NO;
                    [views addObject:icon];
                }
            }
            [views addObject:heading];
            line = [NSStackView stackViewWithViews:views];
            heading.accessibilityRole = NSAccessibilityStaticTextRole;
        }
    } else {
        return nil;
    }
    if (view) {
        view.identifier = controlID;
        settingsControls[controlID] = view;
    }
    NSTextField *note = rgSettingsCaption(@"");
    settingsNotes[controlID] = note;
    NSStackView *row = [NSStackView stackViewWithViews:@[line, note]];
    row.orientation = NSUserInterfaceLayoutOrientationVertical;
    row.alignment = NSLayoutAttributeLeading;
    row.spacing = 2;
    row.detachesHiddenViews = YES;
    settingsRows[controlID] = row;
    rgSettingsApplyControl(control);
    return row;
}

// rgSettingsSize sizes a tab's view to fit its rows at the window width.
static void rgSettingsSize(NSViewController *controller) {
    NSView *root = controller.view;
    NSView *rows = [root isKindOfClass:[NSScrollView class]] ? ((NSScrollView *)root).documentView : root;
    [rows layoutSubtreeIfNeeded];
    NSSize fit = rows.fittingSize;
    NSSize size = NSMakeSize(RG_SETTINGS_WIDTH, MIN(fit.height, RG_SETTINGS_MAX_HEIGHT));
    controller.preferredContentSize = size;
}

static NSString *rgSettingsSignatureOf(NSArray *tabs) {
    NSMutableArray<NSString *> *parts = [NSMutableArray array];
    for (id tab in tabs) {
        if (![tab isKindOfClass:[NSDictionary class]]) continue;
        [parts addObject:rgSettingsString(tab[@"id"])];
        for (id control in rgSettingsArray(tab[@"controls"])) {
            if (![control isKindOfClass:[NSDictionary class]]) continue;
            [parts addObject:[NSString stringWithFormat:@"%@:%@", rgSettingsString(control[@"id"]), rgSettingsString(control[@"kind"])]];
        }
        [parts addObject:@"|"];
    }
    return [parts componentsJoinedByString:@","];
}

// rgSettingsBuild replaces the window's tabs with the model's.
static void rgSettingsBuild(NSArray *tabs, NSString *notice) {
    [settingsControls removeAllObjects];
    [settingsNotes removeAllObjects];
    [settingsValueLabels removeAllObjects];
    [settingsModelControls removeAllObjects];
    [settingsRows removeAllObjects];
    [settingsChoiceBoxes removeAllObjects];
    [settingsClearButtons removeAllObjects];
    [settingsNotices removeAllObjects];
    while (settingsTabs.tabViewItems.count > 0) {
        [settingsTabs removeTabViewItem:settingsTabs.tabViewItems.lastObject];
    }
    NSInteger selectIndex = 0;
    for (id tab in tabs) {
        if (![tab isKindOfClass:[NSDictionary class]]) continue;
        NSMutableArray<NSView *> *rows = [NSMutableArray array];
        NSTextField *noticeLabel = rgSettingsCaption(notice);
        noticeLabel.hidden = notice.length == 0;
        [settingsNotices addObject:noticeLabel];
        [rows addObject:noticeLabel];
        for (id control in rgSettingsArray(tab[@"controls"])) {
            if (![control isKindOfClass:[NSDictionary class]]) continue;
            NSView *row = rgSettingsRow(control);
            if (row) [rows addObject:row];
        }
        NSStackView *stack = [NSStackView stackViewWithViews:rows];
        stack.orientation = NSUserInterfaceLayoutOrientationVertical;
        stack.alignment = NSLayoutAttributeLeading;
        stack.spacing = 14;
        stack.edgeInsets = NSEdgeInsetsMake(20, 30, 24, 30);
        stack.detachesHiddenViews = YES;
        [stack.widthAnchor constraintEqualToConstant:RG_SETTINGS_WIDTH].active = YES;
        NSScrollView *scroll = [[[NSScrollView alloc] initWithFrame:NSMakeRect(0, 0, RG_SETTINGS_WIDTH, 100)] autorelease];
        scroll.contentView = [[[RGSettingsFlippedClipView alloc] init] autorelease];
        scroll.hasVerticalScroller = YES;
        scroll.autohidesScrollers = YES;
        scroll.drawsBackground = NO;
        stack.translatesAutoresizingMaskIntoConstraints = NO;
        scroll.documentView = stack;
        [stack.topAnchor constraintEqualToAnchor:scroll.contentView.topAnchor].active = YES;
        [stack.leadingAnchor constraintEqualToAnchor:scroll.contentView.leadingAnchor].active = YES;
        NSViewController *controller = [[[NSViewController alloc] init] autorelease];
        controller.view = scroll;
        NSString *title = rgSettingsString(tab[@"title"]);
        controller.title = title;
        rgSettingsSize(controller);
        NSTabViewItem *item = [NSTabViewItem tabViewItemWithViewController:controller];
        item.label = title;
        item.identifier = rgSettingsString(tab[@"id"]);
        if (@available(macOS 11.0, *)) {
            item.image = [NSImage imageWithSystemSymbolName:rgSettingsString(tab[@"symbol"]) accessibilityDescription:title];
        }
        if (settingsSelectedTab && [item.identifier isEqual:settingsSelectedTab]) {
            selectIndex = (NSInteger)settingsTabs.tabViewItems.count;
        }
        [settingsTabs addTabViewItem:item];
    }
    if (settingsTabs.tabViewItems.count > 0) {
        settingsTabs.selectedTabViewItemIndex = selectIndex;
        settingsWindow.title = settingsTabs.tabViewItems[selectIndex].label;
        rgSettingsFit(NO);
        // Tab order follows the visual order of the rows, including after a rebuild.
        settingsWindow.autorecalculatesKeyViewLoop = YES;
        [settingsWindow recalculateKeyViewLoop];
        rgSettingsFocusFirstControl(settingsWindow);
    }
}

// rgSettingsApply shows the model in the window, building it when its structure
// changed. It returns NO when the model does not parse.
static BOOL rgSettingsApply(const char *json) {
    if (!json) return NO;
    NSData *data = [NSData dataWithBytes:json length:strlen(json)];
    id model = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
    if (![model isKindOfClass:[NSDictionary class]]) return NO;
    NSArray *tabs = rgSettingsArray(model[@"tabs"]);
    NSString *notice = rgSettingsString(model[@"notice"]);
    NSString *signature = rgSettingsSignatureOf(tabs);
    if (![signature isEqual:settingsSignature]) {
        [settingsSignature release];
        settingsSignature = [signature copy];
        rgSettingsBuild(tabs, notice);
        return YES;
    }
    for (NSTextField *label in settingsNotices) {
        label.stringValue = notice;
        label.hidden = notice.length == 0;
    }
    for (id tab in tabs) {
        if (![tab isKindOfClass:[NSDictionary class]]) continue;
        for (id control in rgSettingsArray(tab[@"controls"])) {
            if ([control isKindOfClass:[NSDictionary class]]) rgSettingsApplyControl(control);
        }
    }
    // A caption that appeared or went away changes a tab's height.
    for (NSTabViewItem *item in settingsTabs.tabViewItems) {
        rgSettingsSize(item.viewController);
    }
    rgSettingsFit(YES);
    return YES;
}

int rg_settings_show(const char *model, char *err, int errlen) {
    @autoreleasepool {
        rgEnsureApplication();
        BOOL created = NO;
        if (!settingsWindow) {
            settingsControls = [[NSMutableDictionary alloc] init];
            settingsNotes = [[NSMutableDictionary alloc] init];
            settingsValueLabels = [[NSMutableDictionary alloc] init];
            settingsModelControls = [[NSMutableDictionary alloc] init];
            settingsRows = [[NSMutableDictionary alloc] init];
            settingsChoiceBoxes = [[NSMutableDictionary alloc] init];
            settingsClearButtons = [[NSMutableDictionary alloc] init];
            settingsNotices = [[NSMutableArray alloc] init];
            settingsTarget = [[RGSettingsTarget alloc] init];
            settingsTabs = [[RGSettingsTabController alloc] init];
            settingsTabs.tabStyle = NSTabViewControllerTabStyleToolbar;
            settingsWindow = [[RGSettingsWindow windowWithContentViewController:settingsTabs] retain];
            settingsWindow.styleMask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable;
            settingsWindow.releasedWhenClosed = NO;
            if (@available(macOS 11.0, *)) {
                settingsWindow.toolbarStyle = NSWindowToolbarStylePreference;
            }
            created = YES;
        }
        if (!rgSettingsApply(model)) {
            seterr(err, errlen, "settings window: the model is not a JSON object");
            return -1;
        }
        if (created) [settingsWindow center];
        if (settingsQuiet) {
            [settingsWindow orderBack:nil];
        } else {
            [NSApp activateIgnoringOtherApps:YES];
            [settingsWindow makeKeyAndOrderFront:nil];
        }
        return 0;
    }
}

void rg_settings_update(const char *model) {
    @autoreleasepool {
        if (!settingsWindow) return;
        rgSettingsApply(model);
    }
}

int rg_settings_take(char *controlID, int idLen, char *value, int valueLen, int *idNeeded, int *valueNeeded) {
    if (!controlID || idLen < 1 || !value || valueLen < 1 || !idNeeded || !valueNeeded || settingsQueue.count == 0) return 0;
    @autoreleasepool {
        NSArray<NSString *> *change = settingsQueue.firstObject;
        const char *idText = change[0].UTF8String ?: "", *valueText = change[1].UTF8String ?: "";
        size_t idSize = strlen(idText) + 1, valueSize = strlen(valueText) + 1;
        if (idSize > INT_MAX || valueSize > INT_MAX) {
            [settingsQueue removeObjectAtIndex:0];
            return 0;
        }
        *idNeeded = (int)idSize;
        *valueNeeded = (int)valueSize;
        // A change that does not fit stays queued, so the caller can take it whole.
        if (idSize > (size_t)idLen || valueSize > (size_t)valueLen) return -1;
        memcpy(controlID, idText, idSize);
        memcpy(value, valueText, valueSize);
        [settingsQueue removeObjectAtIndex:0];
        return 1;
    }
}

void rg_settings_queue_for_test(const char *controlID, const char *value) {
    if (!controlID || !value) return;
    @autoreleasepool {
        rgSettingsQueue([NSString stringWithUTF8String:controlID], [NSString stringWithUTF8String:value]);
    }
}

// rg_settings_key_loop writes the accessibility label of every view in the settings
// window's key view loop, starting at the initial first responder, one per line. It
// is what Tab visits when full keyboard access is on, in order, and lets a test check the loop without synthesizing
// input. It returns the line count.
int rg_settings_key_loop(char *buf, int len) {
    if (!buf || len < 1) return 0;
    buf[0] = 0;
    @autoreleasepool {
        NSView *start = (NSView *)settingsWindow.initialFirstResponder;
        if (![start isKindOfClass:[NSView class]]) return 0;
        NSMutableString *text = [NSMutableString string];
        int count = 0, lines = 0;
        NSView *view = start;
        do {
            // The loop also holds views that never take focus; list the controls.
            if ([view isKindOfClass:[NSControl class]] && ((NSControl *)view).enabled && !view.hiddenOrHasHiddenAncestor && view.acceptsFirstResponder) {
                NSString *label = view.accessibilityLabel.length ? view.accessibilityLabel : NSStringFromClass([view class]);
                [text appendFormat:@"%@\n", label];
                lines++;
            }
            count++;
            view = view.nextKeyView;
        } while (view && view != start && count < 200);
        snprintf(buf, len, "%s", text.UTF8String);
        return lines;
    }
}

// rg_settings_send_key hands a key-down with the keyCode and modifier flags (an
// NSEventModifierFlags mask) to the settings window's performKeyEquivalent: only, in
// this process, so no input reaches another application. It returns 1 when the window
// handled it. rg_settings_is_visible and rg_settings_title let a test see the result.
int rg_settings_send_key(int keyCode, unsigned long flags, const char *chars) {
    @autoreleasepool {
        if (!settingsWindow) return 0;
        NSString *text = [NSString stringWithUTF8String:chars ? chars : ""];
        NSEvent *event = [NSEvent keyEventWithType:NSEventTypeKeyDown location:NSZeroPoint modifierFlags:(NSEventModifierFlags)flags timestamp:0 windowNumber:settingsWindow.windowNumber context:nil characters:text charactersIgnoringModifiers:text isARepeat:NO keyCode:(unsigned short)keyCode];
        return [settingsWindow performKeyEquivalent:event] ? 1 : 0;
    }
}

int rg_settings_is_visible(void) { return settingsWindow.visible ? 1 : 0; }

int rg_settings_press_focused(void) {
    @autoreleasepool {
        NSResponder *responder = settingsWindow.firstResponder;
        // A window that never became key keeps itself as first responder; then the
        // initial first responder is where Tab would start.
        if (![responder isKindOfClass:[NSButton class]]) {
            responder = settingsWindow.initialFirstResponder;
            if (![responder isKindOfClass:[NSButton class]] || ![settingsWindow makeFirstResponder:responder]) return 0;
        }
        [(NSButton *)responder performClick:nil];
        return 1;
    }
}

void rg_settings_title(char *buf, int len) {
    if (buf && len > 0) snprintf(buf, len, "%s", settingsWindow.title.UTF8String ?: "");
}

void rg_settings_set_quiet(int quiet) { settingsQuiet = quiet != 0; }

// rg_settings_app_active handles this process's pending events for a moment, which is
// how AppKit learns of an activation, and reports whether the process is active.
int rg_settings_app_active(void) {
    @autoreleasepool {
        NSDate *until = [NSDate dateWithTimeIntervalSinceNow:0.3];
        NSEvent *event;
        while ((event = [NSApp nextEventMatchingMask:NSEventMaskAny untilDate:until inMode:NSDefaultRunLoopMode dequeue:YES])) {
            [NSApp sendEvent:event];
        }
        return NSApp.active || NSRunningApplication.currentApplication.active ? 1 : 0;
    }
}

// rg_settings_deliver_key hands the settings window a key-down, or with down 0 a
// flags-changed event, in this process only. As NSApplication does, a key-down with
// Control or Command goes to performKeyEquivalent: first; everything else, and an
// unhandled chord, goes to sendEvent:. It returns 1 when performKeyEquivalent: took
// the event, 2 when it went to sendEvent:, or 0 without a window.
int rg_settings_deliver_key(int down, int keyCode, unsigned long flags, const char *chars, int repeat) {
    @autoreleasepool {
        if (!settingsWindow) return 0;
        NSString *text = down ? [NSString stringWithUTF8String:chars ? chars : ""] : @"";
        NSEvent *event = [NSEvent keyEventWithType:down ? NSEventTypeKeyDown : NSEventTypeFlagsChanged location:NSZeroPoint modifierFlags:(NSEventModifierFlags)flags timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:settingsWindow.windowNumber context:nil characters:text charactersIgnoringModifiers:text isARepeat:repeat != 0 keyCode:(unsigned short)keyCode];
        if (!event) return 0;
        if (down && (flags & (NSEventModifierFlagControl | NSEventModifierFlagCommand)) && [settingsWindow performKeyEquivalent:event]) return 1;
        [settingsWindow sendEvent:event];
        return 2;
    }
}

// rg_settings_click sends the settings window a left click, in this process only,
// on the recorder with controlID, selecting its tab first, or with an empty
// controlID on the window's empty bottom-left corner. It returns 1 when the click
// point hits the intended view. It sends no click to any other kind of control,
// whose tracking loop would wait for the real mouse.
int rg_settings_click(const char *controlID) {
    @autoreleasepool {
        if (!settingsWindow || !controlID) return 0;
        NSView *target = nil;
        NSPoint point = NSMakePoint(5, 5);
        if (controlID[0]) {
            target = settingsControls[[NSString stringWithUTF8String:controlID]];
            if (![target isKindOfClass:[RGSettingsRecorder class]]) return 0;
            NSArray<NSTabViewItem *> *items = settingsTabs.tabViewItems;
            for (NSUInteger i = 0; i < items.count; i++) {
                if ([target isDescendantOf:items[i].viewController.view]) settingsTabs.selectedTabViewItemIndex = (NSInteger)i;
            }
            [settingsWindow layoutIfNeeded];
            [target scrollRectToVisible:target.bounds];
            [settingsWindow layoutIfNeeded];
            point = [target convertPoint:NSMakePoint(NSMidX(target.bounds), NSMidY(target.bounds)) toView:nil];
        }
        NSView *hit = [settingsWindow.contentView.superview hitTest:point];
        if (target ? hit != target : [hit isKindOfClass:[NSControl class]]) return 0;
        NSEventType types[] = { NSEventTypeLeftMouseDown, NSEventTypeLeftMouseUp };
        for (int i = 0; i < 2; i++) {
            NSEvent *event = [NSEvent mouseEventWithType:types[i] location:point modifierFlags:0 timestamp:NSProcessInfo.processInfo.systemUptime windowNumber:settingsWindow.windowNumber context:nil eventNumber:0 clickCount:1 pressure:i ? 0 : 1];
            [settingsWindow sendEvent:event];
        }
        return 1;
    }
}

// rg_settings_row writes the title of the recorder with controlID and its row's
// caption ("" when hidden). It returns 1 while it records, 0 when idle, or -1 when
// there is no such recorder.
int rg_settings_row(const char *controlID, char *title, int titleLen, char *note, int noteLen) {
    if (!controlID || !title || titleLen < 1 || !note || noteLen < 1) return -1;
    @autoreleasepool {
        NSString *key = [NSString stringWithUTF8String:controlID];
        RGSettingsRecorder *recorder = (RGSettingsRecorder *)settingsControls[key];
        if (![recorder isKindOfClass:[RGSettingsRecorder class]]) return -1;
        NSTextField *caption = settingsNotes[key];
        snprintf(title, titleLen, "%s", recorder.title.UTF8String ?: "");
        snprintf(note, noteLen, "%s", caption.hidden ? "" : (caption.stringValue.UTF8String ?: ""));
        return recorder.recording ? 1 : 0;
    }
}

// rg_settings_resign_key posts the notification AppKit posts when the settings
// window stops being key.
void rg_settings_resign_key(void) {
    @autoreleasepool {
        if (settingsWindow) [[NSNotificationCenter defaultCenter] postNotificationName:NSWindowDidResignKeyNotification object:settingsWindow];
    }
}

void rg_settings_close(void) {
    @autoreleasepool {
        [settingsWindow close];
        [settingsQueue removeAllObjects];
    }
}
