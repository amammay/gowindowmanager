#ifndef NATIVE_DARWIN_H
#define NATIVE_DARWIN_H
#include <stdbool.h>
#include <stdint.h>
typedef struct { double x, y, w, h; } RGRect;
typedef struct { void *handle; RGRect frame; int processID; } RGWindowInfo;
// Writes each screen's top safe-area inset (the notch height, 0 without one or
// before macOS 12) to topInsets, alongside frames and visible.
int rg_displays(RGRect *frames, RGRect *visible, double *topInsets, int cap, int *primary, char *err, int errlen);
// Writes the mouse location in the same global, top-flipped space as rg_displays
// frames. Returns 0 on success and -1 when there are no screens.
int rg_cursor_location(double *x, double *y);
// rg_dock_info reads the Dock's live Accessibility list frame, in the same
// top-left space as rg_displays, and whether the Dock hides automatically.
// available is false when the Dock's list cannot be read; callers then keep the
// reported visible frame, as upstream DockUtil does.
void rg_dock_info(RGRect *frame, bool *available, bool *autohide);
// Warps the mouse cursor to the global point (x, y) in the display-frame space.
// Returns 0 on success and -1 when CoreGraphics reports an error.
int rg_warp_cursor(double x, double y);
// Returns 1 when Mission Control is showing, detected as an accessibility child
// group with identifier "mc" under the Dock process, and 0 otherwise. Any failed
// read, or a missing Dock, reads as 0 so shortcuts are not suppressed.
int rg_mission_control_active(void);
// Returns 1 when the displays use separate Spaces (System Settings > Desktop &
// Dock > Displays have separate Spaces), and 0 when they share one Space.
int rg_screens_have_separate_spaces(void);
// rg_frontmost_bundle_id writes the bundle identifier of the frontmost application
// into bundleID, NUL-terminated within bundleIDLen bytes. It sets *available to
// false when there is no frontmost application, when it has no bundle identifier,
// or when the identifier does not fit. Returns 0 on success and -1 for invalid
// arguments. With useAccessibility the application is the system-wide
// Accessibility focused application (100 ms timeout), for the listener, where
// NSWorkspace.frontmostApplication goes stale; a failed read reports unavailable.
// Without it NSWorkspace is read, which is current in a fresh one-shot process.
int rg_frontmost_bundle_id(char *bundleID, int bundleIDLen, bool *available, bool useAccessibility);

// rg_focused_open's failure results.
enum { RG_FOCUSED_FAILED = -1, RG_FOCUSED_NO_WINDOW = -2, RG_FOCUSED_NOT_AUTHORIZED = -3 };

// rg_focused_failure classifies the AXError of a focused-window read that found no
// window: it writes the message to err and returns one of the failure results.
int rg_focused_failure(int ax_error, char *err, int errlen);

int rg_focused_open(RGRect *out, void **handle, char *bundle_id, int bundle_id_len, bool *bundle_id_available, int *process_id, char *err, int errlen);
// Returns 0 on success, -2 when the window was moved but the application
// constrained it, and -1 otherwise. The read-back frame is written to *actual in
// the first two cases, so a success reports the frame the window reached.
// The whole write runs inside one AXEnhancedUserInterface adjustment of the
// window's application: a true read is written false first, and it is written
// true again afterwards when restoreEnhancedUI is set (see rgEnhancedUIBegin).
int rg_focused_apply(void *handle, RGRect target, bool restoreEnhancedUI, bool sizeFirst, RGRect *actual, char *err, int errlen);
void rg_focused_close(void *handle);
bool rg_focused_equal(void *a, void *b);
int rg_app_windows_open(int process_id, RGWindowInfo **windows, int *count, char *err, int errlen);
// Enumerates the eligible windows of every application that owns an on-screen window
// (any layer, desktop elements excluded), except Dock, WindowManager and Notification
// Center, in front-to-back order of first appearance; each application's windows stay in
// Accessibility order.
// An application whose window list is unavailable is skipped. Returns -1 only
// when Accessibility is not trusted or memory cannot be allocated.
// With unfiltered true, the eligibility checks are skipped (reverse-all, as upstream),
// except that full-screen windows and windows without a readable positive frame stay out.
int rg_all_windows_open(bool unfiltered, RGWindowInfo **windows, int *count, char *err, int errlen);
// Todo window lookup. rg_running_app_pid writes the process identifier of the
// first running application with the bundle identifier. It returns 1 when one is
// running, 0 when none is, and -1 when the identifier cannot be read.
int rg_running_app_pid(const char *bundleID, int *pid);
// rg_localized_standard_compare orders a and b with NSString localizedStandardCompare:,
// which is numeric-aware and case-insensitive, as upstream's row sort uses. It returns
// -1, 0 or 1. A NULL or invalid UTF-8 argument is compared as the empty string.
int rg_localized_standard_compare(const char *a, const char *b);
// rg_process_launch_time writes the launch time of process pid as seconds since 1970:
// the kernel's start time from proc_pidinfo, or NSRunningApplication's launch date when
// that read fails. Only equality between two reads matters. Returns 0 on success and -1
// when pid is not positive or neither source has the time.
int rg_process_launch_time(int pid, double *out);
// Brings one window to the front as upstream's bringToFront does: sets AXMain to true
// when it is not already, then activates its application when it is not active.
// Returns 0 on success. Returns -1 with the reason in err when the AXMain set fails
// (activation is still attempted) or the owning process cannot be read.
int rg_window_bring_to_front(void *handle, char *err, int errlen);
// Stacked-window cycle. rg_stack_windows lists the on-screen normal windows (layer
// 0, alpha above 0) of every application other than this process, front to back,
// with each window's CGWindowID, owner process identifier and top-left bounds. It
// writes a buffer that rg_stack_windows_free releases. Returns 0 on success and -1
// otherwise, with the reason in err.
typedef struct { uint32_t id; int pid; RGRect frame; } RGStackWindow;
// Cooperative corner resize. rg_window_traits reads whether a window's size can be
// set (true when unknown, as upstream's isResizable), its minimum size from AXMinSize
// or AXMinimumSize, and whether it is a system dialog. It returns 0 on success and -1
// for an invalid handle. rg_coop_windows_open enumerates the windows of every application
// that owns an on-screen window, with the same exclusions and order as rg_all_windows_open,
// that are standard AXWindow elements, not minimized and
// not full screen, with a readable frame, in the same order as rg_all_windows_open. Each
// record carries its retained handle, frame, process identifier, CGWindowID (0 when
// unavailable) and traits. rg_coop_windows_free releases the array only; the handles
// belong to the caller, which releases each with rg_focused_close.
typedef struct { bool resizable; bool hasMinimumSize; double minWidth, minHeight; bool systemDialog; } RGWindowTraits;
typedef struct { void *handle; RGRect frame; int processID; uint32_t windowID; RGWindowTraits traits; } RGCoopWindow;
int rg_window_traits(void *handle, RGWindowTraits *out);
int rg_coop_windows_open(RGCoopWindow **windows, int *count, char *err, int errlen);
void rg_coop_windows_free(RGCoopWindow *windows);
int rg_stack_windows(RGStackWindow **windows, int *count, char *err, int errlen);
void rg_stack_windows_free(RGStackWindow *windows);
// rg_window_id writes the CGWindowID of a retained Accessibility window handle, as
// rg_focused_open returns one. Returns 0 on success and -1 when it is unavailable.
int rg_window_id(void *handle, uint32_t *out);
// rg_element_hash writes CFHash of a retained Accessibility window handle, the source of
// a derived window identifier when no CGWindowID is vended. Returns 0 on success and -1
// for a null handle.
int rg_element_hash(void *handle, uint64_t *out);
// rg_stack_raise raises the window windowID of process pid, synchronously, with
// Accessibility timeouts of 0.25 seconds. It sets the window's main state, raises
// it, and activates the application only when the frontmost application is one of
// the cyclePIDs. Returns 0 on success and -1 otherwise, with the reason in err.
int rg_stack_raise(int pid, uint32_t windowID, const int *cyclePIDs, int cyclePIDCount, char *err, int errlen);
// rg_stack_focus raises the window like rg_stack_raise and always activates its
// application, as the stack badge's row click does. Returns 0 or -1 with err.
int rg_stack_focus(int pid, uint32_t windowID, char *err, int errlen);
// Stack badge list (upstream StackBadgeListPanel and StackBadgeRowView). A non-activating
// panel lists one row per window: the process icon and the title. rg_stack_badge_show
// shows it with frame in the flipped space of rg_displays, creating the panel on first use,
// and highlights the selected row. rg_stack_badge_select moves the highlight, and
// rg_stack_badge_hide orders the panel out and drops queued events. rg_stack_badge_visible
// and rg_stack_badge_is_key report the panel's state, and rg_stack_badge_make_key makes it
// key without activating the application. Key presses are queued while the panel is key, and
// row clicks while it is on screen; rg_stack_badge_take pops the oldest, returning 1, or 0
// when none is queued. rg_stack_badge_title reads the Accessibility title of the window
// windowID of processID and the localized name of its application; it returns -1 when the
// window is not found, and then the title is empty.
typedef struct { uint32_t windowID; int processID; char title[256]; } RGStackBadgeRow;
typedef struct { int kind; int index; int keyCode; uint64_t modifiers; } RGStackBadgeEvent;
#define RG_STACK_BADGE_EVENT_KEY 1
#define RG_STACK_BADGE_EVENT_CLICK 2
int rg_stack_badge_show(const RGStackBadgeRow *rows, int count, int selected, RGRect frame, char *err, int errlen);
void rg_stack_badge_select(int index);
void rg_stack_badge_hide(void);
int rg_stack_badge_visible(void);
int rg_stack_badge_is_key(void);
void rg_stack_badge_make_key(void);
int rg_stack_badge_take(RGStackBadgeEvent *out);
int rg_stack_badge_title(int processID, uint32_t windowID, char *title, int titleLen, char *owner, int ownerLen);
// rg_utf8_prefix_for_test copies text the way rg_stack_badge_title copies a title: the
// longest prefix of whole characters that fits out. A test hook.
void rg_utf8_prefix_for_test(const char *text, char *out, int outLen);
void rg_app_windows_records_free(RGWindowInfo *windows);
// Minimum window size notice (upstream WindowSizeWarning). rg_size_warning_show shows
// it centered 32 points above the bottom of the visible frame of the display, in the
// flipped top-left space of rg_displays, with the width fitted to the text and at most
// the visible width less 32 points. text is the notice in the display language. It
// orders out after 3 seconds on the main queue, unless a newer show or
// rg_size_warning_hide intervenes. rg_size_warning_hide orders it out at once.
void rg_size_warning_show(RGRect visible, const char *text);
void rg_size_warning_hide(void);
int rg_hotkeys_start(const unsigned int *keys, const unsigned int *mods, int count, char *err, int errlen);
int rg_hotkeys_next(int timeout_ms);
// rg_listener_wake makes a pending or the next rg_hotkeys_next return early, so the
// listener loop runs its controllers now instead of after its idle wait. A native
// source calls it after it queues something for the loop. It is safe on any thread,
// and a burst of calls before the loop wakes queues one wake event.
void rg_listener_wake(void);
// rg_trust_notifications_start observes the distributed com.apple.accessibility.api
// notification, which the system posts when the Accessibility list changes, once.
// Each delivery increments the count rg_trust_notifications_count returns and wakes
// the listener. Delivery is immediate even while the process is inactive.
void rg_trust_notifications_start(void);
uint64_t rg_trust_notifications_count(void);
int rg_hotkeys_stop(char *err, int errlen);
// URL events (upstream issue #18). rg_url_events_start makes NSApplication exist
// and installs the kAEGetURL handler, once. The listener calls it before its first
// event pump, so a URL that launched the app is queued rather than lost. A URL
// event records the URL and the frontmost application at receipt. rg_url_take
// copies the oldest queued URL into url (at most urlLen bytes, NUL included) and
// the frontmost application's bundle identifier into bundle. It returns 0 when
// nothing is queued, 1 for a URL, and 2 for a URL cut to fit url. bundleAvailable
// reports whether the frontmost application has a bundle identifier, and
// selfTriggered whether this process was frontmost at receipt. rg_confirm_url_task
// shows upstream's "Allow Rectangle URL action?" alert for an execute-task URL and
// returns 1 when the user allows it.
void rg_url_events_start(void);
int rg_url_take(char *url, int urlLen, char *bundle, int bundleLen, bool *bundleAvailable, bool *selfTriggered);
int rg_confirm_url_task(const char *title, const char *message, const char *allow, const char *cancel);
// Title bar double-click. rg_titlebar_start installs a listen-only tap for left
// mouse-down and mouse-up events and fails when a tap is already installed.
// rg_titlebar_take returns 1 and clears the pending click (global top-left
// coordinates) that the tap recorded for a second click in a double click, or 0
// when none is pending. rg_titlebar_take_mouse_down returns 1 and clears the
// pending mouse-down location.
int rg_titlebar_start(char *err, int errlen);
void rg_titlebar_stop(void);
int rg_titlebar_take(double *x, double *y);
int rg_titlebar_take_mouse_down(double *x, double *y);
// rg_titlebar_take_reset returns 1 once after a drag, right press or key press
// ended the click sequence since the last left press, and clears it.
int rg_titlebar_take_reset(void);
// rg_title_bar_take_tab_change returns 1 when a tab-button value change is pending,
// writing its age in seconds since it was reported, and clears it; 0 otherwise.
// The native observer follows the frontmost application's kAXValueChangedNotification
// from rg_titlebar_start until rg_titlebar_stop, classifies the element as upstream's
// isTabButton does for the click within the double-click interval, and reports only
// positive classifications. rg_title_bar_settle_click closes the current click
// sequence and drops a pending change.
int rg_title_bar_take_tab_change(double *age);
void rg_title_bar_settle_click(void);
// Describes the window under (x, y): its title bar frame (from the close button
// and window frame), the frame of its first toolbar child, and the role flags of
// the deepest element at the point. The window handle has the same type as
// rg_focused_open's and must be released with rg_focused_close. Returns 0 on
// success and -1 when no window resolves, with the reason in err.
typedef struct {
    RGRect titleBar; bool hasTitleBar;
    RGRect toolbar; bool hasToolbar;
    bool isWindow, isToolbar, isGroup, isTabGroup, isStaticText, isTitleBarSpacer, isTabButton;
} RGTitleBarHit;
int rg_titlebar_hit(double x, double y, RGTitleBarHit *out, void **handle, char *bundle_id, int bundle_id_len, bool *bundle_id_available, int *process_id, char *err, int errlen);
// Returns 1 when the system double-click action (AppleActionOnDoubleClick) is
// "None", the only setting under which the title bar action acts, and 0 otherwise.
int rg_system_double_click_action_none(void);
// Green button override. rg_green_button_start installs an ACTIVE tap for left
// mouse-down and mouse-up events whose run loop source is serviced by a dedicated
// thread, so the main thread can block while listener actions run. It fails when
// a tap is already installed or the tap cannot be created. rg_green_button_stop
// removes the tap, joins the thread and releases every retained window.
// A mouse-down on an unmodified full-screen button is consumed; the matching
// mouse-up, if released on the button, is consumed and records the window as one
// pending click. rg_green_button_take returns 1 and transfers ownership of the
// pending window handle (released with rg_focused_close), with its frame, bundle
// identifier and process identifier, or returns 0 when none is pending.
int rg_green_button_start(char *err, int errlen);
void rg_green_button_stop(void);
int rg_green_button_take(RGRect *frame, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID);
// New window action. rg_new_window_start starts a dedicated thread with its own
// run loop, which hosts the window-created AXObserver sources and no event tap.
// It fails when the thread is already running. rg_new_window_stop removes every
// observer, joins the thread and releases every queued and handled window.
// rg_running_regular_apps writes the process identifiers of the regular running
// applications other than this process, with whether each has finished launching,
// and returns their total count (which may exceed cap, in which case only cap
// entries are written). rg_new_window_observe attaches an observer to pid and
// returns 0 on success, 1 when the application is not ready yet (retry later), and
// -1 otherwise. rg_new_window_unobserve detaches it. rg_app_existing_windows_enqueue
// queues the application's current windows as new and returns 0 or -1.
typedef struct { bool window, standard, sheet; } RGNewWindowRole;
RGNewWindowRole rg_new_window_read_role(void *handle);
bool rg_new_window_is_minimized(void *handle);
// Go callback, called with a borrowed AX handle and a native output buffer.
bool rg_new_window_probe(void *handle, RGRect *frame);

// rg_new_window_take pops the oldest queued window once it is at least minAgeSeconds
// old, returning 0 when none is ready. It skips the probe while the primary
// mouse button is held and writes *verdict:
// 1 when the window should be placed, which transfers the retained handle to the
// caller (released with rg_focused_close, with the frame, bundle and process
// identifier filled in), or 0 when the window was rejected and released. Both
// return 1 after popping a window.
int rg_new_window_start(char *err, int errlen);
void rg_new_window_stop(void);
int rg_running_regular_apps(int *pids, bool *finishedLaunching, int cap);
int rg_new_window_observe(int pid);
void rg_new_window_unobserve(int pid);
int rg_app_existing_windows_enqueue(int pid);
// NSWorkspace launch, activation and termination notifications for the new window
// action, queued from rg_new_window_start until rg_new_window_stop. kind is one of
// RG_WORKSPACE_LAUNCH, RG_WORKSPACE_ACTIVATE or RG_WORKSPACE_TERMINATE; regular is
// the application's activation policy being regular. rg_new_window_take_workspace_events
// copies up to cap queued events, oldest first, and returns how many it copied.
#define RG_WORKSPACE_LAUNCH 1
#define RG_WORKSPACE_ACTIVATE 2
#define RG_WORKSPACE_TERMINATE 3
typedef struct { int kind; int pid; bool regular; } RGWorkspaceEvent;
int rg_new_window_take_workspace_events(RGWorkspaceEvent *out, int cap);
int rg_new_window_take(double minAgeSeconds, RGRect *frame, void **handle, char *bundleID, int bundleIDLen, bool *bundleIDAvailable, int *processID, int *verdict);
// The disabledApps observer of NSWorkspace activations, installed from
// rg_app_activation_start until rg_app_activation_stop. rg_app_activation_take
// reports whether an application was activated since the previous call, and writes
// the bundle identifier of the latest one; available is false when it has none or
// it does not fit.
void rg_app_activation_start(void);
void rg_app_activation_stop(void);
bool rg_app_activation_take(char *bundleID, int bundleIDLen, bool *available);
// Drag snapping. rg_snap_start installs a tap for left mouse-down, left mouse-up,
// left mouse-dragged and key-down events, on the main run loop in common modes, so
// it is serviced while the listener waits in rg_hotkeys_next. It fails when a tap
// is already installed or the tap cannot be created. When active is false the tap
// is listen-only (Input Monitoring). When it is true the tap is active (Accessibility)
// and filters the drag events as upstream's missionControlDragging filter does
// (rgMCDragStep): the location of a drag held at the main screen's top edge is moved
// one point down, using allowedOffscreen points and disallowedMs milliseconds. The
// filter state resets on each start and stop. Events are
// recorded in a fixed ring buffer that rg_snap_take drains oldest first. When the
// ring is full, the oldest dragged event is dropped first, so no down, up or
// key-down event is lost while a dragged event is queued. rg_snap_stop removes the
// tap and empties the ring. Locations are in the global, top-left-origin space.
// windowID is the window under the pointer for a mouse-down, from
// kCGMouseEventWindowUnderMousePointerThatCanHandleThisEvent, and 0 otherwise.
// flags keeps the device-independent modifier bits (0xffff0000 mask). keycode is
// set for key-down only, and hasLocation is false for it.
typedef struct {
    int kind;
    double x, y;
    bool hasLocation;
    uint64_t flags;
    int64_t keycode;
    double timestamp;
    uint32_t windowID;
} RGSnapEvent;
enum { RG_SNAP_DOWN = 0, RG_SNAP_UP = 1, RG_SNAP_DRAGGED = 2, RG_SNAP_KEYDOWN = 3 };
int rg_snap_start(bool active, double allowedOffscreen, int disallowedMs, char *err, int errlen);
void rg_snap_stop(void);
// rg_snap_set_mc_params changes the drag filter's distance and duration on the running
// tap without clearing its state, as upstream reads both preferences on every event.
void rg_snap_set_mc_params(double allowedOffscreen, int disallowedMs);
int rg_snap_take(RGSnapEvent *out, int max);
double rg_snap_event_clock(void);
// rg_mc_filter_reset and rg_mc_filter_step run the drag filter without a tap, for
// the parity test. rg_mc_filter_step takes an RG_SNAP_UP or RG_SNAP_DRAGGED kind,
// and returns 1 when it moved the event, writing the kept y to outY.
void rg_mc_filter_reset(double allowedOffscreen, int disallowedMs);
int rg_mc_filter_step(int kind, double y, double deltaY, double minY, uint64_t nowMs, double *outY);
// rg_window_server_frame writes the WindowServer bounds of the window windowID and
// returns true, or returns false when the window is not listed.
bool rg_window_server_frame(uint32_t windowID, RGRect *out);
// rg_focused_frame reads the Accessibility frame of a window handle as
// rg_focused_open returns one. Returns 0 on success and -1 otherwise.
int rg_focused_frame(void *handle, RGRect *out);
// rg_focused_set_frame writes the position (when adjustPosition is set) and then
// the size of a window handle, without verifying the result, as upstream's
// setFrame(adjustSizeFirst: false) does. Returns 0 on success and -1 when a write
// fails, with the reason in err.
int rg_focused_set_frame(void *handle, RGRect target, bool adjustPosition, bool restoreEnhancedUI, char *err, int errlen);
// rg_focused_retain returns a second retained reference to a window handle, to be
// released with rg_focused_close.
void *rg_focused_retain(void *handle);
// rg_focused_fullscreen reads whether the focused window of the frontmost application
// is in full screen, and its Accessibility frame. Returns 0 on success and -1 when
// there is no focused window or Accessibility is not trusted.
int rg_focused_fullscreen(bool *fullScreen, RGRect *frame);
// Drag-snap preview footprint. rg_footprint_show orders a borderless, non-activating
// panel over the flipped, top-left-origin rectangle (x, y, w, h), drawn as style
// describes, creating the panel on first use. rg_footprint_hide orders it out and
// is safe when it is not shown. rg_footprint_close removes the panel. Every call
// runs on the main thread. The fields are footprintPresentation's, in
// footprint_presentation.go: the light and dark variants are indexed 0 and 1, and
// the native side picks the one the panel's appearance matches.
typedef struct {
    double red, green, blue, alpha;
} RGFootprintColor;

typedef struct {
    bool usesBlur;
    // alpha is the opacity the content fades to. fadeIn and fadeOut are the fade
    // durations in seconds, both zero when the fade is off.
    double alpha;
    double fadeIn;
    double fadeOut;
    double animationSeconds;
    RGRect animationStart;
    double borderWidth;
    // blurAppearance is 0 for the system appearance, 1 for light and 2 for dark.
    int blurAppearance;
    RGFootprintColor fill[2];
    RGFootprintColor border[2];
    double shadowOpacity[2];
} RGFootprintStyle;

// rg_footprint_interpolate is implemented in Go and preserves the input coordinate space.
void rg_footprint_interpolate(RGRect from, RGRect target, double elapsed, RGRect *out);
void rg_footprint_show(double x, double y, double w, double h, RGFootprintStyle style);
// rg_footprint_hold orders a visible blurred preview below the specified window.
// The held preview hides immediately on the next rg_footprint_hide call.
bool rg_footprint_hold(uint32_t windowID);
void rg_footprint_hide(void);
void rg_footprint_close(void);
// rg_footprint_accessibility reads the reduce-motion and reduce-transparency flags
// of the display, as NSWorkspace reports them.
void rg_footprint_accessibility(bool *reduceMotion, bool *reduceTransparency);
// Panel probes, test hooks for the opt-in GOWINDOWMANAGER_NATIVE_PANELS check: rg_panel_probe
// reads the AppKit state of one of this process's panels (RG_PANEL_*), returning 0 when it
// has not been created; rg_own_windows lists this process's on-screen windows from
// CGWindowListCopyWindowInfo, writing up to capacity and returning the count; rg_test_spin
// runs the main run loop for seconds, so timers, fades and dispatched hides fire.
#define RG_PANEL_FOOTPRINT 0
#define RG_PANEL_SIZE_WARNING 1
#define RG_PANEL_STACK_BADGE 2
typedef struct {
    uint32_t windowNumber;
    bool visible, key, main, canBecomeKey, ignoresMouse, nonactivating, appActive;
    bool dark, appearanceSet, blurShown;
    int level, blurMaterial, rows;
    double windowAlpha, contentOpacity, borderWidth;
    RGFootprintColor fill;
} RGPanelProbe;
typedef struct { uint32_t windowNumber; int layer; double alpha; bool onscreen; RGRect bounds; } RGOwnWindow;
int rg_panel_probe(int kind, RGPanelProbe *out);
int rg_own_windows(RGOwnWindow *out, int capacity);
void rg_test_spin(double seconds);
// rg_test_memory reads this process's resident size and physical footprint in bytes,
// as task_info reports them. It is a test hook for the opt-in soak check.
int rg_test_memory(uint64_t *resident, uint64_t *footprint);
// rg_haptic_alignment performs the alignment haptic on the default performer, as
// upstream does when a drag enters a snap zone. It does nothing on hardware
// without haptic feedback. Runs on the main thread.
void rg_haptic_alignment(void);
// Welcome window (upstream WelcomeView), shown once by listen --menu-bar after
// Accessibility access was granted at launch. Its heading, subtitle, button titles and
// two captions are passed in the display language. It runs modally and returns 1 for
// the Recommended button, 2 for the Spectacle button, and 0 when the window was closed.
int rg_welcome_run(const char *heading, const char *subtitle, const char *recommended, const char *spectacle, const char *conflict, const char *cycles);
// Test-only hooks (welcome_native_darwin_test.go). rg_welcome_test_arm makes the next
// rg_welcome_run record an RGWelcomeProbe after delay seconds inside its modal loop and
// then end it as a user would: press 1 performs a click on Recommended, 2 on Spectacle,
// 3 sends a Return key event to the window object, and 0 performs the close button. The
// press and the key event stay inside this process; nothing is posted to the system.
typedef struct {
    bool recorded, modal, key, appActive, titled, closable, titleHidden, transparentTitlebar;
    bool listed, onscreen, recommendedHasImage, recommendedDefault, spectacleDefault;
    uint32_t windowNumber;
    int layer, buttonCount;
    RGRect bounds;       // CGWindowList bounds, top-left origin
    RGRect screenFrame;  // the main screen's frame, top-left origin
    char heading[256], recommended[128], spectacle[128];
} RGWelcomeProbe;
void rg_welcome_test_arm(int press, double delay);
int rg_welcome_test_probe(RGWelcomeProbe *out);
// rg_preferred_languages writes the user's preferred languages, one per line, into out
// and returns 1, or 0 when none can be read.
int rg_preferred_languages(char *out, int outLen);
// Menu bar status item. rg_status_start creates the status item with an empty menu,
// after making NSApplication exist, and fails when it is already started or cannot
// be created. rg_status_stop removes it and is safe when it is not started.
// rg_status_set_menu replaces the menu with a flat list of entries: an item, a
// separator, or a submenuBegin that the next submenuEnd closes. An item carries its
// tag, title, hidden flag, and key equivalent with NSEvent modifier mask, which the
// menu shows only while the shortcuts are not paused.
// rg_status_present is the Go decision the menu applies when it opens (see
// presentMenu). The native side passes what only opening can tell — whether the
// frontmost application has a focused window and which one, the frontmost
// application and its display name, and the screen count — and Go writes the
// action-item flags and the fixed root items into items, returning how many it
// wrote. rg_status_take
// returns 1 and the oldest clicked item's tag and bundle identifier (the application
// the menu named when it opened), or 0 when no click is queued. Every call runs on
// the main thread.
#define RG_MENU_ITEM 0
#define RG_MENU_SEPARATOR 1
#define RG_MENU_SUBMENU_BEGIN 2
#define RG_MENU_SUBMENU_END 3
typedef struct {
    int kind;
    int tag;
    const char *title;
    bool hidden;
    bool disabled;
    const char *keyEquivalent;
    unsigned long long modifierMask;
    // image is PNG data of imageLen bytes, or NULL for an item without an image.
    const void *image;
    int imageLen;
} RGMenuEntry;
// RGMenuPresentationItem is one fixed root item as the opened menu shows it. state
// is -1 to keep the item's check state, 0 for off and 1 for on. title and bundleID
// apply when their has* flag is set, and windowID is the window a selectable Todo
// window item names. rg_status_present's bundleID and appName are char * rather
// than const char * to match the cgo export signature that the Go side generates.
#define RG_MENU_PRESENTATION_TEXT_LEN 512
typedef struct {
    int tag;
    bool hidden;
    bool enabled;
    int state;
    bool hasTitle;
    char title[RG_MENU_PRESENTATION_TEXT_LEN];
    bool hasBundleID;
    char bundleID[RG_MENU_PRESENTATION_TEXT_LEN];
    uint32_t windowID;
} RGMenuPresentationItem;
int rg_status_start(char *err, int errlen);
void rg_status_stop(void);
void rg_status_set_menu(const RGMenuEntry *entries, int count);
int rg_status_present(bool root, bool focused, uint32_t focusedWindowID, char *bundleID, bool bundleIDAvailable, char *appName, int screenCount, RGMenuPresentationItem *items, int itemCap, bool *actionEnabled, bool *hideDisplayMoves, bool *showKeyEquivalents);
int rg_status_take(int *tag, char *bundleID, int bundleIDLen, uint32_t *windowID);
// rg_status_click performs the status button's click, which opens the menu the
// way a click on the item does, and returns when the menu closes; its clicks are
// queued for rg_status_take. It does nothing when the item is not started.
// rg_status_take_removed returns 1 once after the user removed the item from the
// menu bar (Command-drag), which is seen as isVisible going from true to false.
void rg_status_click(void);
// Test-only hooks (relaunch_native_darwin_test.go). rg_status_test_arm makes the next
// rg_status_click record an RGStatusMenuProbe delay seconds after the status menu begins
// tracking and then cancel the tracking, as a click elsewhere would, so the call
// returns. A fallback cancels the menu after delay plus two seconds if the probe never
// runs. Nothing is posted to the system.
typedef struct {
    bool clicked, began, recorded, itemVisible, appActive;
    int menuItems, visibleItems, menuWindows;
    RGRect buttonBounds;  // the status button's window frame from AppKit, top-left origin
    RGRect menuBounds;    // the largest on-screen menu window of this process, top-left origin
} RGStatusMenuProbe;
void rg_status_test_arm(double delay);
int rg_status_test_probe(RGStatusMenuProbe *out);
// rg_status_test_present applies Go's presentation to the started status menu (root)
// or to its first submenu, as the menu's opening does, with the focused window and the
// frontmost application given instead of read through Accessibility, and then clears
// the action items as the menu's closing does. Nothing is shown. It is a test hook for
// the opt-in GOWINDOWMANAGER_NATIVE_SOAK check and returns the number of items applied.
int rg_status_test_present(bool root, bool focused, uint32_t focusedWindowID, const char *bundleID, bool bundleIDAvailable, const char *appName);
int rg_status_take_removed(void);

// Settings window (listen --menu-bar, settings_window.go). The model is the JSON
// that Go builds: tabs of toggle, popup, slider, number, choices, button, label,
// section and shortcut recorder rows. A recorder suspends the registered shortcuts
// while it records and queues the keycode and modifier flags. rg_settings_show
// creates the window from it, or brings the open window forward and applies it, and
// activates the application; it returns -1 with err set when the model does not
// parse. rg_settings_update applies a model to the open window and does nothing
// when it is closed. rg_settings_take returns 1 with the oldest queued change (the
// control ID and its value), or 0. When either does not fit its buffer it returns -1,
// leaves the change queued and sets idNeeded and valueNeeded to the sizes, NUL
// included. rg_settings_close closes the window.
int rg_settings_show(const char *model, char *err, int errlen);
void rg_settings_update(const char *model);
int rg_settings_take(char *id, int idLen, char *value, int valueLen, int *idNeeded, int *valueNeeded);
void rg_settings_close(void);
// Test hooks: the key view loop's labels, a key sent to the window only, its visibility
// and its title.
int rg_settings_key_loop(char *buf, int len);
int rg_settings_send_key(int keyCode, unsigned long flags, const char *chars);
int rg_settings_is_visible(void);
// rg_settings_press_focused clicks the window's first responder when it is a button
// and reports whether it did; a test hook for the shortcut recorders.
int rg_settings_press_focused(void);
// rg_settings_queue_for_test queues a change as a control would; a test hook.
void rg_settings_queue_for_test(const char *controlID, const char *value);
void rg_settings_title(char *buf, int len);
// Test hooks for the shortcut recorders; they deliver events in this process only.
void rg_settings_set_quiet(int quiet);
int rg_settings_app_active(void);
int rg_settings_deliver_key(int down, int keyCode, unsigned long flags, const char *chars, int repeat);
int rg_settings_click(const char *controlID);
int rg_settings_row(const char *controlID, char *title, int titleLen, char *note, int noteLen);
void rg_settings_resign_key(void);
// rg_open_file opens a file with its default application. It returns 1 when
// NSWorkspace accepts it, 0 when it does not, and -1 for a path that is not valid
// UTF-8.
int rg_open_file(const char *path);
// Accessibility onboarding. rg_accessibility_trusted reports AXIsProcessTrusted.
// rg_accessibility_prompt shows the system prompt once (AXIsProcessTrustedWithOptions
// with kAXTrustedCheckOptionPrompt) and returns the trust state. rg_open_accessibility_settings
// opens the Accessibility pane and returns 1 when accepted. rg_pump_events runs the
// event loop for up to timeout_ms. Every call runs on the main thread.
int rg_accessibility_trusted(void);
int rg_accessibility_prompt(void);
int rg_open_accessibility_settings(void);
void rg_pump_events(int timeout_ms);
// Mouse-button shortcuts (upstream issue #8). rg_mouse_route is the C copy of the
// Go router. It decides one other-mouse event. event is RG_MOUSE_EVENT_*, button is
// the event button number, mods the Carbon modifier bits, and bound the bindings
// with count entries. held is the bit set of buttons with a swallowed press still
// down, which the call updates. It returns RG_MOUSE_PASS, RG_MOUSE_SWALLOW, or
// RG_MOUSE_TRIGGER with *index set to the matched binding.
typedef struct { int button; uint32_t mods; } RGMouseBinding;
typedef struct { int index; double x, y; uint32_t windowID; } RGMousePress;
enum { RG_MOUSE_EVENT_DOWN = 1, RG_MOUSE_EVENT_DRAGGED = 2, RG_MOUSE_EVENT_UP = 3 };
enum { RG_MOUSE_PASS = 0, RG_MOUSE_SWALLOW = 1, RG_MOUSE_TRIGGER = 2 };
int rg_mouse_route(int event, int button, uint32_t mods, const RGMouseBinding *bound, int count, uint32_t *held, int *index);
// rg_mouse_buttons_start installs the active tap on the main run loop, for other-mouse
// down, dragged and up events, and fails when it is already installed or cannot be
// created. rg_mouse_buttons_stop removes it and empties the queue. rg_mouse_buttons_bind
// replaces the bound set (at most 32 entries, -1 otherwise) and bumps the generation,
// so presses queued under the old set are dropped when taken. rg_mouse_buttons_held
// returns 1 while a swallowed press is still down. rg_mouse_buttons_take pops the
// oldest press of the current generation, with its location and the window under the
// pointer (0 when unknown), and returns 1, or 0 when none is queued.
int rg_mouse_buttons_start(char *err, int errlen);
void rg_mouse_buttons_stop(void);
int rg_mouse_buttons_bind(const RGMouseBinding *bindings, int count);
int rg_mouse_buttons_held(void);
int rg_mouse_buttons_take(RGMousePress *out);
// Window under a point, for upstream's getWindowElementUnderCursor. rg_window_list_open
// lists the on-screen windows in stacking order, front first, from CoreGraphics with
// the on-screen and desktop-element exclusions. Each record has the CGWindowID, the
// owning process, the window layer, the alpha, the owner name (empty when unavailable)
// and the bounds in the flipped space of rg_displays. A non-zero windowID lists only
// that window. rg_window_list_free releases the array. It returns -1 with the reason in
// err when the list is unavailable.
typedef struct { uint32_t windowID; int processID; int level; double alpha; RGRect bounds; char ownerName[256]; } RGListedWindow;
int rg_window_list_open(uint32_t windowID, RGListedWindow **windows, int *count, char *err, int errlen);
void rg_window_list_free(RGListedWindow *windows);
// rg_ax_window_at_point finds the Accessibility element under (x, y) and walks up to its
// window, as the title bar hit test does. It writes the window's retained handle, which
// the caller releases with rg_focused_close, its CGWindowID (0 when unavailable), its
// owning process and its frame. It returns -1 with the reason in err when there is no
// window. It never activates the application.
int rg_ax_window_at_point(double x, double y, void **handle, uint32_t *windowID, int *processID, RGRect *frame, char *err, int errlen);
// rg_pid_windows_open lists the Accessibility windows of a process, each with a retained
// handle, its CGWindowID (0 when unavailable) and its frame (empty when unreadable). The
// handles belong to the caller, which releases each with rg_focused_close, and
// rg_pid_windows_free releases the array only.
typedef struct { void *handle; uint32_t windowID; RGRect frame; } RGPidWindow;
int rg_pid_windows_open(int processID, RGPidWindow **windows, int *count, char *err, int errlen);
void rg_pid_windows_free(RGPidWindow *windows);
// rg_frontmost_pid writes the process identifier of the focused application, read
// through Accessibility as rg_frontmost_bundle_id reads its bundle. It returns -1 when
// there is none.
int rg_frontmost_pid(int *processID);
// rg_pid_bundle_id writes the bundle identifier of a running process, and available
// when it is set and fits. It returns -1 for an invalid buffer and 0 otherwise.
int rg_pid_bundle_id(int processID, char *bundleID, int bundleIDLen, bool *available);
// rg_enhanced_ui_set writes AXEnhancedUserInterface of the process processID, as
// the activation policy does for the application that became frontmost. Returns 0 on
// success and -1 otherwise, with the reason in err.
int rg_enhanced_ui_set(int processID, bool enabled, char *err, int errlen);
// Window animation element. The raw calls take a retained window handle, as
// rg_focused_open returns one, and return the AXError of the call (0 on success).
// rg_window_geometry_read reads the position and size, in one call when the application
// supports it. rg_window_position_read and rg_window_size_read read one each. The writes
// do not verify the result. rg_window_fullscreen_read reads AXFullScreen, false unless the
// read is a boolean. rg_window_set_timeout sets the messaging timeout in seconds.
// rg_window_adjust_begin opens the Enhanced UI bracket of the window's application, as
// upstream's beginAnimatedAdjustment does, and returns its scope, which
// rg_window_adjust_end closes; restoreAfter decides whether Enhanced UI is written back.
int rg_window_position_read(void *handle, double *x, double *y);
int rg_window_size_read(void *handle, double *w, double *h);
int rg_window_geometry_read(void *handle, RGRect *out);
int rg_window_write_position(void *handle, double x, double y);
int rg_window_write_size(void *handle, double w, double h);
int rg_window_fullscreen_read(void *handle, bool *fullScreen);
void rg_window_set_timeout(void *handle, double seconds);
void *rg_window_adjust_begin(void *handle, bool restoreAfter);
void rg_window_adjust_end(void *scope);
// rg_reduce_motion_enabled reports the Reduce Motion display setting.
bool rg_reduce_motion_enabled(void);
// rg_builtin_assistive_enabled returns 1 when VoiceOver or Switch Control is enabled.
int rg_builtin_assistive_enabled(void);
// rg_footprint_window_id writes the window number of the drag-snap overlay and returns 1,
// or returns 0 when the overlay has not been created, so the lookup never selects it.
int rg_footprint_window_id(uint32_t *windowID);
// rg_beep sounds the system alert, as upstream does when no window is under the pointer.
void rg_beep(void);

// Stage Manager (upstream StageUtil). rg_stage_state reads, as the current user and
// without writing, the GloballyEnabled and AutoHide keys of com.apple.WindowManager
// and the orientation of com.apple.dock. enabled is set only on macOS 13 or later,
// and stripShow is set when AutoHide is present and false. orientation is 0 for
// bottom or unset, 1 for left and 2 for right. rtl is set when the current locale's
// language reads right to left. Returns 0, or -1 for invalid arguments.
int rg_stage_state(bool *enabled, bool *stripShow, int *orientation, bool *rtl);
// rg_stage_groups writes the window identifiers of the groups of the Stage Manager
// strip: the strip is the first AXGroup child of the com.apple.WindowManager
// application whose frame lies in display (flipped, top-left space), or in any screen
// when display is NULL. Each group is the AXWindowsIDs of one AXButton of the strip's
// AXList. ids receives the identifiers of the groups in order and sizes the count of
// each group, both up to idCap and groupCap entries, and *idCount is the number of
// identifiers written. It returns the number of groups found (it may exceed groupCap),
// 0 when WindowManager is not running or has no strip, and -1 on invalid arguments.
int rg_stage_groups(const RGRect *display, uint32_t *ids, int idCap, int *sizes, int groupCap, int *idCount);
// Launch at login through SMAppService.mainApp, as upstream's LaunchOnLogin does
// for the app bundle. rg_smappservice_status returns the SMAppServiceStatus raw
// value: 0 not registered, 1 enabled, 2 requires approval, 3 not found. It returns
// -1 when the API is unavailable (before macOS 13). rg_smappservice_register and
// rg_smappservice_unregister return 0 on success and -1 otherwise, with the error's
// description written to err, NUL-terminated within errlen bytes. Neither is called
// by the tests; they change the user's login items.
int rg_smappservice_status(void);
int rg_smappservice_register(char *err, int errlen);
int rg_smappservice_unregister(char *err, int errlen);

#endif
