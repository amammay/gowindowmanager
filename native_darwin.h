#include <stdbool.h>
typedef struct { double x, y, w, h; } RGRect;
typedef struct { void *handle; RGRect frame; int processID; } RGWindowInfo;
// Writes each screen's top safe-area inset (the notch height, 0 without one or
// before macOS 12) to topInsets, alongside frames and visible.
int rg_displays(RGRect *frames, RGRect *visible, double *topInsets, int cap, int *primary, char *err, int errlen);
// Writes the mouse location in the same global, top-flipped space as rg_displays
// frames. Returns 0 on success and -1 when there are no screens.
int rg_cursor_location(double *x, double *y);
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
int rg_focused_open(RGRect *out, void **handle, char *bundle_id, int bundle_id_len, bool *bundle_id_available, int *process_id, char *err, int errlen);
// Returns 0 on success, -2 when the window was moved but the application
// constrained it (the read-back frame is written to *actual), and -1 otherwise.
int rg_focused_apply(void *handle, RGRect target, RGRect *actual, char *err, int errlen);
void rg_focused_close(void *handle);
bool rg_focused_equal(void *a, void *b);
int rg_app_windows_open(int process_id, RGWindowInfo **windows, int *count, char *err, int errlen);
// Enumerates the eligible windows of every regular, unhidden running application
// in NSWorkspace order; each application's windows stay in Accessibility order.
// An application whose window list is unavailable is skipped. Returns -1 only
// when Accessibility is not trusted or memory cannot be allocated.
int rg_all_windows_open(RGWindowInfo **windows, int *count, char *err, int errlen);
// Raises one window with kAXRaiseAction. Returns 0 on success and -1 otherwise.
int rg_focused_raise(void *handle, char *err, int errlen);
void rg_app_windows_records_free(RGWindowInfo *windows);
int rg_hotkeys_start(const unsigned int *keys, const unsigned int *mods, int count, char *err, int errlen);
int rg_hotkeys_next(int timeout_ms);
int rg_hotkeys_stop(char *err, int errlen);
// Title bar double-click. rg_titlebar_start installs a listen-only tap for left
// mouse-up events and fails when a tap is already installed. rg_titlebar_take
// returns 1 and clears the pending click (global top-left coordinates) that the
// tap recorded for a second click in a double click, or 0 when none is pending.
int rg_titlebar_start(char *err, int errlen);
void rg_titlebar_stop(void);
int rg_titlebar_take(double *x, double *y);
// Describes the window under (x, y): its title bar frame (from the close button
// and window frame), the frame of its first toolbar child, and the role flags of
// the deepest element at the point. The window handle has the same type as
// rg_focused_open's and must be released with rg_focused_close. Returns 0 on
// success and -1 when no window resolves, with the reason in err.
typedef struct {
    RGRect titleBar; bool hasTitleBar;
    RGRect toolbar; bool hasToolbar;
    bool isWindow, isToolbar, isGroup, isTabGroup, isStaticText, isTitleBarSpacer;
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
