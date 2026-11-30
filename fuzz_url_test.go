package main

import (
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/amammay/gowindowmanager/internal/textutil"
	"github.com/stretchr/testify/require"
)

// FuzzParseURL checks the URL scheme parser: execute-action names and
// execute-task requests. It only parses; no URL is opened and nothing runs.
func FuzzParseURL(f *testing.F) {
	for _, def := range ActionList() {
		f.Add("rectangle://execute-action?name=" + def.Name)
	}
	for _, seed := range []string{
		"gowindowmanager://execute-action?name=left-side",
		"RECTANGLE://EXECUTE-ACTION/?name=display-1",
		"rectangle://execute-action?foo=bar&name=left%2Dhalf&name=right-half",
		"rectangle://execute-action?name=restore",
		"rectangle://execute-task?name=ignore-app&app-bundle-id=com.example.app",
		"gowindowmanager://execute-task?name=unignore-app",
		"rectangle://execute-task?name=ignore-app&app-bundle-id=%20x",
		"rectangle://execute-task?name=ignore-app&app-bundle-id=",
		"rectangle://user@execute-action:80/path?name=x#y",
		"rectangle:execute-action?name=maximize",
		"rectangle://[::1]?name=maximize",
		"rectangle://execute-action?name=%zz;x",
		"rectangle://execute-ta\u017fk?name=ignore-app",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		req, err := ParseURL(raw)
		action, actionErr := ParseActionURL(raw)
		if err != nil {
			require.Falsef(t, req != (urlRequest{}) || action != "" || actionErr == nil, "rejected %q still returned %+v, %q, %v", raw, req, action, actionErr)
			return
		}
		require.Falsef(t, len(raw) > maxActionURLBytes || strings.Contains(raw, "#"), "accepted an over-long URL or a fragment: %q", raw)
		u, err := url.Parse(raw)
		require.NoErrorf(t, err, "accepted an unparsable URL %q: %v", raw, err)
		host := "execute-action"
		if req.Task != "" {
			host = "execute-task"
		}
		// Case is ignored for ASCII letters only, so a look-alike letter is not the host.
		if got := textutil.ASCIILower(u.Host); got != host {
			require.FailNowf(t, "test failure", "accepted host %q in %q", u.Host, raw)
		}
		if scheme := textutil.ASCIILower(u.Scheme); scheme != urlSchemeRectangle && scheme != urlSchemeGoWindowManager {
			require.FailNowf(t, "test failure", "accepted scheme %q", u.Scheme)
		}
		query := url.Values{}
		if req.Task == "" {
			{
				_, ok := LookupAction(req.Action)
				require.Falsef(t, !ok && req.Action != "restore", "%q resolved to unknown action %q", raw, req.Action)
			}
			require.Falsef(t, action != req.Action || actionErr != nil || req.BundleID != "" || req.HasBundleID, "%q: action request %+v, ParseActionURL %q %v", raw, req, action, actionErr)
			{
				canonical := LookupName(req.Action)
				require.Equalf(t, req.Action, canonical, "%q resolved to the non-canonical name %q", raw, req.Action)
			}
			query.Set("name", req.Action)
		} else {
			require.Falsef(t, !slices.Contains([]string{taskIgnoreApp, taskUnignoreApp}, req.Task) || req.Action != "" || action != "" || actionErr == nil, "%q: bad task request %+v", raw, req)
			require.Falsef(t, req.HasBundleID != (req.BundleID != "") || req.HasBundleID && !validBundleID(req.BundleID), "%q: bad bundle identifier %+v", raw, req)
			// A bundle-id parameter that was given is never replaced by the frontmost app.
			require.Truef(t, (u.Query().Has("app-bundle-id")) == (req.HasBundleID), "%q: app-bundle-id was ignored", raw)
			query.Set("name", req.Task)
			if req.HasBundleID {
				query.Set("app-bundle-id", req.BundleID)
			}
		}
		for _, scheme := range []string{urlSchemeRectangle, urlSchemeGoWindowManager} {
			rebuilt := scheme + "://" + host + "?" + query.Encode()
			if len(rebuilt) > maxActionURLBytes {
				continue
			}
			{
				again, err := ParseURL(rebuilt)
				require.Falsef(t, err != nil || again != req, "%q rebuilt as %q gave %+v, %v; want %+v", raw, rebuilt, again, err, req)
			}
		}
		// The task edit on its own: applying it twice changes nothing more.
		if req.HasBundleID {
			once, _ := applyDisabledAppTask([]string{"com.example.other"}, req.Task, req.BundleID)
			{
				twice, changed := applyDisabledAppTask(once, req.Task, req.BundleID)
				require.Falsef(t, changed || !slices.Equal(once, twice), "task %+v is not idempotent: %v then %v", req, once, twice)
			}
		}
	})
}

// LookupName returns the canonical name of an action, or name itself for restore.
func LookupName(name string) string {
	if def, ok := LookupAction(name); ok {
		return def.Name
	}
	return name
}
