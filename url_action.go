package main

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// openURLCommand runs the action named by a Rectangle-style action URL.
const openURLCommand = "open-url"

// maxActionURLBytes bounds the input length before any parsing happens.
const maxActionURLBytes = 2048

// ParseActionURL validates a Rectangle-style action URL and returns the
// canonical name of the action it requests. The accepted form is
// rectangle://execute-action?name=<action>, where the name is one of this
// project's action names or aliases. The name is only ever looked up in the
// action catalogue; it is never passed to a shell or used as a path. Task URLs
// (execute-task) are rejected. On error the returned action is empty.
//
// "restore" is accepted as a name even though it is not in the catalogue, so
// that the URL reports the same error as `rectanglego restore` does.
func ParseActionURL(raw string) (action string, err error) {
	if len(raw) > maxActionURLBytes {
		return "", fmt.Errorf("action URL is longer than %d bytes", maxActionURLBytes)
	}
	if raw == "" {
		return "", errors.New("action URL is empty")
	}
	if strings.Contains(raw, "#") {
		return "", errors.New("action URL must not contain a fragment")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid action URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "rectangle") {
		return "", fmt.Errorf("action URL scheme must be rectangle, got %q", u.Scheme)
	}
	if u.User != nil {
		return "", errors.New("action URL must not contain user information")
	}
	if u.Opaque != "" || u.Host == "" {
		return "", errors.New("action URL is missing a host")
	}
	if strings.Contains(u.Host, ":") {
		return "", errors.New("action URL must not specify a port")
	}
	switch {
	case strings.EqualFold(u.Host, "execute-task"):
		return "", errors.New("task URLs (ignore-app, unignore-app) are not supported by this project")
	case !strings.EqualFold(u.Host, "execute-action"):
		return "", fmt.Errorf("unsupported action URL host %q; expected execute-action", u.Host)
	}
	if p := u.EscapedPath(); p != "" && p != "/" {
		return "", errors.New("action URL must not contain a path")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", fmt.Errorf("malformed action URL query: %w", err)
	}
	names, ok := query["name"]
	if !ok || len(names) == 0 {
		return "", errors.New("action URL is missing the name parameter")
	}
	name := names[0]
	if name == "" {
		return "", errors.New("action URL has an empty name parameter")
	}
	if name == "restore" {
		return name, nil
	}
	def, ok := LookupAction(name)
	if !ok {
		return "", fmt.Errorf("unknown action %q in action URL", name)
	}
	return def.Name, nil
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

// runOpenURL parses the action URL and runs the resulting action exactly as the
// one-shot command would: the same settings loading and the same action func.
// Nothing runs when the URL or the config is invalid.
func runOpenURL(args []string, action func(string, SettingsSnapshot) error) error {
	rawURL, configPath, err := parseOpenURLArgs(args)
	if err != nil {
		return err
	}
	name, err := ParseActionURL(rawURL)
	if err != nil {
		return err
	}
	settings, err := loadListenerConfig(configPath)
	if err != nil {
		return err
	}
	return action(name, settings)
}
