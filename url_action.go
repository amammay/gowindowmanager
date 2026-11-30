package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/amammay/gowindowmanager/internal/textutil"
)

// openURLCommand runs the action named by a Rectangle-style action URL.
const openURLCommand = "open-url"

// urlSchemeRectangle is upstream Rectangle's URL scheme. urlSchemeGoWindowManager is
// this project's own scheme, registered beside it in the app bundle so that the
// URLs work even when real Rectangle is also installed and macOS routes
// rectangle:// to it. Both schemes have identical semantics.
const (
	urlSchemeRectangle       = "rectangle"
	urlSchemeGoWindowManager = "gowindowmanager"
)

// maxActionURLBytes bounds the input length before any parsing happens.
const maxActionURLBytes = 2048

// Task names accepted by execute-task URLs. They are case-sensitive, as
// upstream's switch over the name is.
const (
	taskIgnoreApp   = "ignore-app"
	taskUnignoreApp = "unignore-app"
)

// urlRequest is a validated rectangle:// URL. Exactly one of Action (for
// execute-action) or Task (for execute-task) is set.
type urlRequest struct {
	Action string
	Task   string
	// BundleID is the app-bundle-id parameter of a task URL. HasBundleID tells
	// an absent parameter apart from one that was given.
	BundleID    string
	HasBundleID bool
}

// ParseActionURL validates a Rectangle-style action URL and returns the
// canonical name of the action it requests. The accepted form is
// rectangle://execute-action?name=<action>, where the name is one of this
// project's action names or aliases. The name is only ever looked up in the
// action catalogue; it is never passed to a shell or used as a path. Task URLs
// (execute-task) are rejected here; use ParseURL for them. On error the returned
// action is empty.
//
// "restore" is accepted as a name even though it is not in the catalogue, so
// that the URL reports the same error as `gowindowmanager restore` does.
func ParseActionURL(raw string) (action string, err error) {
	req, err := ParseURL(raw)
	if err != nil {
		return "", err
	}
	if req.Task != "" {
		return "", errors.New("execute-task URLs are not action URLs; they are parsed by ParseURL")
	}
	return req.Action, nil
}

// ParseURL validates a rectangle:// or gowindowmanager:// URL (the scheme is
// case-insensitive, and both schemes behave identically) of either supported host:
// execute-action?name=<action> or execute-task?name=<ignore-app|unignore-app>.
// Task URLs take an optional app-bundle-id parameter; when it is present it
// must be a valid bundle identifier. An absent parameter is reported through
// HasBundleID so the caller can substitute the frontmost application.
func ParseURL(raw string) (urlRequest, error) {
	if len(raw) > maxActionURLBytes {
		return urlRequest{}, fmt.Errorf("action URL is longer than %d bytes", maxActionURLBytes)
	}
	if raw == "" {
		return urlRequest{}, errors.New("action URL is empty")
	}
	if strings.Contains(raw, "#") {
		return urlRequest{}, errors.New("action URL must not contain a fragment")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return urlRequest{}, fmt.Errorf("invalid action URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, urlSchemeRectangle) && !strings.EqualFold(u.Scheme, urlSchemeGoWindowManager) {
		return urlRequest{}, fmt.Errorf("action URL scheme must be %s or %s, got %q", urlSchemeRectangle, urlSchemeGoWindowManager, u.Scheme)
	}
	if u.User != nil {
		return urlRequest{}, errors.New("action URL must not contain user information")
	}
	if u.Opaque != "" || u.Host == "" {
		return urlRequest{}, errors.New("action URL is missing a host")
	}
	if strings.Contains(u.Host, ":") {
		return urlRequest{}, errors.New("action URL must not specify a port")
	}
	var task bool
	switch textutil.ASCIILower(u.Host) {
	case "execute-task":
		task = true
	case "execute-action":
	default:
		return urlRequest{}, fmt.Errorf("unsupported action URL host %q; expected execute-action or execute-task", u.Host)
	}
	if p := u.EscapedPath(); p != "" && p != "/" {
		return urlRequest{}, errors.New("action URL must not contain a path")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return urlRequest{}, fmt.Errorf("malformed action URL query: %w", err)
	}
	if task {
		return parseTaskQuery(query)
	}
	return parseActionQuery(query)
}

// urlAliasActions maps the URL form of upstream's WindowAction.aliasName values
// to their actions, because execute-action matches an action's alias name as well
// as its own name.
var urlAliasActions = map[string]string{
	"left-side":      "left-half",
	"right-side":     "right-half",
	"bottom-side":    "bottom-half",
	"top-side":       "top-half",
	"center-section": "center-half",
}

// parseActionQuery resolves the name of an execute-action URL against the
// action catalogue.
func parseActionQuery(query url.Values) (urlRequest, error) {
	names, ok := query["name"]
	if !ok || len(names) == 0 {
		return urlRequest{}, errors.New("action URL is missing the name parameter")
	}
	name := names[0]
	if name == "" {
		return urlRequest{}, errors.New("action URL has an empty name parameter")
	}
	if name == "restore" {
		return urlRequest{Action: name}, nil
	}
	if canonical, ok := urlAliasActions[name]; ok {
		name = canonical
	}
	def, ok := LookupAction(name)
	if !ok {
		return urlRequest{}, fmt.Errorf("unknown action %q in action URL", name)
	}
	return urlRequest{Action: def.Name}, nil
}

// parseTaskQuery checks the name and optional app-bundle-id of an execute-task
// URL. The first value of each parameter is used, as in parseActionQuery.
func parseTaskQuery(query url.Values) (urlRequest, error) {
	names, ok := query["name"]
	if !ok || len(names) == 0 {
		return urlRequest{}, errors.New("task URL is missing the name parameter")
	}
	name := names[0]
	if name == "" {
		return urlRequest{}, errors.New("task URL has an empty name parameter")
	}
	if name != taskIgnoreApp && name != taskUnignoreApp {
		return urlRequest{}, fmt.Errorf("unknown task %q in task URL; expected %s or %s", name, taskIgnoreApp, taskUnignoreApp)
	}
	req := urlRequest{Task: name}
	if ids, ok := query["app-bundle-id"]; ok {
		id := ids[0]
		switch {
		case id == "":
			return urlRequest{}, errors.New("app-bundle-id parameter is empty; pass a bundle identifier or remove the parameter")
		case !validBundleID(id):
			return urlRequest{}, fmt.Errorf("app-bundle-id %q must be a bundle identifier without surrounding whitespace", id)
		}
		req.BundleID = id
		req.HasBundleID = true
	}
	return req, nil
}

// parseOpenURLArgs checks the shape of `open-url <url> [--config file.json]`
// and returns the raw URL and config path. It does not validate the URL.
func parseOpenURLArgs(args []string) (rawURL, configPath string, err error) {
	if len(args) >= 2 && args[0] == openURLCommand && args[1] != "" && !strings.HasPrefix(args[1], "-") {
		if len(args) == 2 {
			return args[1], "", nil
		}
		if len(args) == 4 && args[2] == "--config" && args[3] != "" {
			return args[1], args[3], nil
		}
	}
	return "", "", fmt.Errorf("invalid arguments\n%s", usage)
}

// openURLDeps supplies the system-facing parts of open-url, so tests can replace
// the frontmost-application lookup and the settings write.
type openURLDeps struct {
	placement *placementOutcome
	// frontmost returns the bundle identifier of the frontmost application, or
	// false when it cannot be identified.
	frontmost func() (string, bool)
	// write atomically saves settings to path.
	write func(path string, settings SettingsSnapshot) error
}

// runOpenURL parses the action URL and runs the resulting action exactly as the
// one-shot command would: the same settings loading and the same action func.
// An execute-task URL changes the disabledApps list of the --config file
// instead (see runTaskURL). Nothing runs or is written when the URL or the
// config is invalid.
func runOpenURL(args []string, out io.Writer, action func(string, SettingsSnapshot) error, deps openURLDeps) error {
	rawURL, configPath, err := parseOpenURLArgs(args)
	if err != nil {
		return err
	}
	req, err := ParseURL(rawURL)
	if err != nil {
		return err
	}
	if req.Task != "" {
		return runTaskURL(req, configPath, out, deps)
	}
	deps.placement.setAction(req.Action)
	deps.placement.setSource("url")
	settings, err := loadListenerConfig(configPath)
	if err != nil {
		return err
	}
	return action(req.Action, settings)
}

// runTaskURL applies an execute-task URL by editing disabledApps in the
// --config file. The file is required because the change has to be saved
// somewhere. Without app-bundle-id, the frontmost application is used. A
// running listener picks the change up on SIGHUP.
func runTaskURL(req urlRequest, configPath string, out io.Writer, deps openURLDeps) error {
	if configPath == "" {
		return fmt.Errorf("%s requires --config so the change can be saved", req.Task)
	}
	bundleID := req.BundleID
	if !req.HasBundleID {
		id, ok := deps.frontmost()
		if !ok || !validBundleID(id) {
			return errors.New("could not identify the frontmost application; pass app-bundle-id")
		}
		bundleID = id
	}
	changed, err := setDisabledAppTask(configPath, req.Task, bundleID, deps.write)
	if err != nil {
		return err
	}
	if !changed {
		if req.Task == taskIgnoreApp {
			fmt.Fprintf(out, "%s is already in disabledApps\n", bundleID)
		} else {
			fmt.Fprintf(out, "%s is not in disabledApps\n", bundleID)
		}
		return nil
	}
	if req.Task == taskIgnoreApp {
		fmt.Fprintf(out, "disabledApps now includes %s; send SIGHUP to a running listener to apply\n", bundleID)
	} else {
		fmt.Fprintf(out, "disabledApps no longer includes %s; send SIGHUP to a running listener to apply\n", bundleID)
	}
	return nil
}

// setDisabledAppTask applies an ignore-app or unignore-app task to the
// disabledApps list of the settings file at configPath. It writes the file only
// when the list changes, and reports whether it did. Both the one-shot command
// and the running listener's URL handler use it.
func setDisabledAppTask(configPath, task, bundleID string, write func(string, SettingsSnapshot) error) (bool, error) {
	return editSettingsFile(configPath, write, func(s *SettingsSnapshot) bool {
		updated, changed := applyDisabledAppTask(s.DisabledApps, task, bundleID)
		if changed {
			s.DisabledApps = updated
		}
		return changed
	})
}

// applyDisabledAppTask returns a new disabledApps list for the task and whether
// it differs from the input. ignore-app appends the bundle identifier when it is
// absent; unignore-app removes every exact match. The input is not modified.
func applyDisabledAppTask(disabledApps []string, task, bundleID string) ([]string, bool) {
	present := false
	for _, id := range disabledApps {
		if id == bundleID {
			present = true
			break
		}
	}
	if task == taskIgnoreApp {
		if present {
			return disabledApps, false
		}
		return append(append([]string{}, disabledApps...), bundleID), true
	}
	if !present {
		return disabledApps, false
	}
	kept := make([]string, 0, len(disabledApps))
	for _, id := range disabledApps {
		if id != bundleID {
			kept = append(kept, id)
		}
	}
	return kept, true
}
