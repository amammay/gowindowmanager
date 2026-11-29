#!/usr/bin/env bash
#
# native_smoke.sh: opt-in native smoke suite for gowindowmanager on macOS.
#
# It is never run by CI and never by go test. It acts only on TextEdit documents
# and the helper window (case 9) that it creates, and it drives only the listener
# and one-shot commands it starts itself, with a temporary config and a private
# HOME for the listener's lock. The helper windows of cases 9, 10 and 12 to 14 are
# created by the script too, and case 15 shows only its own test process's panels. Case 11 has a helper hold Control+Option+Left as the exclusive
# owner, and its listeners bind only F20 and that Left, which fails.
# docs/native-validation.md describes the safety rules, the cases and how to read
# the results file.
#
# Usage:
#   GOWINDOWMANAGER_NATIVE_SMOKE=1 scripts/native_smoke.sh [--out DIR] [--binary PATH] [--include-apps] [--only N[,N...]]
#
# Compatible with the bash 3.2 that macOS ships: no associative arrays, no mapfile,
# and empty arrays are expanded with the ${arr[@]+"${arr[@]}"} form under set -u.

set -euo pipefail

TOL=2
TAB=$'\t'
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

usage() {
	cat <<'USAGE'
Usage: GOWINDOWMANAGER_NATIVE_SMOKE=1 scripts/native_smoke.sh [--out DIR] [--binary PATH] [--include-apps] [--only N[,N...]]

  --out DIR        directory for the results file (default ./native-smoke-results)
  --binary PATH    gowindowmanager binary to test (default: built from this checkout into a temp dir)
  --include-apps   also run case 4 against Calculator, when Calculator is already running.
                   This moves a window that the script did not create; see the runbook.
  --only N[,N...]  run only the listed cases (numbers 1 to 17); cases 2, 3 and 6 share one
                   listener and run together when any of them is listed.
USAGE
}

OUT_DIR="./native-smoke-results"
BIN=""
INCLUDE_APPS=0
ONLY=""
while (($# > 0)); do
	case "$1" in
	--out)
		[[ $# -ge 2 && -n "$2" ]] || { echo "native_smoke.sh: --out needs a directory" >&2; exit 2; }
		OUT_DIR="$2"
		shift 2
		;;
	--binary)
		[[ $# -ge 2 && -n "$2" ]] || { echo "native_smoke.sh: --binary needs a path" >&2; exit 2; }
		BIN="$2"
		shift 2
		;;
	--include-apps)
		INCLUDE_APPS=1
		shift
		;;
	--only)
		[[ $# -ge 2 && "$2" =~ ^[0-9]+(,[0-9]+)*$ ]] || { echo "native_smoke.sh: --only needs case numbers such as 9,16" >&2; exit 2; }
		ONLY=",$2,"
		shift 2
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		echo "native_smoke.sh: unknown argument: $1" >&2
		usage >&2
		exit 2
		;;
	esac
done

# Guard 1: the suite moves real windows, so it runs only when the caller opts in.
if [[ "${GOWINDOWMANAGER_NATIVE_SMOKE:-}" != "1" ]]; then
	echo "native_smoke.sh: refusing to run. This suite moves real windows on this Mac." >&2
	echo "Set GOWINDOWMANAGER_NATIVE_SMOKE=1 to confirm you want it to run." >&2
	exit 2
fi
if [[ "$(uname -s)" != "Darwin" ]]; then
	echo "native_smoke.sh: this suite needs macOS" >&2
	exit 2
fi
for tool in osascript clang sw_vers sysctl; do
	if ! command -v "$tool" >/dev/null 2>&1; then
		echo "native_smoke.sh: missing $tool (install the Xcode Command Line Tools)" >&2
		exit 2
	fi
done

# Everything the script writes lives in WORK and is removed on exit. The listener
# gets its own HOME, so its single-instance lock is in WORK and never collides with
# a real listener's lock under the user's ~/Library/Caches.
WORK="$(mktemp -d "${TMPDIR:-/tmp}/gowindowmanager-smoke.XXXXXX")"
SMOKE_HOME="$WORK/home"
LOCK_PATH="$SMOKE_HOME/Library/Caches/gowindowmanager/listen.lock"
HELPER="$WORK/rg-smoke-helper"
REPORT="$WORK/report.txt"
SUMMARY="$WORK/summary.txt"
mkdir -p "$SMOKE_HOME"
: >"$REPORT"
: >"$SUMMARY"
RUN_STARTED="$(date '+%Y-%m-%d %H:%M:%S %Z')"

# Every TextEdit document the script created, and every CoreGraphics window number
# of those documents. Only these windows may be on the display during case 7.
DOC_IDS=()
OWN_WINDOWS=()
LISTENER_PIDS=()
LISTENER_PID=""
HELPER_PIDS=()
HCUR_PID=""
HCUR_WIN=""
FRONT_SEEN=""
STOP_FAILED=0
CASE_ID=""
CASE_TITLE=""
CASE_STATUS=PASS
PREFLIGHT_BLOCK=""
REASON=""
FOCUS_STATE=""
LAST_OBS=""
# OUTCOME_LOG is the log of a listener in JSON diagnostics mode while check_step should
# wait for its records; STEPS_BLOCKED stops the remaining steps of a case.
OUTCOME_LOG=""
STEPS_BLOCKED=0
OFFENDERS=""
DOC_ID=""
DOC_TITLE=""
DOC_WIN=""
VX=0; VY=0; VW=0; VH=0
IVX=0; IVY=0; IVW=0; IVH=0
START_X=0; START_Y=0; START_W=0; START_H=0
START_FRAME=""
# Environment fields for the results file; write_results may run before capture.
COMMIT=unknown; MACOS_VERSION=unknown; MACOS_BUILD=unknown; MAC_MODEL=unknown
TERMINAL=unknown; AX_STATE=unknown; TEXTEDIT_VERSION=unknown; KEYBOARD=unknown
DISPLAYS="(not read)"; BIN_VERSION=unknown

on_exit() {
	local status=$?
	trap - EXIT
	local pid id
	for pid in ${LISTENER_PIDS[@]+"${LISTENER_PIDS[@]}"}; do
		stop_pid "$pid" || true
	done
	for pid in ${HELPER_PIDS[@]+"${HELPER_PIDS[@]}"}; do
		stop_pid "$pid" || true
	done
	for id in ${DOC_IDS[@]+"${DOC_IDS[@]}"}; do
		close_doc "$id"
	done
	write_results "$status" || true
	rm -rf "$WORK"
	exit "$status"
}
trap on_exit EXIT

# record ID STATUS TITLE prints a summary line and keeps it for the results file.
record() {
	printf '%s\t%s\t%s\n' "$1" "$2" "$3" >>"$SUMMARY"
	printf '%-8s %-14s %s\n' "$2" "$1" "$3"
}

detail() {
	printf '%s\n' "$*" >>"$REPORT"
}

section() {
	printf '\n### Case %s: %s\n' "$1" "$2" >>"$REPORT"
}

# begin_case / end_case bracket one case. mark keeps the worst status seen.
begin_case() {
	CASE_ID="$1"
	CASE_TITLE="$2"
	CASE_STATUS=PASS
	STEPS_BLOCKED=0
	section "$1" "$2"
}

mark() {
	case "$1" in
	FAIL) CASE_STATUS=FAIL ;;
	BLOCKED)
		if [[ "$CASE_STATUS" != FAIL ]]; then CASE_STATUS=BLOCKED; fi
		;;
	SKIP)
		if [[ "$CASE_STATUS" == PASS ]]; then CASE_STATUS=SKIP; fi
		;;
	esac
	detail "[$1] $2"
}

end_case() {
	record "$CASE_ID" "$CASE_STATUS" "$CASE_TITLE"
}

skip_case() { # id title reason
	section "$1" "$2"
	detail "[SKIP] $3"
	record "$1" SKIP "$2 (skipped: $3)"
}

stop_pid() {
	local pid="$1" i
	kill -0 "$pid" 2>/dev/null || return 0
	kill -TERM "$pid" 2>/dev/null || true
	for i in $(seq 1 50); do
		kill -0 "$pid" 2>/dev/null || break
		sleep 0.1
	done
	if kill -0 "$pid" 2>/dev/null; then
		kill -KILL "$pid" 2>/dev/null || true
		STOP_FAILED=1
	fi
	wait "$pid" 2>/dev/null || true
	return 0
}

close_doc() { # document id
	osascript "$WORK/close_doc.applescript" "$1" >/dev/null 2>&1 || true
}

lock_state() { # prints free or held for the listener lock in SMOKE_HOME
	if "$HELPER" lockprobe "$LOCK_PATH" >/dev/null 2>&1; then
		echo free
	else
		echo held
	fi
}

# is_own_window NUMBER: 0 when the CoreGraphics window was created by this run.
is_own_window() {
	local w
	for w in ${OWN_WINDOWS[@]+"${OWN_WINDOWS[@]}"}; do
		[[ "$w" == "$1" ]] && return 0
	done
	return 1
}

# frame_of NUMBER prints "x y w h" for a window on screen, or nothing.
frame_of() {
	"$HELPER" windows | awk -F'\t' -v n="$1" '$1 == n { printf "%s %s %s %s", $4, $5, $6, $7; exit }' || true
}

# frame_close ACTUAL EXPECTED: 0 when all four values are within TOL points.
frame_close() {
	awk -v a="$1" -v b="$2" -v tol="${3:-$TOL}" 'BEGIN {
		n = split(a, A, " "); m = split(b, B, " ")
		if (n != 4 || m != 4) exit 1
		for (i = 1; i <= 4; i++) { d = A[i] - B[i]; if (d < 0) d = -d; if (d > tol) exit 1 }
		exit 0
	}'
}

# geom SPEC [width height]: the expected frame on the primary visible frame.
# left:F and right:F are a side fraction, rest:F is the complement of left:F,
# topleft is a quarter, center keeps the given size.
geom() {
	awk -v X="$VX" -v Y="$VY" -v W="$VW" -v H="$VH" -v spec="$1" -v cw="${2:-0}" -v ch="${3:-0}" 'BEGIN {
		split(spec, p, ":"); f = p[2] + 0
		if (p[1] == "left") printf "%.2f %.2f %.2f %.2f", X, Y, W * f, H
		else if (p[1] == "right") printf "%.2f %.2f %.2f %.2f", X + W * (1 - f), Y, W * f, H
		else if (p[1] == "rest") printf "%.2f %.2f %.2f %.2f", X + W * f, Y, W * (1 - f), H
		else if (p[1] == "topleft") printf "%.2f %.2f %.2f %.2f", X, Y, W / 2, H / 2
		else if (p[1] == "center") printf "%.2f %.2f %.2f %.2f", X + (W - cw) / 2, Y + (H - ch) / 2, cw, ch
		else exit 1
	}'
}

# wait_frame WINDOW EXPECTED [TENTHS] [TOL]: polls until the window matches. Prints the
# last observed frame and returns 0 on a match.
wait_frame() {
	local i obs=""
	for ((i = 0; i < ${3:-30}; i++)); do
		obs="$(frame_of "$1")"
		if [[ -n "$obs" ]] && frame_close "$obs" "$2" "${4:-$TOL}"; then
			printf '%s' "$obs"
			return 0
		fi
		sleep 0.1
	done
	printf '%s' "${obs:-not on screen}"
	return 1
}

# check_frame LABEL WINDOW EXPECTED: waits for the frame and records it. Never fails the script.
check_frame() {
	local obs
	if obs="$(wait_frame "$2" "$3" 30)"; then
		detail "$1: requested $3, observed $obs (match)"
	else
		mark FAIL "$1: requested $3, observed $obs"
	fi
	LAST_OBS="$obs"
	return 0
}

# ensure_focus TITLE: 0 when TextEdit is frontmost with the test window focused.
ensure_focus() {
	local state
	state="$(osascript "$WORK/focus.applescript" "$1" 2>/dev/null)" || {
		FOCUS_STATE="osascript failed"
		return 1
	}
	FOCUS_STATE="$state"
	[[ "$state" == "TextEdit|$1" ]]
}

# press_key TITLE KEYCODE: sends Control+Option+KEYCODE only while the test window is focused.
# FOCUS_STATE ends in |sent when the key went out.
press_key() {
	local i
	for i in 1 2 3; do
		# One script checks focus and sends the key, so focus has as little time as
		# possible to move between the two.
		FOCUS_STATE="$(osascript "$WORK/focus.applescript" "$1" "$2" 2>/dev/null)" || FOCUS_STATE="osascript failed"
		[[ "$FOCUS_STATE" == "TextEdit|$1|sent" ]] && return 0
		sleep 0.3
	done
	return 1
}

# outcome_count prints how many placement_outcome records OUTCOME_LOG holds.
outcome_count() {
	grep -c '"type":"placement_outcome"' "$OUTCOME_LOG" 2>/dev/null || true
}

# wait_outcome BEFORE: waits up to 5 s for a placement_outcome record after the first
# BEFORE ones, and prints that record. Returns 1 when none arrives.
wait_outcome() {
	local i rec
	for ((i = 0; i < 50; i++)); do
		rec="$(grep '"type":"placement_outcome"' "$OUTCOME_LOG" 2>/dev/null | sed -n "$(($1 + 1))p" || true)"
		if [[ -n "$rec" ]]; then
			printf '%s' "$rec"
			return 0
		fi
		sleep 0.1
	done
	return 1
}

# outcome_field RECORD NAME prints a string field of a placement_outcome record.
outcome_field() {
	printf '%s' "$1" | sed -n "s/.*\"$2\":\"\([^\"]*\)\".*/\1/p"
}

# frontmost_bundle prints the bundle identifier of the frontmost application.
frontmost_bundle() {
	osascript -e 'tell application "System Events" to get bundle identifier of first application process whose frontmost is true' 2>/dev/null || true
}

# check_outcome LABEL BEFORE: with OUTCOME_LOG set (a listener in JSON diagnostics
# mode), waits for the listener's record of the action just sent and returns 0 when it
# placed a TextEdit window. The listener places whichever window is focused when it
# handles the action, so focus can move to another app after ensure_focus and the
# action then lands there, leaving the test window one step behind. That step and the
# rest of the case are BLOCKED, and the misplaced window is put back with a restore
# URL (no synthetic input) while its app is still frontmost. No record at all is a FAIL.
check_outcome() {
	local rec app status front
	[[ -n "$OUTCOME_LOG" ]] || return 0
	if ! rec="$(wait_outcome "$2")"; then
		mark FAIL "$1: the listener recorded no action within 5 s"
		STEPS_BLOCKED=1
		return 1
	fi
	app="$(outcome_field "$rec" app_bundle_id)"
	[[ "$app" == com.apple.TextEdit ]] && return 0
	status="$(outcome_field "$rec" status)"
	mark BLOCKED "$1: focus moved before the listener acted, so it handled the action for ${app:-no app} (status $status)"
	STEPS_BLOCKED=1
	if [[ -n "$app" && ("$status" == applied || "$status" == constrained) ]]; then
		front="$(frontmost_bundle)"
		if [[ "$front" == "$app" ]] &&
			"$HELPER" geturl "$LISTENER_PID" "gowindowmanager://execute-action?name=restore" >/dev/null 2>&1 &&
			rec="$(wait_outcome "$(($2 + 1))")"; then
			detail "  restored the $app window: $(outcome_field "$rec" status) for $(outcome_field "$rec" app_bundle_id)"
		else
			detail "  could not restore the $app window (frontmost is now ${front:-unknown}); check it by hand"
		fi
	fi
	return 1
}

# check_step LABEL TITLE WINDOW KEYCODE EXPECTED: presses the shortcut and checks the
# frame, after check_outcome when OUTCOME_LOG is set.
check_step() {
	local before=0
	if ((STEPS_BLOCKED)); then
		mark BLOCKED "$1: not run after an earlier step failed or was blocked"
		return 0
	fi
	[[ -n "$OUTCOME_LOG" ]] && before="$(outcome_count)"
	if ! press_key "$2" "$4"; then
		mark BLOCKED "$1: key not sent, focus was $FOCUS_STATE"
		STEPS_BLOCKED=1
		return 0
	fi
	check_outcome "$1" "$before" || return 0
	check_frame "$1" "$3" "$5"
}

# set_frame_until TITLE WINDOW X Y W H EXPECTED: writes the frame through System
# Events up to five times, 0.3 s apart, until the window reports EXPECTED.
set_frame_until() {
	local i
	for ((i = 0; i < 5; i++)); do
		osascript "$WORK/set_frame.applescript" "$1" "$3" "$4" "$5" "$6" >/dev/null 2>&1 || return 1
		sleep 0.3
		if wait_frame "$2" "$7" 3 >/dev/null; then
			return 0
		fi
	done
	return 1
}

# new_test_doc: creates one TextEdit document and sets DOC_ID, DOC_TITLE and DOC_WIN.
# The new window is the only layer-0 TextEdit window that appeared since the snapshot.
new_test_doc() {
	local before line num count i
	before="$WORK/before-$RANDOM$RANDOM.txt"
	"$HELPER" windows | awk -F'\t' '$8 == "TextEdit" && $3 == 0 { print $1 }' >"$before" || true
	line="$(osascript "$WORK/make_doc.applescript")" || return 1
	DOC_ID="${line%%"$TAB"*}"
	DOC_TITLE="${line#*"$TAB"}"
	DOC_IDS+=("$DOC_ID")
	case "$DOC_TITLE" in
	*[!A-Za-z0-9\ ]*) return 1 ;;
	esac
	DOC_WIN=""
	for ((i = 0; i < 30; i++)); do
		num="$("$HELPER" windows | awk -F'\t' '$8 == "TextEdit" && $3 == 0 { print $1 }' | grep -vxF -f "$before" || true)"
		count="$(printf '%s\n' "$num" | grep -c . || true)"
		if [[ "$count" == 1 ]]; then
			DOC_WIN="$num"
			break
		fi
		sleep 0.1
	done
	[[ -n "$DOC_WIN" ]] || return 1
	OWN_WINDOWS+=("$DOC_WIN")
	return 0
}

# start_test_window: a new document, placed at the start frame and focused.
# Sets DOC_* and REASON, and returns 1 when the window cannot be used safely.
start_test_window() {
	new_test_doc || {
		REASON="could not identify exactly one new TextEdit window"
		return 1
	}
	if [[ "$(osascript "$WORK/count_title.applescript" "$DOC_TITLE" 2>/dev/null || echo 0)" != 1 ]]; then
		REASON="title $DOC_TITLE is not unique among TextEdit windows"
		return 1
	fi
	# A new TextEdit window overrides the first frame write while it opens, so
	# the write is repeated until the window keeps the start frame.
	if ! set_frame_until "$DOC_TITLE" "$DOC_WIN" "$START_X" "$START_Y" "$START_W" "$START_H" "$START_FRAME"; then
		REASON="could not set the test window frame"
		return 1
	fi
	if ! ensure_focus "$DOC_TITLE"; then
		REASON="could not focus the test window ($FOCUS_STATE)"
		return 1
	fi
	if ! wait_frame "$DOC_WIN" "$START_FRAME" 30 >/dev/null; then
		REASON="test window did not reach the start frame $START_FRAME"
		return 1
	fi
	return 0
}

close_test_window() {
	close_doc "$DOC_ID"
}

# start_listener CONFIG LOG: starts listen with a temporary config (empty for none)
# and waits until it reports that it started and is still running.
start_listener() {
	local cfg="$1" log="$2" i
	shift 2
	if [[ -n "$cfg" ]]; then
		HOME="$SMOKE_HOME" "$BIN" listen --config "$cfg" "$@" >"$log" 2>&1 &
	else
		HOME="$SMOKE_HOME" "$BIN" listen "$@" >"$log" 2>&1 &
	fi
	LISTENER_PID=$!
	LISTENER_PIDS+=("$LISTENER_PID")
	for i in $(seq 1 100); do
		if grep -q "Starting shortcut listener" "$log" 2>/dev/null; then
			# The start line is printed before the shortcuts are registered.
			sleep 0.7
			kill -0 "$LISTENER_PID" 2>/dev/null
			return $?
		fi
		kill -0 "$LISTENER_PID" 2>/dev/null || return 1
		sleep 0.1
	done
	return 1
}

# display_offenders: layer-0 windows that intersect the primary visible frame, as "number TAB owner".
display_offenders() {
	"$HELPER" windows | awk -F'\t' -v X="$VX" -v Y="$VY" -v W="$VW" -v H="$VH" '
		$3 == 0 {
			ix = ($4 + $6 < X + W ? $4 + $6 : X + W) - ($4 > X ? $4 : X)
			iy = ($5 + $7 < Y + H ? $5 + $7 : Y + H) - ($5 > Y ? $5 : Y)
			if (ix > 0 && iy > 0) print $1 "\t" $8
		}' || true
}

# guard_display: 0 only when every window on the display belongs to this run's documents.
# OFFENDERS lists the windows that failed the check.
guard_display() {
	local num owner list=""
	while IFS="$TAB" read -r num owner; do
		[[ -z "$num" ]] && continue
		is_own_window "$num" || list="$list $owner(#$num);"
	done < <(display_offenders)
	OFFENDERS="$list"
	[[ -z "$list" ]]
}

write_config() { # path, then the document on stdin
	cat >"$1"
}

# block_all REASON: marks every automated case BLOCKED when the preflight fails.
block_all() {
	local id title
	for id in "1" "2" "3" "4" "5" "6" "7" "8" "9" "10" "11"; do
		case "$id" in
		1) title="one-shot placements" ;;
		2) title="listener repeated Left and Return" ;;
		3) title="restore after a listener placement" ;;
		4) title="fixed-size window in another app" ;;
		5) title="window animation frames" ;;
		6) title="URL delivery of execute-action and restore" ;;
		7) title="cooperative neighbour resize" ;;
		8) title="single instance lock" ;;
		9) title="fixed-size and minimum-size windows the script creates (AX-02)" ;;
		10) title="animations on script-created windows: rapid retarget and constrained settlement (AN-01, AN-03)" ;;
		11) title="shortcut conflict: Carbon exclusive owner, failed start and rollback (HK-01)" ;;
		esac
		section "$id" "$title"
		detail "[BLOCKED] $1"
		record "$id" BLOCKED "$title ($1)"
	done
}

# ---------------------------------------------------------------------------
# Test cases
# ---------------------------------------------------------------------------

# Case 1: one-shot placements on the focused test window.
one_shot_case() { # action geometry-spec [width height]
	local action="$1" spec="$2" cw="${3:-0}" ch="${4:-0}" expected rc out
	begin_case "1/$action" "one-shot $action on the focused test window"
	if ! start_test_window; then
		mark BLOCKED "$REASON"
		close_test_window
		end_case
		return 0
	fi
	expected="$(geom "$spec" "$cw" "$ch")"
	out="$(HOME="$SMOKE_HOME" "$BIN" "$action" 2>&1)" && rc=0 || rc=$?
	detail "command: $BIN $action (no --config), focus: $FOCUS_STATE"
	detail "stdout/stderr (exit $rc): ${out:-<empty>}"
	if ((rc != 0)); then
		mark FAIL "one-shot exited $rc"
	fi
	check_frame "one-shot $action" "$DOC_WIN" "$expected"
	close_test_window
	end_case
}

# Case 2 and 3 and 6 share one listener with a temporary config.
main_listener_group() {
	local cfg="$SMOKE_HOME/main-config.json" log="$WORK/main-listener.log"
	write_config "$cfg" <<'JSON'
{
  "version": 1,
  "subsequentExecutionMode": "resize",
  "shortcuts": [
    {"key": "Left", "modifiers": ["Control", "Option"], "action": "left-half"},
    {"key": "Right", "modifiers": ["Control", "Option"], "action": "right-half"},
    {"key": "Return", "modifiers": ["Control", "Option"], "action": "maximize"},
    {"key": "Delete", "modifiers": ["Control", "Option"], "action": "restore"}
  ]
}
JSON
	# JSON diagnostics give one placement_outcome record per action, which check_outcome
	# waits for (see there).
	if ! GOWINDOWMANAGER_DIAGNOSTICS=json start_listener "$cfg" "$log" --menu-bar; then
		for id in 2 3 6; do
			begin_case "$id" "listener case (main config)"
			mark BLOCKED "listener did not start: $(tr '\n' ' ' <"$log")"
			end_case
		done
		return 0
	fi
	detail "listener pid $LISTENER_PID, config (temporary): $cfg, HOME $SMOKE_HOME"
	OUTCOME_LOG="$log"
	case_repeat_left
	case_restore
	case_url
	OUTCOME_LOG=""
	stop_pid "$LISTENER_PID"
	detail "listener log after shutdown:"
	sed 's/^/    /' "$log" >>"$REPORT" || true
}

# Case 2: Left x3 cycles 1/2, 2/3, 1/3; Return maximizes; a fresh window takes Right.
case_repeat_left() {
	begin_case 2 "listener repeated Left (resize mode 1/2 -> 2/3 -> 1/3), Return, Right"
	if ! start_test_window; then
		mark BLOCKED "$REASON"
	else
		check_step "Left 1" "$DOC_TITLE" "$DOC_WIN" 123 "$(geom left:0.5)"
		check_step "Left 2" "$DOC_TITLE" "$DOC_WIN" 123 "$(geom left:0.6666666667)"
		check_step "Left 3" "$DOC_TITLE" "$DOC_WIN" 123 "$(geom left:0.3333333333)"
		check_step "Return" "$DOC_TITLE" "$DOC_WIN" 36 "$(geom left:1)"
		close_test_window
		if start_test_window; then
			check_step "Right on a fresh window" "$DOC_TITLE" "$DOC_WIN" 124 "$(geom right:0.5)"
		else
			mark BLOCKED "$REASON"
		fi
	fi
	close_test_window
	end_case
}

# Case 3: a listener Left placement followed by the restore shortcut returns to the start frame.
case_restore() {
	begin_case 3 "restore after a listener placement (Control+Option+Delete)"
	if ! start_test_window; then
		mark BLOCKED "$REASON"
	else
		check_step "Left" "$DOC_TITLE" "$DOC_WIN" 123 "$(geom left:0.5)"
		check_step "restore" "$DOC_TITLE" "$DOC_WIN" 51 "$START_FRAME"
	fi
	close_test_window
	end_case
}

# Case 6: GetURL Apple events sent to the listener pid, not through LaunchServices.
case_url() {
	local output action expected before
	begin_case 6 "URL delivery: gowindowmanager://execute-action to the listener pid, then restore"
	if ! start_test_window; then
		mark BLOCKED "$REASON"
	else
		for action in left-half restore; do
			if [[ "$action" == left-half ]]; then expected="$(geom left:0.5)"; else expected="$START_FRAME"; fi
			if ((STEPS_BLOCKED)); then
				mark BLOCKED "URL $action: not run after an earlier step failed or was blocked"
				continue
			fi
			# The URL acts on the focused window, so focus is checked right before it.
			if ! ensure_focus "$DOC_TITLE"; then
				mark BLOCKED "URL $action: not sent, focus was $FOCUS_STATE"
				STEPS_BLOCKED=1
				continue
			fi
			before="$(outcome_count)"
			if output="$("$HELPER" geturl "$LISTENER_PID" "gowindowmanager://execute-action?name=$action" 2>&1)"; then
				detail "sent GetURL execute-action?name=$action to pid $LISTENER_PID"
				check_outcome "URL $action" "$before" && check_frame "URL $action" "$DOC_WIN" "$expected"
			else
				mark FAIL "GetURL send failed for $action: ${output:-no error details}"
			fi
		done
	fi
	close_test_window
	end_case
}

# Case 4: a fixed-size window in another app. Runs only with --include-apps and only
# when Calculator is already running; the script never launches it.
case_fixed_size() {
	local id="4" title="maximize on a fixed-size window in Calculator (--include-apps only)"
	if ((INCLUDE_APPS != 1)); then
		skip_case "$id" "$title" "needs --include-apps; it moves a Calculator window the script did not create"
		return 0
	fi
	if ! pgrep -x Calculator >/dev/null 2>&1; then
		skip_case "$id" "$title" "Calculator is not running, and the script does not launch other apps"
		return 0
	fi
	begin_case "$id" "$title"
	local front calc_win expected out rc obs
	osascript -e 'tell application "Calculator" to activate' >/dev/null 2>&1 || true
	sleep 0.5
	front="$(osascript -e 'tell application "System Events" to name of first application process whose frontmost is true' 2>/dev/null || true)"
	calc_win="$("$HELPER" windows | awk -F'\t' '$8 == "Calculator" && $3 == 0 { print $1; exit }' || true)"
	if [[ "$front" != "Calculator" || -z "$calc_win" ]]; then
		mark BLOCKED "Calculator is not frontmost with a layer-0 window (front: $front)"
	else
		expected="$(geom left:1)"
		out="$(HOME="$SMOKE_HOME" "$BIN" maximize 2>&1)" && rc=0 || rc=$?
		detail "command: $BIN maximize (no --config) with Calculator focused"
		detail "stdout/stderr (exit $rc): ${out:-<empty>}"
		if obs="$(wait_frame "$calc_win" "$expected" 20)"; then
			detail "requested $expected, observed $obs (match)"
		elif ((rc != 0)) && printf '%s' "$out" | grep -qi 'constrain'; then
			detail "constrained placement reported (observed $obs, requested $expected)"
		else
			mark FAIL "requested $expected, observed $obs, exit $rc"
		fi
		detail "NOTE: this moved a Calculator window. Restore it by hand."
	fi
	end_case
}

# Case 5: experimental animations; sample the frame during a left-half move.
case_animations() {
	begin_case 5 "experimental window animations: intermediate frames and exact final frame"
	local cfg="$SMOKE_HOME/animation-config.json" log="$WORK/animation-listener.log"
	local samples="$WORK/animation-samples.txt" final intermediate sampler start_t
	write_config "$cfg" <<'JSON'
{
  "version": 1,
  "experimentalWindowAnimations": true,
  "windowSnapping": false,
  "shortcuts": [
    {"key": "Left", "modifiers": ["Control", "Option"], "action": "left-half"},
    {"key": "Delete", "modifiers": ["Control", "Option"], "action": "restore"}
  ]
}
JSON
	if ! start_listener "$cfg" "$log"; then
		mark BLOCKED "listener did not start: $(tr '\n' ' ' <"$log")"
		end_case
		return 0
	fi
	if ! start_test_window; then
		mark BLOCKED "$REASON"
	else
		final="$(geom left:0.5)"
		# Start sampling before System Events sends the shortcut. Write one
		# frame per line so awk can distinguish intermediate frames.
		(
			start_t=$SECONDS
			while ((SECONDS - start_t < 4)); do
				printf '%s\n' "$(frame_of "$DOC_WIN")"
				sleep 0.03
			done
		) >"$samples" &
		sampler=$!
		if press_key "$DOC_TITLE" 123; then
			wait "$sampler"
			intermediate="$(awk -v s="$START_FRAME" -v f="$final" -v tol="$TOL" '
				function near(a, b,   A, B, i, d) {
					split(a, A, " "); split(b, B, " ")
					for (i = 1; i <= 4; i++) { d = A[i] - B[i]; if (d < 0) d = -d; if (d > tol) return 0 }
					return 1
				}
				NF == 4 && !near($0, s) && !near($0, f) { seen[int($1 + 0.5) " " int($2 + 0.5) " " int($3 + 0.5) " " int($4 + 0.5)] = 1 }
				END { n = 0; for (k in seen) n++; print n }' "$samples")"
			detail "samples taken: $(grep -c . "$samples" || true), distinct intermediate frames: $intermediate"
			if ((intermediate >= 2)); then
				detail "[PASS] at least two intermediate frames were observed"
			else
				mark FAIL "only $intermediate distinct intermediate frames, need 2"
			fi
			check_frame "animated left-half final" "$DOC_WIN" "$final"
			check_step "animated restore" "$DOC_TITLE" "$DOC_WIN" 51 "$START_FRAME"
		else
			wait "$sampler"
			mark BLOCKED "key not sent, focus was $FOCUS_STATE"
		fi
	fi
	close_test_window
	stop_pid "$LISTENER_PID"
	end_case
}

# Case 7: cooperative neighbour resize, guarded so that only this run's windows are on the display.
cooperative_case() {
	begin_case 7 "cooperative resize: repeated Left gives the neighbour the complement"
	local cfg="$SMOKE_HOME/cooperative-config.json" log="$WORK/cooperative-listener.log"
	local half_w rest_w right_x A_TITLE A_WIN A_ID B_TITLE B_WIN B_ID spec
	half_w="$(awk -v w="$IVW" 'BEGIN { printf "%d", w / 2 }')"
	rest_w="$(awk -v w="$IVW" -v h="$half_w" 'BEGIN { printf "%d", w - h }')"
	right_x="$(awk -v x="$IVX" -v h="$half_w" 'BEGIN { printf "%d", x + h }')"
	write_config "$cfg" <<'JSON'
{
  "version": 1,
  "cooperativeCornerResize": true,
  "subsequentExecutionMode": "resize",
  "shortcuts": [
    {"key": "Left", "modifiers": ["Control", "Option"], "action": "left-half"}
  ]
}
JSON
	# Two windows side by side, both created by this run.
	if ! new_test_doc; then
		mark BLOCKED "could not identify the first test window"
		end_case
		return 0
	fi
	A_TITLE="$DOC_TITLE"
	A_WIN="$DOC_WIN"
	A_ID="$DOC_ID"
	if ! new_test_doc; then
		mark BLOCKED "could not identify the second test window"
		close_doc "$A_ID"
		end_case
		return 0
	fi
	B_TITLE="$DOC_TITLE"
	B_WIN="$DOC_WIN"
	B_ID="$DOC_ID"
	set_frame_until "$A_TITLE" "$A_WIN" "$IVX" "$IVY" "$half_w" "$IVH" "$IVX $IVY $half_w $IVH" || true
	set_frame_until "$B_TITLE" "$B_WIN" "$right_x" "$IVY" "$rest_w" "$IVH" "$right_x $IVY $rest_w $IVH" || true
	sleep 0.5
	if ! guard_display; then
		mark SKIP "other windows intersect the primary display, so the neighbour could be moved:$OFFENDERS"
		close_doc "$A_ID"
		close_doc "$B_ID"
		end_case
		return 0
	fi
	detail "guard: only this run's TextEdit windows intersect the primary visible frame"
	if ! start_listener "$cfg" "$log"; then
		mark BLOCKED "listener did not start: $(tr '\n' ' ' <"$log")"
	else
		for spec in 0.5 0.6666666667 0.3333333333; do
			check_step "left window, left:$spec" "$A_TITLE" "$A_WIN" 123 "$(geom left:$spec)"
			check_frame "neighbour, rest:$spec" "$B_WIN" "$(geom rest:$spec)"
		done
		stop_pid "$LISTENER_PID"
	fi
	close_doc "$A_ID"
	close_doc "$B_ID"
	end_case
}

# Case 8: a second listen while the first holds the lock. The holder is signalled
# with SIGUSR1 and the second process exits 0. The refused-with-PID error appears
# only when the signal cannot be sent, so it is not the expected path here.
single_instance_case() {
	begin_case 8 "single instance: a second listen signals the holder and exits"
	local log="$WORK/single-holder.log" lpid out2 rc2 lockpid
	if ! start_listener "" "$log"; then
		mark BLOCKED "holder listener did not start: $(tr '\n' ' ' <"$log")"
		end_case
		return 0
	fi
	lpid="$LISTENER_PID"
	out2="$(HOME="$SMOKE_HOME" "$BIN" listen 2>&1)" && rc2=0 || rc2=$?
	sleep 0.5
	lockpid="$(tr -d '[:space:]' <"$LOCK_PATH" 2>/dev/null || true)"
	detail "holder pid $lpid; second listen exit $rc2"
	detail "second listen stdout/stderr: ${out2:-<empty>}"
	detail "lock file holds: ${lockpid:-<unreadable>}"
	if ((rc2 != 0)); then
		mark FAIL "second listen exited $rc2"
	elif ! printf '%s' "$out2" | grep -q "asked the running listener (pid $lpid)"; then
		mark FAIL "second listen did not report the holder pid $lpid"
	fi
	if [[ "$lockpid" != "$lpid" ]]; then
		mark FAIL "lock file does not name the holder ($lockpid)"
	fi
	if ! grep -q "relaunch: no menu bar item or --config file to open" "$log"; then
		mark FAIL "holder did not log the relaunch route"
	fi
	detail "holder log:"
	sed 's/^/    /' "$log" >>"$REPORT" || true
	stop_pid "$lpid"
	if [[ "$(lock_state)" == free ]]; then
		detail "lock released after the holder exited"
	else
		mark FAIL "lock still held after the holder exited"
	fi
	end_case
}

# Case 9: AX-02 with a window the script creates. The helper's fixedwindow mode owns
# one fixed-size window and one minimum-size window, so no other app is touched and
# --include-apps is not needed. gowindowmanager runs only while that helper is frontmost.

frontmost_pid() {
	osascript -e 'tell application "System Events" to unix id of first application process whose frontmost is true' 2>/dev/null || true
}

# bring_pid_forward PID: asks System Events to make PID frontmost. An app that holds
# focus (such as the one running this script) can refuse a direct hand-off, so after a
# failed attempt Finder is made frontmost first; that moves no windows, and the
# caller still checks the frontmost pid before running any command.
bring_pid_forward() {
	osascript -e "tell application \"System Events\" to set frontmost of (first application process whose unix id is $1) to true" >/dev/null 2>&1 || true
	sleep 0.2
	[[ "$(frontmost_pid)" == "$1" ]] && return 0
	osascript -e 'tell application "System Events" to set frontmost of process "Finder" to true' >/dev/null 2>&1 || true
	sleep 0.2
	osascript -e "tell application \"System Events\" to set frontmost of (first application process whose unix id is $1) to true" >/dev/null 2>&1 || true
}

# settled_frame WINDOW: the frame once two reads 0.1 s apart agree, else the last read.
settled_frame() {
	local i prev="" cur=""
	for ((i = 0; i < 30; i++)); do
		cur="$(frame_of "$1")"
		if [[ -n "$cur" && "$cur" == "$prev" ]]; then
			printf '%s' "$cur"
			return 0
		fi
		prev="$cur"
		sleep 0.1
	done
	printf '%s' "${cur:-not on screen}"
	return 1
}

# fixed_subcase LABEL MODE W H ACTION TITLE: one helper window, one one-shot command.
# A fixed window must keep W x H inside the visible frame. A minimum-size window must
# keep at least W x H, and stay horizontally inside the visible frame when it fits.
# A nonzero exit is accepted only with a constrained-placement report.
fixed_subcase() {
	local label="$1" mode="$2" w="$3" h="$4" action="$5" title="$6"
	local out_file="$WORK/$label.helper.out" log="$WORK/$label.helper.log"
	local hpid hreport hwin front i out rc obs verdict
	"$HELPER" fixedwindow "$mode" "$w" "$h" "$title" >"$out_file" 2>"$log" &
	hpid=$!
	HELPER_PIDS+=("$hpid")
	for ((i = 0; i < 50; i++)); do
		grep -q "$TAB" "$out_file" 2>/dev/null && break
		sleep 0.1
	done
	if ! grep -q "$TAB" "$out_file" 2>/dev/null; then
		stop_pid "$hpid"
		mark BLOCKED "$label: the helper printed no window line within 5 s: $(tr '\n' ' ' <"$log")"
		return 0
	fi
	IFS="$TAB" read -r hwin hreport <"$out_file" || true
	OWN_WINDOWS+=("$hwin")
	detail "$label: helper pid $hpid (reported ${hreport:-?}), window number $hwin, mode $mode, initial ${w}x${h}"

	# macOS 14+ refuses self-activation from an unbundled process, so the helper is
	# brought forward through System Events by its pid, as the TextEdit window is.
	front=""
	for ((i = 0; i < 60; i++)); do
		front="$(frontmost_pid)"
		[[ "$front" == "$hpid" ]] && break
		if ((i % 5 == 0)); then
			bring_pid_forward "$hpid"
		fi
		sleep 0.1
	done
	if [[ "$front" != "$hpid" ]]; then
		stop_pid "$hpid"
		mark BLOCKED "$label: helper window did not become frontmost (frontmost pid: ${front:-unknown}); gowindowmanager was not run"
		return 0
	fi
	# A just-activated helper can be frontmost before its window is the focused
	# Accessibility window, so give activation a moment to finish.
	sleep 0.3
	# Check again immediately before the command, so a focus change cannot send it to another app.
	front="$(frontmost_pid)"
	if [[ "$front" != "$hpid" ]]; then
		stop_pid "$hpid"
		mark BLOCKED "$label: frontmost pid changed to ${front:-unknown} before the command; gowindowmanager was not run"
		return 0
	fi
	# W x H is the content size; the frame adds the title bar, so a fixed window's
	# size is checked against its frame read just before the command.
	local before
	before="$(settled_frame "$hwin")" || true
	detail "$label: frame before the command $before"
	if [[ "$mode" == fixed ]]; then
		read -r _ _ w h <<<"$before"
		w="${w%.*}" h="${h%.*}"
	fi

	out="$(HOME="$SMOKE_HOME" "$BIN" "$action" 2>&1)" && rc=0 || rc=$?
	detail "command: $BIN $action (no --config) with helper pid $hpid frontmost"
	detail "stdout/stderr (exit $rc): ${out:-<empty>}"
	obs="$(settled_frame "$hwin")" || true
	LAST_OBS="$obs"
	if [[ "$mode" == fixed ]]; then
		detail "requested: size ${w}x${h} kept and inside visible frame $VX $VY $VW $VH; observed $obs"
	else
		detail "requested: at least ${w}x${h}, horizontally inside the visible frame when it fits; observed $obs"
	fi
	verdict="$(awk -v obs="$obs" -v mode="$mode" -v W="$w" -v H="$h" -v X="$VX" -v Y="$VY" -v VW="$VW" -v VH="$VH" -v tol="$TOL" '
		function abs(v) { return v < 0 ? -v : v }
		BEGIN {
			if (split(obs, O, " ") != 4) { print "no frame on screen"; exit }
			x = O[1]; y = O[2]; ow = O[3]; oh = O[4]
			if (mode == "fixed") {
				if (abs(ow - W) > tol || abs(oh - H) > tol) { print "size is not " W "x" H; exit }
				if (x < X - tol || y < Y - tol || x + ow > X + VW + tol || y + oh > Y + VH + tol) { print "frame is outside the visible frame"; exit }
			} else {
				if (ow < W - tol || oh < H - tol) { print "below the minimum size " W "x" H; exit }
				if (ow <= VW && (x < X - tol || x + ow > X + VW + tol)) { print "frame is outside the visible frame horizontally"; exit }
			}
			print "ok"
		}')"
	if [[ "$verdict" != ok ]]; then
		mark FAIL "$label: $verdict (exit $rc, observed $obs)"
	elif ((rc != 0)) && ! printf '%s' "$out" | grep -qi 'constrain'; then
		mark FAIL "$label: exit $rc without a constrained-placement report (observed $obs)"
	else
		mark PASS "$label: observed $obs, exit $rc"
	fi
	stop_pid "$hpid"
	detail "$label: helper stopped"
}

case_fixed_window() {
	local mw mh
	begin_case 9 "fixed-size and minimum-size windows the script creates (AX-02)"
	# The minimum-size width must exceed half the display so that left-half always conflicts.
	mw=1700
	if ((${VW%.*} / 2 >= 1700)); then
		mw="$(awk -v w="$VW" 'BEGIN { printf "%d", w * 0.75 }')"
	fi
	mh=900
	if ((${VH%.*} - 100 < 900)); then
		mh="$(awk -v h="$VH" 'BEGIN { printf "%d", h * 0.7 }')"
	fi
	detail "primary visible frame $VX $VY $VW $VH; minimum-size window ${mw}x${mh}"
	fixed_subcase 9a-fixed fixed 640 420 maximize "rg-smoke fixed"
	fixed_subcase 9b-minsize minsize "$mw" "$mh" left-half "rg-smoke minimum"
	end_case
}

# ---------------------------------------------------------------------------
# Case 10: AN-01 and AN-03 on windows the script creates. One listener with an
# animation config serves both sub-cases. Each sub-case has its own helper window,
# and every URL delivery is preceded by a check that the helper is frontmost.
# ---------------------------------------------------------------------------

# is_frame TEXT: 0 when TEXT is four numbers "x y w h".
is_frame() {
	local re='^-?[0-9.]+ -?[0-9.]+ [0-9.]+ [0-9.]+$'
	[[ "$1" =~ $re ]]
}

# launch_helper LABEL MODE W H TITLE: starts one helper window and brings it forward by
# pid, as case 9 does. Sets HCUR_PID and HCUR_WIN. Returns 1 with REASON set, after
# stopping the helper, when the window cannot be used.
launch_helper() {
	local label="$1" mode="$2" w="$3" h="$4" title="$5"
	local out_file="$WORK/$label.helper.out" log="$WORK/$label.helper.log"
	local i front="" hreport=""
	"$HELPER" fixedwindow "$mode" "$w" "$h" "$title" >"$out_file" 2>"$log" &
	HCUR_PID=$!
	HELPER_PIDS+=("$HCUR_PID")
	for ((i = 0; i < 50; i++)); do
		grep -q "$TAB" "$out_file" 2>/dev/null && break
		sleep 0.1
	done
	if ! grep -q "$TAB" "$out_file" 2>/dev/null; then
		stop_pid "$HCUR_PID"
		REASON="$label: the helper printed no window line within 5 s: $(tr '\n' ' ' <"$log")"
		return 1
	fi
	IFS="$TAB" read -r HCUR_WIN hreport <"$out_file" || true
	OWN_WINDOWS+=("$HCUR_WIN")
	detail "$label: helper pid $HCUR_PID (reported ${hreport:-?}), window number $HCUR_WIN, mode $mode, initial ${w}x${h}"
	for ((i = 0; i < 60; i++)); do
		front="$(frontmost_pid)"
		[[ "$front" == "$HCUR_PID" ]] && break
		if ((i % 5 == 0)); then
			bring_pid_forward "$HCUR_PID"
		fi
		sleep 0.1
	done
	if [[ "$front" != "$HCUR_PID" ]]; then
		stop_pid "$HCUR_PID"
		REASON="$label: helper window did not become frontmost (frontmost pid: ${front:-unknown}); gowindowmanager was not run"
		return 1
	fi
	return 0
}

# deliver_url LABEL HELPER_PID ACTION: checks that the helper is frontmost right now,
# then sends gowindowmanager://execute-action?name=ACTION to the listener pid. Returns 0
# when the GetURL event got a reply. Otherwise it marks the case (BLOCKED when the
# helper was not frontmost, FAIL when the send failed) and returns 1.
deliver_url() {
	local label="$1" hpid="$2" action="$3" front out
	front="$(frontmost_pid)"
	if [[ "$front" != "$hpid" ]]; then
		mark BLOCKED "$label: frontmost pid was ${front:-unknown}, not helper $hpid, before $action; gowindowmanager was not sent it"
		return 1
	fi
	if out="$("$HELPER" geturl "$LISTENER_PID" "gowindowmanager://execute-action?name=$action" 2>&1)"; then
		detail "sent GetURL execute-action?name=$action to listener pid $LISTENER_PID (helper pid $hpid frontmost)"
		return 0
	fi
	mark FAIL "$label: GetURL send failed for $action: ${out:-no error details}"
	return 1
}

# stop_sub_helper HELPER_PID LABEL: ends one sub-case's helper window.
stop_sub_helper() {
	stop_pid "$1"
	detail "$2: helper stopped"
}

# edge_ok FRAME MIN_W SIDE: 0 when the width is at least MIN_W - TOL and the left (SIDE
# left) or right (SIDE right) edge is within TOL of the same edge of the visible frame.
edge_ok() {
	awk -v a="$1" -v mw="$2" -v side="$3" -v X="$VX" -v W="$VW" -v tol="$TOL" 'BEGIN {
		if (split(a, A, " ") != 4) exit 1
		x = A[1]; w = A[3]
		if (w < mw - tol) exit 1
		edge = (side == "left") ? x : x + w
		target = (side == "left") ? X : X + W
		d = edge - target; if (d < 0) d = -d
		exit (d <= tol) ? 0 : 1
	}'
}

# AN-01: left-half and right-half delivered back to back on a resizable window, then restore.
an01_rapid_retarget() {
	local label="10a-AN-01" hpid hwin orig expected settled i n=0 bad=0 first_bad="" s
	local samples="$WORK/$label.stay.txt"
	if ! launch_helper "$label" minsize 300 200 "rg-smoke retarget"; then
		mark BLOCKED "$REASON"
		return 0
	fi
	hpid="$HCUR_PID"
	hwin="$HCUR_WIN"
	orig="$(settled_frame "$hwin")" || true
	detail "$label: original frame $orig (minimum 300x200)"
	if ! is_frame "$orig"; then
		stop_sub_helper "$hpid" "$label"
		mark BLOCKED "$label: the helper window has no readable frame ($orig)"
		return 0
	fi
	expected="$(geom right:0.5)"

	# Two consecutive deliveries with no wait between them. Each one is preceded by a frontmost check.
	deliver_url "$label" "$hpid" left-half || { stop_sub_helper "$hpid" "$label"; return 0; }
	deliver_url "$label" "$hpid" right-half || { stop_sub_helper "$hpid" "$label"; return 0; }
	detail "$label: requested right-half $expected after left-half with no wait"

	check_frame "$label right-half after rapid retarget" "$hwin" "$expected"
	settled="$(settled_frame "$hwin")" || true
	detail "$label: settled frame $settled, requested $expected"
	if ! frame_close "$settled" "$expected"; then
		mark FAIL "$label: the window did not settle at right-half: $settled (requested $expected)"
	fi

	# Sample for one more second; every sample must stay at right-half.
	: >"$samples"
	for ((i = 0; i < 20; i++)); do
		printf '%s\n' "$(frame_of "$hwin")" >>"$samples"
		sleep 0.05
	done
	while IFS= read -r s; do
		n=$((n + 1))
		if ! frame_close "$s" "$expected"; then
			bad=$((bad + 1))
			[[ -n "$first_bad" ]] || first_bad="$s"
		fi
	done <"$samples"
	if ((bad > 0)); then
		mark FAIL "$label: $bad of $n samples over 1 s left right-half, first $first_bad (requested $expected)"
	else
		detail "[PASS] $label: $n samples over 1 s stayed at right-half $expected"
	fi

	deliver_url "$label" "$hpid" restore || { stop_sub_helper "$hpid" "$label"; return 0; }
	check_frame "$label restore" "$hwin" "$orig"
	stop_sub_helper "$hpid" "$label"
}

# AN-03: a window whose minimum width is 60% of the visible width, left-half then right-half, then restore.
an03_constrained_settlement() {
	local label="10b-AN-03" mw hpid hwin orig achieved
	mw="$(awk -v w="$VW" 'BEGIN { printf "%d", w * 0.6 + 0.5 }')"
	if ! launch_helper "$label" minsize "$mw" 400 "rg-smoke constrained"; then
		mark BLOCKED "$REASON"
		return 0
	fi
	hpid="$HCUR_PID"
	hwin="$HCUR_WIN"
	orig="$(settled_frame "$hwin")" || true
	detail "$label: original frame $orig (minimum ${mw}x400, 60% of visible width $VW)"
	if ! is_frame "$orig"; then
		stop_sub_helper "$hpid" "$label"
		mark BLOCKED "$label: the helper window has no readable frame ($orig)"
		return 0
	fi

	deliver_url "$label" "$hpid" left-half || { stop_sub_helper "$hpid" "$label"; return 0; }
	achieved="$(settled_frame "$hwin")" || true
	detail "$label: left-half requested $(geom left:0.5), settled $achieved (minimum width $mw)"
	if edge_ok "$achieved" "$mw" left; then
		detail "[PASS] $label: left-half kept width >= $mw and stayed docked to the left edge"
	else
		mark FAIL "$label: left-half settled at $achieved; need width >= $mw and x within $TOL of $VX"
	fi

	deliver_url "$label" "$hpid" right-half || { stop_sub_helper "$hpid" "$label"; return 0; }
	achieved="$(settled_frame "$hwin")" || true
	detail "$label: right-half requested $(geom right:0.5), settled $achieved (minimum width $mw)"
	if edge_ok "$achieved" "$mw" right; then
		detail "[PASS] $label: right-half kept width >= $mw and stayed docked to the right edge"
	else
		mark FAIL "$label: right-half settled at $achieved; need width >= $mw and right edge within $TOL of $((VX + VW))"
	fi

	deliver_url "$label" "$hpid" restore || { stop_sub_helper "$hpid" "$label"; return 0; }
	check_frame "$label restore" "$hwin" "$orig"
	stop_sub_helper "$hpid" "$label"
}

# Case 10: animations on script-created windows. Uses the case 5 animation config.
case_animation_settle() {
	begin_case 10 "animations on script-created windows: rapid retarget (AN-01) and constrained settlement (AN-03)"
	local cfg="$SMOKE_HOME/animation-settle-config.json" log="$WORK/animation-settle-listener.log"
	write_config "$cfg" <<'JSON'
{
  "version": 1,
  "experimentalWindowAnimations": true,
  "windowSnapping": false,
  "shortcuts": [
    {"key": "Left", "modifiers": ["Control", "Option"], "action": "left-half"},
    {"key": "Delete", "modifiers": ["Control", "Option"], "action": "restore"}
  ]
}
JSON
	# --menu-bar installs the Apple-event URL handler that GetURL delivery needs, as case 6 relies on.
	if ! start_listener "$cfg" "$log" --menu-bar; then
		mark BLOCKED "listener did not start: $(tr '\n' ' ' <"$log")"
		end_case
		return 0
	fi
	detail "listener pid $LISTENER_PID, config (temporary): $cfg, HOME $SMOKE_HOME"
	an01_rapid_retarget
	an03_constrained_settlement
	stop_pid "$LISTENER_PID"
	detail "listener log after shutdown:"
	sed 's/^/    /' "$log" >>"$REPORT" || true
	end_case
}

# Case 11: HK-01. The helper's hotkey mode takes Control+Option+Left as the exclusive
# Carbon owner. A listener with the legacy config (F20 first, Left second) must fail at
# shortcut 2 and report that nothing was kept registered. A listener with only F20 must
# then start and keep running. Only F20 and that Left are bound, and the helper holds
# Left only for the duration of this case.
hotkey_conflict_case() {
	begin_case 11 "shortcut conflict: Carbon exclusive owner, failed start and rollback (HK-01)"
	local hout="$WORK/hk-helper.out" herr="$WORK/hk-helper.err" hpid=""
	local cfg="$WORK/hk-conflict.json" log="$WORK/hk-conflict-listener.log"
	local cfg2="$WORK/hk-first.json" log2="$WORK/hk-followup-listener.log"
	local lpid="" rc=0 i ready=0 exited=0 line

	# Step 1: the helper takes Control+Option+Left (keycode 123; controlKey 0x1000 | optionKey 0x0800 = 6144).
	"$HELPER" hotkey 123 6144 >"$hout" 2>"$herr" &
	hpid=$!
	HELPER_PIDS+=("$hpid")
	for ((i = 0; i < 30; i++)); do
		if grep -q '^ready' "$hout" 2>/dev/null; then
			ready=1
			break
		fi
		kill -0 "$hpid" 2>/dev/null || break
		sleep 0.1
	done
	detail "helper: $HELPER hotkey 123 6144 (Control+Option+Left), pid $hpid, stdout: $(tr '\n' ' ' <"$hout"), stderr: $(tr '\n' ' ' <"$herr")"
	if ((ready == 0)); then
		stop_pid "$hpid"
		mark BLOCKED "the helper could not register Control+Option+Left within 3 s; helper output: $(tr '\n' ' ' <"$hout" 2>/dev/null) $(tr '\n' ' ' <"$herr" 2>/dev/null)"
		rm -f "$cfg" "$cfg2"
		end_case
		return 0
	fi

	# Steps 2 and 3: the legacy config. The listener must fail at shortcut 2 (Left).
	write_config "$cfg" <<'JSON'
{"shortcuts":[{"key":"F20","modifiers":["Control","Option","Shift","Command"],"action":"left-half"},{"key":"Left","modifiers":["Control","Option"],"action":"right-half"}]}
JSON
	HOME="$SMOKE_HOME" "$BIN" listen --config "$cfg" >"$log" 2>&1 &
	lpid=$!
	LISTENER_PIDS+=("$lpid")
	for ((i = 0; i < 50; i++)); do
		if ! kill -0 "$lpid" 2>/dev/null; then
			exited=1
			break
		fi
		sleep 0.1
	done
	detail "legacy config: $cfg (temporary), listener pid $lpid, HOME $SMOKE_HOME"
	detail "legacy config listener log:"
	sed 's/^/    /' "$log" >>"$REPORT" || true
	if ((exited == 0)); then
		stop_pid "$lpid"
		mark FAIL "conflict not detected: the listener with Left as shortcut 2 was still running after 5 s while the helper held Control+Option+Left; it was stopped"
	else
		wait "$lpid" 2>/dev/null && rc=0 || rc=$?
		detail "legacy config listener exit $rc"
		if ((rc != 0)) && grep -q "could not register shortcut 2 (OSStatus " "$log" && grep -q "no shortcuts were kept registered" "$log"; then
			line="$(grep -m1 "could not register shortcut 2" "$log")"
			detail "[PASS] shortcut 2 failed and no shortcuts were kept registered (exit $rc): $line"
		elif grep -q "could not register shortcut 1 " "$log"; then
			mark BLOCKED "first binding F20 (Control+Option+Shift+Command) is unavailable on this machine; choose another combination (exit $rc: $(tr '\n' ' ' <"$log"))"
		else
			mark FAIL "legacy config exit $rc without the expected shortcut 2 rollback message: $(tr '\n' ' ' <"$log")"
		fi
	fi

	# Step 4: stop the helper and confirm it exited.
	stop_pid "$hpid"
	if kill -0 "$hpid" 2>/dev/null; then
		mark FAIL "helper pid $hpid is still running after SIGTERM"
	else
		detail "helper pid $hpid stopped"
	fi

	# Step 5: the follow-up config binds F20 only. It must start and keep running.
	write_config "$cfg2" <<'JSON'
{"shortcuts":[{"key":"F20","modifiers":["Control","Option","Shift","Command"],"action":"left-half"}]}
JSON
	if start_listener "$cfg2" "$log2"; then
		lpid="$LISTENER_PID"
		sleep 0.3
		detail "follow-up config (F20 only): $cfg2 (temporary), listener pid $lpid"
		detail "follow-up listener log:"
		sed 's/^/    /' "$log2" >>"$REPORT" || true
		if kill -0 "$lpid" 2>/dev/null && ! grep -q "could not register" "$log2"; then
			detail "[PASS] follow-up listener with F20 only was still running after about 1 s with no registration error"
		else
			mark FAIL "follow-up listener with F20 only did not stay running without a registration error"
		fi
		stop_pid "$lpid"
		if kill -0 "$lpid" 2>/dev/null; then
			mark FAIL "follow-up listener pid $lpid is still running after SIGTERM"
		fi
	elif grep -q "could not register shortcut 1 " "$log2"; then
		mark BLOCKED "first binding F20 (Control+Option+Shift+Command) is unavailable on this machine; choose another combination. Follow-up log: $(tr '\n' ' ' <"$log2")"
	else
		mark FAIL "follow-up listener with F20 only did not start: $(tr '\n' ' ' <"$log2")"
	fi
	rm -f "$cfg" "$cfg2"
	end_case
}

# ---------------------------------------------------------------------------
# Cases 12 to 14: helper processes with several windows (helper mode multi).
# Every command runs only while the helper is frontmost, checked right before it,
# and every helper is stopped at the end of its sub-case.
# ---------------------------------------------------------------------------

# MTOL: the tolerance of cases 12 to 14. Fractional sizes round to whole points, and
# macOS trims a full-height window by one point.
MTOL=1
MULTI_WINS=()

# launch_multi LABEL N X Y W H [panel]: starts a multi-window helper, fills MULTI_WINS
# (window numbers in index order) and HCUR_PID, and brings the helper forward by pid.
# Returns 1 with REASON set, after stopping the helper, when it cannot be used.
launch_multi() {
	local label="$1" n="$2" x="$3" y="$4" w="$5" h="$6" panel="${7:-}"
	local out_file="$WORK/$label.helper.out" log="$WORK/$label.helper.log"
	local i front="" num _
	MULTI_WINS=()
	"$HELPER" multi "$n" "$x" "$y" "$w" "$h" $panel >"$out_file" 2>"$log" &
	HCUR_PID=$!
	HELPER_PIDS+=("$HCUR_PID")
	for ((i = 0; i < 50; i++)); do
		[[ "$(wc -l <"$out_file" 2>/dev/null | tr -d ' ')" -ge "$n" ]] && break
		sleep 0.1
	done
	if [[ "$(wc -l <"$out_file" 2>/dev/null | tr -d ' ')" -lt "$n" ]]; then
		stop_pid "$HCUR_PID"
		REASON="$label: the helper printed fewer than $n window lines within 5 s: $(tr '\n' ' ' <"$log")"
		return 1
	fi
	while IFS="$TAB" read -r num _; do
		MULTI_WINS+=("$num")
		OWN_WINDOWS+=("$num")
	done <"$out_file"
	detail "$label: helper pid $HCUR_PID, $n windows ${panel:+(the last one a floating panel) }numbered ${MULTI_WINS[*]} at $x $y $w $h"
	for ((i = 0; i < 60; i++)); do
		front="$(frontmost_pid)"
		[[ "$front" == "$HCUR_PID" ]] && break
		if ((i % 5 == 0)); then
			bring_pid_forward "$HCUR_PID"
		fi
		sleep 0.1
	done
	if [[ "$front" != "$HCUR_PID" ]]; then
		stop_pid "$HCUR_PID"
		REASON="$label: helper did not become frontmost (frontmost pid: ${front:-unknown}); gowindowmanager was not run"
		return 1
	fi
	sleep 0.5
	return 0
}

# ax_order PID: the helper's window indices (the number in each title) in Accessibility order.
ax_order() {
	osascript -e "tell application \"System Events\" to tell (first application process whose unix id is $1) to return name of every window" 2>/dev/null | grep -o '[0-9][0-9]*' | tr '\n' ' ' || true
}

# ax_focus PID: the index of the helper's Accessibility-focused window.
ax_focus() {
	osascript -e "tell application \"System Events\" to tell (first application process whose unix id is $1) to return name of value of attribute \"AXFocusedWindow\"" 2>/dev/null | grep -o '[0-9][0-9]*' | head -1 || true
}

# cg_order PID: the helper's layer-0 window indices, front to back.
cg_order() {
	local num idx out=""
	for num in $("$HELPER" windows | awk -F'\t' -v p="$1" '$2 == p && $3 == 0 { print $1 }'); do
		for idx in "${!MULTI_WINS[@]}"; do
			[[ "${MULTI_WINS[$idx]}" == "$num" ]] && out+="$((idx + 1)) "
		done
	done
	printf '%s' "$out"
}

# guarded_run LABEL HPID ACTION: runs one one-shot command only when the helper is
# frontmost right now. Sets CMD_OUT and CMD_RC. Returns 1 after marking BLOCKED
# otherwise.
guarded_run() {
	local label="$1" hpid="$2" action="$3" front
	front="$(frontmost_pid)"
	if [[ "$front" != "$hpid" ]]; then
		mark BLOCKED "$label: frontmost pid was ${front:-unknown}, not helper $hpid, before $action; gowindowmanager was not run"
		return 1
	fi
	CMD_OUT="$(HOME="$SMOKE_HOME" "$BIN" "$action" 2>&1)" && CMD_RC=0 || CMD_RC=$?
	detail "$label: ran $BIN $action (no --config) with helper pid $hpid frontmost: exit $CMD_RC, ${CMD_OUT:-<empty>}"
	return 0
}

# reset_window PID INDEX X Y W H: puts one helper window back at a frame through System
# Events (the helper's own window), and waits for it.
reset_window() {
	local pid="$1" idx="$2" num="${MULTI_WINS[$2 - 1]}"
	osascript -e "tell application \"System Events\" to tell (first application process whose unix id is $pid) to tell window \"rg-smoke multi $idx\"
set size to {$5, $6}
set position to {$3, $4}
set size to {$5, $6}
end tell" >/dev/null 2>&1 || true
	wait_frame "$num" "$3 $4 $5 $6" 30 "$MTOL" >/dev/null || true
}

# tile_expected INDEX_IN_AX_ORDER N: the row-major cell on the primary visible frame.
tile_expected() {
	awk -v X="$VX" -v Y="$VY" -v W="$VW" -v H="$VH" -v k="$1" -v n="$2" 'BEGIN {
		cols = int(sqrt(n)); if (cols * cols < n) cols++
		rows = int((n + cols - 1) / cols)
		c = k % cols; r = int(k / cols)
		printf "%.2f %.2f %.2f %.2f", X + W * c / cols, Y + H * r / rows, W / cols, H / rows
	}'
}

# Case 12: tile-active-app and cascade-active-app on a helper with several windows.
case_active_app_multi() {
	begin_case 12 "tile-active-app and cascade-active-app on a helper with three windows, one a floating panel"
	local order k idx num exp obs ok i
	detail "visible frame $VX $VY $VW $VH; helper windows start at $START_FRAME"

	# 12a: tile-active-app with 3 windows is a 2x2 grid with the last cell empty.
	if ! launch_multi 12a 3 "$START_X" "$START_Y" "$START_W" "$START_H" panel; then
		mark BLOCKED "$REASON"
	else
		local hpid="$HCUR_PID"
		order="$(ax_order "$hpid")"
		detail "12a: Accessibility order (window indices): $order; CoreGraphics front to back: $(cg_order "$hpid")"
		if [[ "$(wc -w <<<"$order")" -ne 3 ]]; then
			mark BLOCKED "12a: Accessibility listed '$order', not three windows; gowindowmanager was not run"
		elif guarded_run 12a "$hpid" tile-active-app; then
			((CMD_RC == 0)) || mark FAIL "12a: tile-active-app exited $CMD_RC: $CMD_OUT"
			k=0
			for idx in $order; do
				num="${MULTI_WINS[idx - 1]}"
				exp="$(tile_expected "$k" 3)"
				if obs="$(wait_frame "$num" "$exp" 30 "$MTOL")"; then
					detail "12a: window $idx (cell $k): expected $exp, observed $obs (match)"
				else
					mark FAIL "12a: window $idx (cell $k): expected $exp, observed $obs"
				fi
				k=$((k + 1))
			done
		fi
		stop_sub_helper "$hpid" 12a
	fi

	# 12b: cascade-active-app: 30-point steps from the visible top-left, the first window last.
	if ! launch_multi 12b 3 "$START_X" "$START_Y" "$START_W" "$START_H" panel; then
		mark BLOCKED "$REASON"
	else
		local hpid="$HCUR_PID" first fw fh
		order="$(ax_order "$hpid")"
		detail "12b: Accessibility order (window indices): $order"
		if [[ "$(wc -w <<<"$order")" -ne 3 ]]; then
			mark BLOCKED "12b: Accessibility listed '$order', not three windows; gowindowmanager was not run"
		else
			first="${order%% *}"
			read -r _ _ fw fh <<<"$(settled_frame "${MULTI_WINS[first - 1]}")"
			detail "12b: first window in Accessibility order is $first, size ${fw}x${fh}"
			if guarded_run 12b "$hpid" cascade-active-app; then
				((CMD_RC == 0)) || mark FAIL "12b: cascade-active-app exited $CMD_RC: $CMD_OUT"
				k=0
				for idx in $order; do
					# the first window goes last; the others keep their order from step 0
					if ((k == 0)); then i=2; else i=$((k - 1)); fi
					num="${MULTI_WINS[idx - 1]}"
					exp="$(awk -v X="$VX" -v Y="$VY" -v i="$i" -v w="$fw" -v h="$fh" 'BEGIN { printf "%.2f %.2f %.2f %.2f", X + 30 * i, Y + 30 * i, w, h }')"
					if obs="$(wait_frame "$num" "$exp" 30 "$MTOL")"; then
						detail "12b: window $idx (cascade step $i): expected $exp, observed $obs (match)"
					else
						mark FAIL "12b: window $idx (cascade step $i): expected $exp, observed $obs"
					fi
					k=$((k + 1))
				done
				ok="$(frontmost_pid)"
				if [[ "$ok" == "$hpid" ]]; then
					detail "12b: the helper is still frontmost after the cascade"
				else
					mark FAIL "12b: frontmost pid after the cascade is ${ok:-unknown}, not the helper $hpid"
				fi
			fi
		fi
		stop_sub_helper "$hpid" 12b
	fi
	end_case
}

# stack_expected RING FOCUS forward|backward: the helper's front-to-back order after one
# one-shot run. Upstream's ring is the stack front to back; forward raises the window
# behind the focused one counted from the back (index - 1), backward the one after it.
stack_expected() {
	local -a ring=($1)
	local n=${#ring[@]} f=-1 i t
	for i in "${!ring[@]}"; do
		[[ "${ring[$i]}" == "$2" ]] && f=$i
	done
	((f >= 0)) || return 1
	if [[ "$3" == forward ]]; then t=$(((f - 1 + n) % n)); else t=$(((f + 1) % n)); fi
	local out="${ring[$t]}"
	for i in "${!ring[@]}"; do
		((i == t)) || out+=" ${ring[$i]}"
	done
	printf '%s' "$out"
}

# Case 13: cycle-stacked-windows and its backward form on three stacked helper windows.
case_stack_cycle() {
	begin_case 13 "cycle-stacked-windows (forward, forward, backward) on three stacked helper windows"
	local sx sy sw sh others
	sx="$(awk -v x="$VX" 'BEGIN { printf "%d", x + 137 }')"
	sy="$(awk -v y="$VY" 'BEGIN { printf "%d", y + 211 }')"
	sw=531
	sh=377
	if ! launch_multi 13 3 "$sx" "$sy" "$sw" "$sh"; then
		mark BLOCKED "$REASON"
		end_case
		return 0
	fi
	local hpid="$HCUR_PID" step label dir action ring focus exp obs i
	# A stack takes every window whose origin is within a cascade step or two of the
	# focused one, so any other process's layer-0 window near the origin spoils the case.
	others="$("$HELPER" windows | awk -F'\t' -v p="$hpid" -v x="$sx" -v y="$sy" '
		$2 != p && $3 == 0 && $4 - x >= -20 && $4 - x <= 20 && $5 - y >= -20 && $5 - y <= 20 { printf "%s (%s,%s %sx%s); ", $8, $4, $5, $6, $7 }')"
	if [[ -n "$others" ]]; then
		stop_sub_helper "$hpid" 13
		mark SKIP "other windows sit within 20 points of the test origin $sx,$sy and would join the stack: $others"
		end_case
		return 0
	fi
	detail "13: helper windows at $sx $sy ${sw}x${sh}; no other layer-0 window has an origin within 20 points"
	for step in "1 cycle-stacked-windows forward" "2 cycle-stacked-windows forward" "3 cycle-stacked-windows-backward backward"; do
		read -r label action dir <<<"$step"
		[[ "$dir" == forward ]] || dir=backward
		ring="$(cg_order "$hpid")"
		focus="$(ax_focus "$hpid")"
		if [[ "$(wc -w <<<"$ring")" -ne 3 || -z "$focus" ]] || ! exp="$(stack_expected "$ring" "$focus" "$dir")"; then
			mark BLOCKED "13/$label: ring '$ring' and focused window '${focus:-none}' cannot be read; gowindowmanager was not run"
			break
		fi
		detail "13/$label: front to back $ring, focused window $focus; $action should give $exp"
		guarded_run "13/$label" "$hpid" "$action" || break
		((CMD_RC == 0)) || mark FAIL "13/$label: $action exited $CMD_RC: $CMD_OUT"
		obs=""
		for ((i = 0; i < 30; i++)); do
			obs="$(cg_order "$hpid")"
			[[ "$obs" == "$exp " ]] && break
			sleep 0.1
		done
		if [[ "$obs" == "$exp " ]]; then
			detail "13/$label: front to back is now $obs (match)"
		else
			mark FAIL "13/$label: expected front to back $exp, observed ${obs:-nothing}"
		fi
		sleep 0.3
	done
	stop_sub_helper "$hpid" 13
	end_case
}

# calc_expected ACTION W H: expected "x y w h" on the primary visible frame for a window
# of W x H, from upstream's formulas. Upstream works from the bottom-left of the
# screen: thirds and ninths floor their sizes and stack from the bottom, so the
# remainder lands at the top; the center thirds (Rectangle 2.0.5, #1961) take the
# remainder between the first and last thirds, and the center two thirds are
# 2 * floor(W / 3) wide with a floored left margin; centering rounds, and
# center-prominently then raises the window by 0.25 * (visible height - window height).
calc_expected() {
	awk -v X="$VX" -v Y="$VY" -v W="$VW" -v H="$VH" -v a="$1" -v w="$2" -v h="$3" '
		function round(v) { return int(v + 0.5) }
		BEGIN {
			tw = int(W / 3); th = int(H / 3)
			if (a == "first-third") r = sprintf("%f %f %f %f", X, Y, tw, H)
			else if (a == "center-third") r = sprintf("%f %f %f %f", X + tw, Y, W - 2 * tw, H)
			else if (a == "center-two-thirds") r = sprintf("%f %f %f %f", X + int((W - 2 * tw) / 2), Y, 2 * tw, H)
			else if (a == "middle-vertical-third") r = sprintf("%f %f %f %f", X, Y + th, W, H - 2 * th)
			else if (a == "last-third") r = sprintf("%f %f %f %f", X + W - tw, Y, tw, H)
			else if (a == "first-two-thirds") r = sprintf("%f %f %f %f", X, Y, int(W * 2 / 3), H)
			else if (a == "top-vertical-third") r = sprintf("%f %f %f %f", X, Y, W, th)
			else if (a == "middle-center-ninth") r = sprintf("%f %f %f %f", X + tw, Y + H - 2 * th, tw, th)
			else if (a == "bottom-left-ninth") r = sprintf("%f %f %f %f", X, Y + H - th, tw, th)
			else if (a == "top-left-third" || a == "top-right-third") {
				# Landscape only: width floor(2W/3), height floor(H/2); the top edge sits H/2-floor(H/2) below the visible top.
				cx = (a == "top-left-third") ? X : X + W / 3
				r = sprintf("%f %f %f %f", cx, Y + H / 2 - int(H / 2), int(2 * W / 3), int(H / 2))
			} else if (a == "specified") {
				# Default 1680 x 1050 (no --config): width capped to the frame, height not, centered.
				sw = (W < 1680) ? W : 1680
				r = sprintf("%f %f %f %f", round((W - sw) / 2) + X, Y + H - round((H - 1050) / 2) - 1050, sw, 1050)
			} else if (a == "maximize") r = sprintf("%f %f %f %f", X, Y, W, H)
			else if (a == "almost-maximize") {
				aw = round(W * 0.9); ah = round(H * 0.9)
				r = sprintf("%f %f %f %f", round((W - aw) / 2) + X, Y + H - round((H - ah) / 2) - ah, aw, ah)
			} else if (a == "center-prominently") {
				up = round((H - h) / 2) - 0.25 * h + 0.25 * H
				r = sprintf("%f %f %f %f", round((W - w) / 2) + X, Y + H - up - h, w, h)
			} else exit 1
			print r
		}'
}

# Case 14: calculation one-shots on one helper window, reset to its start frame each time.
case_calculations() {
	begin_case 14 "calculation one-shots (thirds, corner thirds, ninths, almost-maximize, maximize, center-prominently, specified) on one helper window"
	if ! launch_multi 14 1 "$START_X" "$START_Y" "$START_W" "$START_H"; then
		mark BLOCKED "$REASON"
		end_case
		return 0
	fi
	local hpid="$HCUR_PID" num="${MULTI_WINS[0]}" action exp obs
	detail "14: visible frame $VX $VY $VW $VH; the window is reset to $START_FRAME before each action"
	local actions="first-third center-third last-third first-two-thirds center-two-thirds top-vertical-third middle-vertical-third middle-center-ninth bottom-left-ninth almost-maximize maximize center-prominently"
	# Corner thirds are orientation aware (portrait differs from upstream on purpose) and specified's default
	# height is 1050, so each runs only where its expected frame is known to fit.
	if awk -v W="$VW" -v H="$VH" 'BEGIN { exit !(W > H) }'; then
		actions="$actions top-left-third top-right-third"
	else
		detail "14: visible frame is not landscape; top-left-third and top-right-third not run"
	fi
	if awk -v H="$VH" 'BEGIN { exit !(H >= 1050) }'; then
		actions="$actions specified"
	else
		detail "14: visible height $VH is under 1050; specified not run"
	fi
	for action in $actions; do
		reset_window "$hpid" 1 "$START_X" "$START_Y" "$START_W" "$START_H"
		exp="$(calc_expected "$action" "$START_W" "$START_H")"
		sleep 0.2
		guarded_run "14/$action" "$hpid" "$action" || break
		((CMD_RC == 0)) || mark FAIL "14/$action: exit $CMD_RC: $CMD_OUT"
		if obs="$(wait_frame "$num" "$exp" 30 "$MTOL")"; then
			detail "14/$action: expected $exp, observed $obs (match)"
		else
			mark FAIL "14/$action: expected $exp, observed $obs"
		fi
	done
	stop_sub_helper "$hpid" 14
	end_case
}

# ---------------------------------------------------------------------------
# Setup, environment capture and results
# ---------------------------------------------------------------------------

build_helper() {
	cat >"$WORK/rg-smoke-helper.m" <<'HELPER_EOF'
// rg-smoke-helper: read-only screen and window queries, a lock probe and a GetURL
// sender for scripts/native_smoke.sh. Compiled into the script's temp directory.
#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreServices/CoreServices.h>
#import <Carbon/Carbon.h>
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/file.h>
#include <unistd.h>

// screens: index, frame x y w h, visible x y w h (top-left origin, global), scale, primary.
static int cmdScreens(void) {
	NSArray<NSScreen *> *screens = [NSScreen screens];
	if (screens.count == 0) {
		return 1;
	}
	NSScreen *primary = screens[0];
	CGFloat top = primary.frame.size.height;
	for (NSUInteger i = 0; i < screens.count; i++) {
		NSScreen *s = screens[i];
		NSRect f = s.frame;
		NSRect v = s.visibleFrame;
		printf("%lu %.2f %.2f %.2f %.2f %.2f %.2f %.2f %.2f %.1f %d\n", (unsigned long)i,
		       f.origin.x, top - (f.origin.y + f.size.height), f.size.width, f.size.height,
		       v.origin.x, top - (v.origin.y + v.size.height), v.size.width, v.size.height,
		       s.backingScaleFactor, s == primary ? 1 : 0);
	}
	return 0;
}

// windows: on-screen windows as number, pid, layer, x, y, w, h, owner (tab separated).
// Bounds and owner names need no screen recording permission.
static int cmdWindows(void) {
	CFArrayRef list = CGWindowListCopyWindowInfo(
	    kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
	if (!list) {
		return 1;
	}
	for (NSDictionary *w in (__bridge NSArray *)list) {
		CGRect r = CGRectZero;
		CFDictionaryRef b = (__bridge CFDictionaryRef)w[(__bridge NSString *)kCGWindowBounds];
		if (!b || !CGRectMakeWithDictionaryRepresentation(b, &r)) {
			continue;
		}
		NSNumber *num = w[(__bridge NSString *)kCGWindowNumber];
		NSNumber *pid = w[(__bridge NSString *)kCGWindowOwnerPID];
		NSNumber *layer = w[(__bridge NSString *)kCGWindowLayer];
		NSString *owner = w[(__bridge NSString *)kCGWindowOwnerName] ?: @"";
		printf("%d\t%d\t%d\t%.2f\t%.2f\t%.2f\t%.2f\t%s\n", num.intValue, pid.intValue,
		       layer.intValue, r.origin.x, r.origin.y, r.size.width, r.size.height,
		       owner.UTF8String);
	}
	CFRelease(list);
	return 0;
}

// lockprobe PATH: exit 0 when no process holds the flock, 1 when one does.
static int cmdLockProbe(const char *path) {
	int fd = open(path, O_RDWR);
	if (fd < 0) {
		return errno == ENOENT ? 0 : 2;
	}
	int rc = 1;
	if (flock(fd, LOCK_EX | LOCK_NB) == 0) {
		flock(fd, LOCK_UN);
		rc = 0;
	}
	close(fd);
	return rc;
}

// geturl PID URL: sends a GetURL Apple event straight to the process.
static int cmdGetURL(const char *pidArg, const char *urlArg) {
	pid_t pid = (pid_t)atoi(pidArg);
	NSAppleEventDescriptor *target =
	    [NSAppleEventDescriptor descriptorWithDescriptorType:typeKernelProcessID
	                                                   bytes:&pid
	                                                  length:sizeof(pid)];
	NSAppleEventDescriptor *event =
	    [NSAppleEventDescriptor appleEventWithEventClass:kInternetEventClass
	                                             eventID:kAEGetURL
	                                    targetDescriptor:target
	                                            returnID:kAutoGenerateReturnID
	                                       transactionID:kAnyTransactionID];
	[event setParamDescriptor:[NSAppleEventDescriptor descriptorWithString:[NSString stringWithUTF8String:urlArg]]
	              forKeyword:keyDirectObject];
	NSError *error = nil;
	NSAppleEventDescriptor *reply = [event sendEventWithOptions:(kAEWaitReply | kAEDontReconnect)
	                                                    timeout:10
	                                                      error:&error];
	if (!reply) {
		fprintf(stderr, "GetURL send failed: %s\n", error.localizedDescription.UTF8String);
		return 1;
	}
	return 0;
}

// fixedwindow MODE W H TITLE: one titled window owned by this process, for case 9.
// fixed is not resizable. minsize is resizable with contentMinSize W x H. The window
// is centered at W x H, activated, and "<window number>\t<pid>" is printed and
// flushed. The process then runs until SIGTERM. It needs no permission.
static int cmdFixedWindow(const char *modeArg, const char *wArg, const char *hArg, const char *titleArg) {
	BOOL minsize;
	if (strcmp(modeArg, "fixed") == 0) {
		minsize = NO;
	} else if (strcmp(modeArg, "minsize") == 0) {
		minsize = YES;
	} else {
		fprintf(stderr, "fixedwindow: mode must be fixed or minsize\n");
		return 2;
	}
	int w = atoi(wArg);
	int h = atoi(hArg);
	if (w <= 0 || h <= 0) {
		fprintf(stderr, "fixedwindow: width and height must be positive\n");
		return 2;
	}
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
	NSWindowStyleMask mask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskMiniaturizable;
	if (minsize) {
		mask |= NSWindowStyleMaskResizable;
	}
	NSWindow *window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, w, h)
	                                               styleMask:mask
	                                                 backing:NSBackingStoreBuffered
	                                                   defer:NO];
	window.title = [NSString stringWithUTF8String:titleArg];
	if (minsize) {
		window.contentMinSize = NSMakeSize(w, h);
	}
	[window center];
	[window makeKeyAndOrderFront:nil];
	if (@available(macOS 14.0, *)) {
		[NSApp activate];
	} else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		[NSApp activateIgnoringOtherApps:YES];
#pragma clang diagnostic pop
	}
	printf("%ld\t%d\n", (long)window.windowNumber, (int)getpid());
	fflush(stdout);
	signal(SIGTERM, SIG_IGN);
	dispatch_source_t term = dispatch_source_create(DISPATCH_SOURCE_TYPE_SIGNAL, SIGTERM, 0,
	                                                dispatch_get_main_queue());
	dispatch_source_set_event_handler(term, ^{
		exit(0);
	});
	dispatch_resume(term);
	[NSApp run];
	return 0;
}

// multi N X Y W H [panel]: N titled, resizable windows owned by this process, all at the
// same top-left frame X Y W H (global, top-left origin). With "panel" the last one is a
// floating utility NSPanel that stays visible when the app is inactive. Titles are
// "rg-smoke multi 1" to "rg-smoke multi N". One "<window number>\t<pid>\t<index>" line
// is printed per window in index order. Window 1 is left as the key window and frontmost
// of the regular windows. The process then runs until SIGTERM.
static int cmdMulti(int argc, const char *argv[]) {
	int n = atoi(argv[2]);
	double x = atof(argv[3]), y = atof(argv[4]), w = atof(argv[5]), h = atof(argv[6]);
	BOOL panel = argc == 8 && strcmp(argv[7], "panel") == 0;
	if (n < 1 || n > 12 || w <= 0 || h <= 0 || (argc == 8 && !panel)) {
		fprintf(stderr, "multi: N must be 1 to 12, W and H positive, last argument panel\n");
		return 2;
	}
	[NSApplication sharedApplication];
	[NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
	CGFloat screenHeight = [NSScreen screens][0].frame.size.height;
	NSMutableArray<NSWindow *> *windows = [NSMutableArray array];
	NSWindowStyleMask mask = NSWindowStyleMaskTitled | NSWindowStyleMaskClosable |
	                         NSWindowStyleMaskMiniaturizable | NSWindowStyleMaskResizable;
	for (int i = 1; i <= n; i++) {
		NSWindow *window;
		if (panel && i == n) {
			NSPanel *p = [[NSPanel alloc] initWithContentRect:NSMakeRect(0, 0, w, h)
			                                        styleMask:mask | NSWindowStyleMaskUtilityWindow
			                                          backing:NSBackingStoreBuffered
			                                            defer:NO];
			p.floatingPanel = YES;
			p.hidesOnDeactivate = NO;
			window = p;
		} else {
			window = [[NSWindow alloc] initWithContentRect:NSMakeRect(0, 0, w, h)
			                                     styleMask:mask
			                                       backing:NSBackingStoreBuffered
			                                         defer:NO];
		}
		window.releasedWhenClosed = NO;
		window.title = [NSString stringWithFormat:@"rg-smoke multi %d", i];
		[window setFrame:NSMakeRect(x, screenHeight - y - h, w, h) display:YES];
		[windows addObject:window];
	}
	for (int i = n - 1; i >= 0; i--) {
		[windows[i] makeKeyAndOrderFront:nil];
	}
	if (@available(macOS 14.0, *)) {
		[NSApp activate];
	} else {
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		[NSApp activateIgnoringOtherApps:YES];
#pragma clang diagnostic pop
	}
	for (int i = 0; i < n; i++) {
		printf("%ld\t%d\t%d\n", (long)windows[i].windowNumber, (int)getpid(), i + 1);
	}
	fflush(stdout);
	signal(SIGTERM, SIG_IGN);
	dispatch_source_t term = dispatch_source_create(DISPATCH_SOURCE_TYPE_SIGNAL, SIGTERM, 0,
	                                                dispatch_get_main_queue());
	dispatch_source_set_event_handler(term, ^{
		exit(0);
	});
	dispatch_resume(term);
	[NSApp run];
	return 0;
}

// hotkey KEYCODE MODIFIERS: takes one exclusive Carbon hotkey, as the listener does, for
// case 11. It prints "error <OSStatus>" and exits 3 when the registration fails. On
// success it prints "ready", holds the hotkey until SIGTERM and unregisters it on exit.
// It never handles the hotkey event itself.
static int cmdHotkey(const char *keyArg, const char *modArg) {
	char *end = NULL;
	long key = strtol(keyArg, &end, 10);
	if (end == keyArg || *end != '\0' || key < 0 || key > 127) {
		fprintf(stderr, "hotkey: keycode must be a number from 0 to 127\n");
		return 2;
	}
	end = NULL;
	long mods = strtol(modArg, &end, 10);
	if (end == modArg || *end != '\0' || mods < 0 || mods > 0xFFFF) {
		fprintf(stderr, "hotkey: modifiers must be a Carbon modifier mask from 0 to 65535\n");
		return 2;
	}
	EventHotKeyRef ref = NULL;
	EventHotKeyID id = { 'rgsm', 1 };
	OSStatus status = RegisterEventHotKey((UInt32)key, (UInt32)mods, id,
	                                      GetApplicationEventTarget(), kEventHotKeyExclusive, &ref);
	if (status != noErr) {
		printf("error %d\n", (int)status);
		fflush(stdout);
		return 3;
	}
	printf("ready\n");
	fflush(stdout);
	signal(SIGTERM, SIG_IGN);
	dispatch_source_t term = dispatch_source_create(DISPATCH_SOURCE_TYPE_SIGNAL, SIGTERM, 0,
	                                                dispatch_get_main_queue());
	dispatch_source_set_event_handler(term, ^{
		UnregisterEventHotKey(ref);
		exit(0);
	});
	dispatch_resume(term);
	dispatch_main();
}

int main(int argc, const char *argv[]) {
	@autoreleasepool {
		if (argc == 6 && strcmp(argv[1], "fixedwindow") == 0) {
			return cmdFixedWindow(argv[2], argv[3], argv[4], argv[5]);
		}
		if ((argc == 7 || argc == 8) && strcmp(argv[1], "multi") == 0) {
			return cmdMulti(argc, argv);
		}
		if (argc == 4 && strcmp(argv[1], "hotkey") == 0) {
			return cmdHotkey(argv[2], argv[3]);
		}
		if (argc >= 2 && strcmp(argv[1], "screens") == 0) {
			return cmdScreens();
		}
		if (argc >= 2 && strcmp(argv[1], "windows") == 0) {
			return cmdWindows();
		}
		if (argc >= 2 && strcmp(argv[1], "trusted") == 0) {
			printf("%d\n", AXIsProcessTrusted() ? 1 : 0);
			return 0;
		}
		if (argc == 3 && strcmp(argv[1], "lockprobe") == 0) {
			return cmdLockProbe(argv[2]);
		}
		if (argc == 4 && strcmp(argv[1], "geturl") == 0) {
			return cmdGetURL(argv[2], argv[3]);
		}
		fprintf(stderr, "usage: rg-smoke-helper screens|windows|trusted|lockprobe PATH|geturl PID URL|fixedwindow fixed|minsize W H TITLE|multi N X Y W H [panel]|hotkey KEYCODE MODIFIERS\n");
		return 2;
	}
}
HELPER_EOF
	if ! clang -fobjc-arc -Wall -o "$HELPER" "$WORK/rg-smoke-helper.m" \
		-framework AppKit -framework ApplicationServices -framework CoreGraphics \
		-framework CoreServices -framework Carbon -framework Foundation >"$WORK/helper-build.log" 2>&1; then
		echo "native_smoke.sh: could not compile the helper; see $WORK/helper-build.log" >&2
		exit 2
	fi
}

write_applescripts() {
	cat >"$WORK/make_doc.applescript" <<'APPLESCRIPT_EOF'
tell application "TextEdit"
	activate
	set d to make new document
	-- TextEdit documents have no id property; the name a new document gets
	-- ("Untitled N") is unique while it is open and identifies it.
	set n to name of d
	return n & tab & n
end tell
APPLESCRIPT_EOF
	cat >"$WORK/count_title.applescript" <<'APPLESCRIPT_EOF'
on run argv
	set wanted to item 1 of argv
	tell application "System Events"
		tell process "TextEdit"
			return (count of (windows whose name is wanted)) as text
		end tell
	end tell
end run
APPLESCRIPT_EOF
	cat >"$WORK/focus.applescript" <<'APPLESCRIPT_EOF'
on run argv
	set wanted to item 1 of argv
	tell application "TextEdit" to activate
	tell application "System Events"
		tell process "TextEdit"
			set frontmost to true
			perform action "AXRaise" of (first window whose name is wanted)
		end tell
		set frontApp to name of first application process whose frontmost is true
		set focusedName to ""
		tell process "TextEdit"
			try
				set focusedName to name of front window
			end try
		end tell
	end tell
	set state to frontApp & "|" & focusedName
	-- With a key code, the shortcut is sent only when the test window has focus.
	if (count of argv) > 1 and state is ("TextEdit|" & wanted) then
		tell application "System Events" to key code ((item 2 of argv) as integer) using {control down, option down}
		set state to state & "|sent"
	end if
	return state
end run
APPLESCRIPT_EOF
	cat >"$WORK/set_frame.applescript" <<'APPLESCRIPT_EOF'
on run argv
	set wanted to item 1 of argv
	set px to (item 2 of argv) as integer
	set py to (item 3 of argv) as integer
	set sw to (item 4 of argv) as integer
	set sh to (item 5 of argv) as integer
	tell application "System Events"
		tell process "TextEdit"
			set w to first window whose name is wanted
			set size of w to {sw, sh}
			set position of w to {px, py}
			set size of w to {sw, sh}
		end tell
	end tell
end run
APPLESCRIPT_EOF
	cat >"$WORK/close_doc.applescript" <<'APPLESCRIPT_EOF'
on run argv
	set wanted to item 1 of argv
	tell application "TextEdit"
		close (first document whose name is wanted) saving no
	end tell
end run
APPLESCRIPT_EOF
}

capture_environment() {
	local screens
	COMMIT="$(git -C "$REPO_ROOT" rev-parse --short HEAD 2>/dev/null || echo unknown)"
	if [[ -n "$(git -C "$REPO_ROOT" status --porcelain 2>/dev/null || true)" ]]; then
		COMMIT="$COMMIT (working tree has uncommitted changes)"
	fi
	MACOS_VERSION="$(sw_vers -productVersion)"
	MACOS_BUILD="$(sw_vers -buildVersion)"
	MAC_MODEL="$(sysctl -n hw.model 2>/dev/null || echo unknown)"
	TERMINAL="${TERM_PROGRAM:-unknown} ${TERM_PROGRAM_VERSION:-}"
	if [[ "$("$HELPER" trusted)" == 1 ]]; then
		AX_STATE="granted to the process running this script (checked with AXIsProcessTrusted)"
	else
		AX_STATE="NOT granted to the process running this script"
	fi
	TEXTEDIT_VERSION="$(defaults read /System/Applications/TextEdit.app/Contents/Info CFBundleShortVersionString 2>/dev/null || echo unknown)"
	KEYBOARD="$(defaults read com.apple.HIToolbox AppleCurrentKeyboardLayoutInputSourceID 2>/dev/null || echo unknown)"
	screens="$("$HELPER" screens || true)"
	DISPLAYS="$(printf '%s\n' "$screens" | awk '
		NF >= 11 {
			printf "display %d: frame %dx%d at %d,%d, visible %dx%d at %d,%d, scale %s%s\n",
				$1 + 1, $4, $5, $2, $3, $8, $9, $6, $7, $10, ($11 == 1 ? " (primary)" : "")
		}')"
	BIN_VERSION="$("$BIN" version 2>/dev/null || echo unknown)"
}

preflight() {
	if [[ "$(sw_vers -productVersion | cut -d. -f1)" -lt 13 ]]; then
		PREFLIGHT_BLOCK="macOS 13 or later is required by the app bundle"
	elif [[ "$("$HELPER" trusted)" != 1 ]]; then
		PREFLIGHT_BLOCK="Accessibility is not granted to the terminal or launcher running this script"
	elif ! osascript -e 'tell application "System Events" to get name of first application process whose frontmost is true' >/dev/null 2>&1; then
		PREFLIGHT_BLOCK="System Events scripting is unavailable (Automation or Accessibility denied)"
	fi
}

# Geometry of the primary display's visible frame, and the start frame for test windows.
read_geometry() {
	local line
	line="$("$HELPER" screens | awk '$11 == 1 { print $6, $7, $8, $9; exit }' || true)"
	if [[ -z "$line" ]]; then
		PREFLIGHT_BLOCK="could not read the primary display"
		return 1
	fi
	read -r VX VY VW VH <<<"$line"
	# Whole-point copies for AppleScript, which takes integers.
	read -r IVX IVY IVW IVH <<<"$(awk -v x="$VX" -v y="$VY" -v w="$VW" -v h="$VH" 'BEGIN { printf "%d %d %d %d", x, y, w, h }')"
	read -r START_X START_Y START_W START_H <<<"$(awk -v x="$VX" -v y="$VY" -v w="$VW" -v h="$VH" 'BEGIN {
		sw = w - 200; if (sw > 500) sw = 500
		sh = h - 200; if (sh > 400) sh = 400
		printf "%d %d %d %d", x + 100, y + 100, sw, sh }')"
	START_FRAME="$START_X $START_Y $START_W $START_H"
	if ((${VW%.*} < 800 || ${VH%.*} < 600)); then
		PREFLIGHT_BLOCK="the primary visible frame ${VW}x${VH} is too small for the cases"
		return 1
	fi
	return 0
}

# write_results RC: the results file in the docs/native-validation.md record format.
write_results() {
	local rc="$1" file summary_rows
	[[ -n "${OUT_DIR:-}" ]] || return 0
	mkdir -p "$OUT_DIR"
	file="$OUT_DIR/native-smoke-$(date '+%Y%m%d-%H%M%S').md"
	summary_rows="$(sort -V "$SUMMARY" 2>/dev/null | awk -F'\t' '{ printf "| %s | %s | %s |\n", $1, $2, $3 }')"
	{
		echo "# gowindowmanager native smoke results"
		echo
		echo "Generated by scripts/native_smoke.sh. Attach this file to the release checklist."
		echo
		echo '```text'
		echo "Run date/time and tester: $RUN_STARTED / $(id -un)"
		echo "Repository commit: $COMMIT"
		echo "macOS version and build: $MACOS_VERSION ($MACOS_BUILD)"
		echo "Mac model: $MAC_MODEL"
		echo "Terminal/launcher app and version (the process running gowindowmanager): $TERMINAL"
		echo "Accessibility permission state for that app: $AX_STATE"
		echo "Test application and version: TextEdit $TEXTEDIT_VERSION"
		echo "Display count, resolution, scale, arrangement, and primary display:"
		printf '%s\n' "$DISPLAYS" | sed 's/^/    /'
		echo "Keyboard layout and known shortcut owners: $KEYBOARD (shortcut owners are not checked by the script)"
		echo "Binary under test: $BIN ($BIN_VERSION)"
		echo "Options: --include-apps=$INCLUDE_APPS"
		echo "Listener HOME (lock and temp config isolation): temporary, removed on exit"
		echo '```'
		echo
		echo "## Case status"
		echo
		echo "| Case | Status | Title |"
		echo "| --- | --- | --- |"
		printf '%s\n' "$summary_rows"
		echo
		echo "## Manual cases and automated runbook items"
		echo
		echo "| Case | Status | Why |"
		echo "| --- | --- | --- |"
		echo "| drag snapping | MANUAL | Synthetic drags do not move windows on macOS |"
		echo "| snap preview | MANUAL | Shown only during a real drag; case 15 covers the panel itself |"
		echo "| stack badge | MANUAL | Needs a real stack and a real pointer hover; case 15 covers the list panel itself |"
		echo "| AX-02 | AUTOMATED | Case 9 covers a script-created fixed-size and minimum-size window; real third-party apps (case 4 covers Calculator) stay manual |"
		echo "| AX-03 | PENDING | Changes Accessibility permission, which the script never does |"
		echo "| AX-04 | PENDING | Needs a negative-origin display arrangement |"
		echo "| HK-01 | AUTOMATED | Case 11 uses a helper as the exclusive owner of Control+Option+Left; a real owner such as Rectangle stays manual |"
		echo "| AN-01, AN-03 | AUTOMATED | Case 10 on script-created windows |"
		echo "| AN-02 | PENDING | Needs a mouse-down while the window moves |"
		echo
		echo "## Details"
		cat "$REPORT"
		echo
		echo "Exit status of this run: $rc"
	} >"$file"
	echo
	echo "Results: $file"
}

# want ID...: 0 when --only was not given or names one of the IDs.
want() {
	local id
	[[ -z "$ONLY" ]] && return 0
	for id in "$@"; do
		[[ "$ONLY" == *",$id,"* ]] && return 0
	done
	return 1
}

# ---------------------------------------------------------------------------
# Case 16: moveFixedSizeToEdge on a fixed-size helper window. Each one-shot runs with a
# temporary --config that sets the alignment, and the expected origin is computed here
# from upstream's ClampedWindowAligner, which works in Accessibility (top-left)
# coordinates: the window keeps its size, and on each axis it goes to the zone edge
# that the target shares with the visible frame alone, or is centred, rounding the
# offset from the zone's top or left, when it shares both or neither. corners (2)
# aligns only when the target is a corner, centered (3) never aligns, and leadingCorner
# (4) puts the window at the zone's top-left. AppKit reports the helper's size as
# settable, so, as upstream's isResizable() would, the standard write runs first and the
# realignment (upstream EdgeAlignmentWindowMover) moves the window; when the first write
# already left it aligned, the command reports a constrained placement (exit 5), which
# is accepted with that report, as in case 9.
# ---------------------------------------------------------------------------

# align_expected MODE ACTION W H: prints the expected "x y" for the window's top-left.
align_expected() {
	awk -v mode="$1" -v action="$2" -v W="$3" -v H="$4" -v X="$VX" -v Y="$VY" -v VW="$VW" -v VH="$VH" '
		function round(v) { return v < 0 ? -int(-v + 0.5) : int(v + 0.5) }
		BEGIN {
			hw = int(VW / 2); hh = int(VH / 2)
			if (action == "left-half") { zx = X; zy = Y; zw = hw; zh = VH; l = 1; r = 0; t = 1; b = 1 }
			else if (action == "right-half") { zx = X + VW - hw; zy = Y; zw = hw; zh = VH; l = 0; r = 1; t = 1; b = 1 }
			else if (action == "top-left") { zx = X; zy = Y; zw = hw; zh = hh; l = 1; r = 0; t = 1; b = 0 }
			else if (action == "top-right") { zx = X + VW - hw; zy = Y; zw = hw; zh = hh; l = 0; r = 1; t = 1; b = 0 }
			else if (action == "bottom-left") { zx = X; zy = Y + VH - hh; zw = hw; zh = hh; l = 1; r = 0; t = 0; b = 1 }
			else { print "unknown"; exit }
			if (mode == 4) { printf "%d %d", zx, zy; exit }
			corner = (l + r == 1 && t + b == 1)
			if (mode == 3 || (mode == 2 && !corner)) { l = r = t = b = 0 }
			if (l && !r) x = zx; else if (r && !l) x = zx + zw - W; else x = zx + round((zw - W) / 2)
			if (t && !b) y = zy; else if (b && !t) y = zy + zh - H; else y = zy + round((zh - H) / 2)
			printf "%d %d", x, y
		}'
}

case_fixed_alignment() {
	local spec mode action cfg want obs ow oh w h before verdict front out rc
	begin_case 16 "moveFixedSizeToEdge: a fixed-size helper window aligned in each mode (upstream ClampedWindowAligner)"
	if ! launch_helper 16-fixed fixed 640 420 "rg-smoke align"; then
		mark BLOCKED "$REASON"
		end_case
		return 0
	fi
	sleep 0.3
	before="$(settled_frame "$HCUR_WIN")" || true
	read -r _ _ w h <<<"$before"
	w="${w%.*}" h="${h%.*}"
	detail "16: frame before the commands $before; visible frame $VX $VY $VW $VH"
	for spec in "1 left-half" "1 right-half" "1 top-right" "1 bottom-left" "2 top-left" "2 left-half" "3 top-right" "4 bottom-left" "4 right-half"; do
		read -r mode action <<<"$spec"
		cfg="$SMOKE_HOME/align-$mode.json"
		write_config "$cfg" <<JSON
{
  "version": 1,
  "moveFixedSizeToEdge": $mode
}
JSON
		front="$(frontmost_pid)"
		if [[ "$front" != "$HCUR_PID" ]]; then
			mark BLOCKED "16: frontmost pid was ${front:-unknown}, not helper $HCUR_PID, before $action; gowindowmanager was not run"
			break
		fi
		out="$(HOME="$SMOKE_HOME" "$BIN" "$action" --config "$cfg" 2>&1)" && rc=0 || rc=$?
		obs="$(settled_frame "$HCUR_WIN")" || true
		want="$(align_expected "$mode" "$action" "$w" "$h")"
		detail "16: moveFixedSizeToEdge $mode, $action: exit $rc ${out:+($out) }observed $obs, want origin $want size ${w}x${h}"
		verdict="$(awk -v obs="$obs" -v want="$want" -v W="$w" -v H="$h" '
			function abs(v) { return v < 0 ? -v : v }
			BEGIN {
				if (split(obs, O, " ") != 4) { print "no frame on screen"; exit }
				split(want, E, " ")
				if (abs(O[3] - W) > 1 || abs(O[4] - H) > 1) { print "size changed to " O[3] "x" O[4]; exit }
				if (abs(O[1] - E[1]) > 1 || abs(O[2] - E[2]) > 1) { print "origin " O[1] "," O[2] " is not " E[1] "," E[2]; exit }
				print "ok"
			}')"
		if [[ "$verdict" != ok ]]; then
			mark FAIL "16: moveFixedSizeToEdge $mode, $action: ${verdict} (exit $rc)"
		elif ((rc != 0)) && ! printf '%s' "$out" | grep -qi 'constrain'; then
			mark FAIL "16: moveFixedSizeToEdge $mode, $action: exit $rc without a constrained-placement report"
		else
			mark PASS "16: moveFixedSizeToEdge $mode, $action: $obs"
		fi
	done
	stop_pid "$HCUR_PID"
	detail "16: helper stopped"
	end_case
}

# ---------------------------------------------------------------------------
# Case 17: cyclingOverlapOffset with two helper processes. Helper A takes bottom-left
# and stays there as the obstacle; helper B takes bottom-left with the offset off,
# which lands it exactly on A, and then with it on, which moves it one step of
# cyclingOverlapOffsetSize (11) right and, since the bottom-left quarter has room above
# it, 11 up, as upstream's OverlapOffsetGeometry steps in AppKit space. Only the
# helpers' windows move; another process's window near the quarter's corner would be
# an obstacle too, so the case is SKIP when one is there.
# ---------------------------------------------------------------------------

case_overlap_offset() {
	local apid awin bpid bwin cfg_off cfg_on afr afr2 obs others qx qy verdict spec
	begin_case 17 "cyclingOverlapOffset: a placement landing on another application's window is offset (two helper processes)"
	qx="$(awk -v x="$VX" 'BEGIN { printf "%d", x }')"
	qy="$(awk -v y="$VY" -v h="$VH" 'BEGIN { printf "%d", y + h - int(h / 2) }')"
	others="$("$HELPER" windows | awk -F'\t' -v x="$qx" -v y="$qy" '
		$3 == 0 && $4 - x >= -20 && $4 - x <= 20 && $5 - y >= -20 && $5 - y <= 20 { printf "%s (%s,%s %sx%s); ", $8, $4, $5, $6, $7 }')"
	if [[ -n "$others" ]]; then
		mark SKIP "other windows sit within 20 points of the bottom-left quarter's corner $qx,$qy and would be obstacles: $others"
		end_case
		return 0
	fi
	cfg_off="$SMOKE_HOME/overlap-off.json"
	cfg_on="$SMOKE_HOME/overlap-on.json"
	printf '{\n  "version": 1,\n  "cyclingOverlapOffset": false\n}\n' | write_config "$cfg_off"
	printf '{\n  "version": 1,\n  "cyclingOverlapOffset": true\n}\n' | write_config "$cfg_on"
	if ! launch_helper 17-obstacle minsize 300 200 "rg-smoke overlap A"; then
		mark BLOCKED "$REASON"
		end_case
		return 0
	fi
	apid="$HCUR_PID" awin="$HCUR_WIN"
	sleep 0.3
	guarded_run "17/obstacle" "$apid" bottom-left || { stop_sub_helper "$apid" 17; end_case; return 0; }
	afr="$(settled_frame "$awin")" || true
	detail "17: obstacle A (pid $apid) at $afr after bottom-left, exit $CMD_RC"
	if ((CMD_RC != 0)) || ! is_frame "$afr"; then
		mark BLOCKED "17: the obstacle did not take bottom-left (exit $CMD_RC, frame ${afr:-none})"
		stop_sub_helper "$apid" 17
		end_case
		return 0
	fi
	if ! launch_helper 17-placed minsize 300 200 "rg-smoke overlap B"; then
		mark BLOCKED "$REASON"
		stop_sub_helper "$apid" 17
		end_case
		return 0
	fi
	bpid="$HCUR_PID" bwin="$HCUR_WIN"
	sleep 0.3
	for spec in "off 0 0" "on 11 -11"; do
		local which dx dy cfg out rc front
		read -r which dx dy <<<"$spec"
		cfg="$cfg_off"
		[[ "$which" == on ]] && cfg="$cfg_on"
		front="$(frontmost_pid)"
		if [[ "$front" != "$bpid" ]]; then
			mark BLOCKED "17/$which: frontmost pid was ${front:-unknown}, not helper $bpid; gowindowmanager was not run"
			break
		fi
		out="$(HOME="$SMOKE_HOME" "$BIN" bottom-left --config "$cfg" 2>&1)" && rc=0 || rc=$?
		obs="$(settled_frame "$bwin")" || true
		detail "17/$which: bottom-left on B (pid $bpid) with cyclingOverlapOffset $which: exit $rc ${out:+($out) }observed $obs; want A's frame $afr moved by $dx,$dy"
		verdict="$(awk -v obs="$obs" -v a="$afr" -v dx="$dx" -v dy="$dy" '
			function abs(v) { return v < 0 ? -v : v }
			BEGIN {
				if (split(obs, O, " ") != 4) { print "no frame on screen"; exit }
				split(a, A, " ")
				if (abs(O[3] - A[3]) > 1 || abs(O[4] - A[4]) > 1) { print "size " O[3] "x" O[4] " is not " A[3] "x" A[4]; exit }
				if (abs(O[1] - A[1] - dx) > 1 || abs(O[2] - A[2] - dy) > 1) { print "origin " O[1] "," O[2] " is not " A[1] + dx "," A[2] + dy; exit }
				print "ok"
			}')"
		if ((rc != 0)) || [[ "$verdict" != ok ]]; then
			mark FAIL "17/$which: $verdict (exit $rc)"
		else
			mark PASS "17/$which: $obs"
		fi
	done
	afr2="$(settled_frame "$awin")" || true
	if [[ "$afr2" != "$afr" ]]; then
		mark FAIL "17: the obstacle moved from $afr to ${afr2:-none}"
	fi
	stop_sub_helper "$bpid" 17
	stop_sub_helper "$apid" 17
	end_case
}

# Case 15: the drag-snap footprint, the minimum window size notice and the stack badge
# list, shown by an opt-in cgo test in its own process (panels_native_darwin_test.go,
# GOWINDOWMANAGER_NATIVE_PANELS=1). The test shows only its own non-activating panels,
# reads CGWindowListCopyWindowInfo filtered to its pid, fakes reduce motion and reduce
# transparency in the presentation input, and synthesizes no input. It runs with the
# private HOME, and the frontmost pid is checked here as well as inside the test.
case_native_panels() {
	local title="native panels: footprint fade, blur and blurAppearance, size notice, stack badge list"
	if ! command -v go >/dev/null 2>&1; then
		skip_case 15 "$title" "go is needed to build the panel test"
		return 0
	fi
	begin_case 15 "$title"
	local test_bin="$WORK/panels.test" log="$WORK/panels.log" before after rc=0
	if ! (cd "$REPO_ROOT" && go test -c -o "$test_bin" .) >"$log" 2>&1; then
		mark FAIL "15: could not build the panel test: $(tail -5 "$log" | tr '\n' ' ')"
		end_case
		return 0
	fi
	before="$(frontmost_pid)"
	(cd "$WORK" && HOME="$SMOKE_HOME" GOWINDOWMANAGER_NATIVE_PANELS=1 "$test_bin" -test.run '^TestNativePanels$' -test.v -test.count=1) >"$log" 2>&1 || rc=$?
	after="$(frontmost_pid)"
	detail "15: frontmost pid before $before, after $after; test exit $rc"
	detail '```text'
	sed 's/^    //' "$log" >>"$REPORT"
	detail '```'
	if [[ -z "$before" || "$before" != "$after" ]]; then
		mark FAIL "15: the frontmost pid changed from '$before' to '$after'"
	fi
	if [[ "$rc" -ne 0 ]] || ! grep -q '^--- PASS: TestNativePanels' "$log"; then
		mark FAIL "15: the panel test failed (exit $rc)"
	else
		mark PASS "15: $(grep -c -- '--- PASS: TestNativePanels/' "$log") panel sub-cases passed"
	fi
	end_case
}

main() {
	local id
	if [[ -z "$BIN" ]]; then
		if ! command -v go >/dev/null 2>&1; then
			echo "native_smoke.sh: go is needed to build the binary; pass --binary PATH instead" >&2
			exit 2
		fi
		BIN="$WORK/gowindowmanager"
		(cd "$REPO_ROOT" && go build -o "$BIN" .)
	fi
	if [[ ! -x "$BIN" ]]; then
		echo "native_smoke.sh: $BIN is not an executable file" >&2
		exit 2
	fi
	build_helper
	write_applescripts
	capture_environment
	preflight
	if [[ -z "$PREFLIGHT_BLOCK" ]]; then
		read_geometry || true
	fi
	if [[ -n "$PREFLIGHT_BLOCK" ]]; then
		echo "Preflight failed: $PREFLIGHT_BLOCK" >&2
		block_all "$PREFLIGHT_BLOCK"
		exit 1
	fi
	echo "Display visible frame: $VX $VY $VW $VH; start frame $START_FRAME"
	if want 1; then
		one_shot_case left-half left:0.5
		one_shot_case right-half right:0.5
		one_shot_case maximize left:1
		one_shot_case top-left topleft
		one_shot_case center center 500 400
	fi
	if want 2 3 6; then main_listener_group; fi
	if want 4; then case_fixed_size; fi
	if want 5; then case_animations; fi
	if want 7; then cooperative_case; fi
	if want 8; then single_instance_case; fi
	if want 9; then case_fixed_window; fi
	if want 10; then case_animation_settle; fi
	if want 11; then hotkey_conflict_case; fi
	if want 12; then case_active_app_multi; fi
	if want 13; then case_stack_cycle; fi
	if want 14; then case_calculations; fi
	if want 15; then case_native_panels; fi
	if want 16; then case_fixed_alignment; fi
	if want 17; then case_overlap_offset; fi
	local rc=0
	while IFS="$TAB" read -r id status _; do
		[[ "$status" == FAIL || "$status" == BLOCKED ]] && rc=1
	done <"$SUMMARY"
	exit "$rc"
}

main "$@"
