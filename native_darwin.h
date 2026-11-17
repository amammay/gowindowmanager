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
