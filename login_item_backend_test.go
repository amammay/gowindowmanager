package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeSMAppService is a Service Management stand-in. Register and Unregister move
// status the way the framework does, and they record each call in calls.
type fakeSMAppService struct {
	status        int
	afterRegister int
	registerErr   error
	unregisterErr error
	calls         []string
}

func (f *fakeSMAppService) native() smAppServiceNative {
	return smAppServiceNative{
		Status: func() int { return f.status },
		Register: func() error {
			f.calls = append(f.calls, "register")
			if f.registerErr != nil {
				return f.registerErr
			}
			f.status = f.afterRegister
			return nil
		},
		Unregister: func() error {
			f.calls = append(f.calls, "unregister")
			if f.unregisterErr != nil {
				return f.unregisterErr
			}
			f.status = smAppServiceNotRegistered
			return nil
		},
	}
}

// useFakeSMAppService replaces the Service Management calls for one test.
func useFakeSMAppService(t *testing.T, fake *fakeSMAppService) {
	t.Helper()
	original := smAppService
	smAppService = fake.native()
	t.Cleanup(func() { smAppService = original })
}

func TestLaunchAtLoginBackendSelection(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	bundleExe := "/Applications/GoWindowManager.app/Contents/MacOS/gowindowmanager"
	plainExe := "/usr/local/bin/gowindowmanager"

	cases := []struct {
		name       string
		executable string
		status     int
		want       string
	}{
		{"bundle with SMAppService", bundleExe, smAppServiceNotRegistered, "smappservice"},
		{"bundle with SMAppService enabled", bundleExe, smAppServiceEnabled, "smappservice"},
		{"bundle before macOS 13", bundleExe, smAppServiceUnavailable, "launchagent"},
		{"plain binary", plainExe, smAppServiceNotRegistered, "launchagent"},
		{"plain binary before macOS 13", plainExe, smAppServiceUnavailable, "launchagent"},
		{"empty path", "", smAppServiceNotRegistered, "launchagent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useFakeSMAppService(t, &fakeSMAppService{status: tc.status})
			var got string
			switch launchAtLoginBackendFor(tc.executable, agent).(type) {
			case *smAppServiceBackend:
				got = "smappservice"
			case *launchAgentBackend:
				got = "launchagent"
			}
			require.Equalf(t, tc.want, got, "launchAtLoginBackendFor(%q) = %s; want %s", tc.executable, got, tc.want)
		})
	}
}

func TestSMAppServiceEnableRegistersWhenDisabled(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceEnabled}
	useFakeSMAppService(t, fake)
	backend := &smAppServiceBackend{native: fake.native()}

	// The configuration path and the menu bar flag have no effect on SMAppService.
	desc, err := backend.Enable("/some/settings.json", true)
	require.NoError(t, err)
	if !equalStrings(fake.calls, []string{"register"}) {
		require.FailNowf(t, "test failure", "calls = %q; want one register", fake.calls)
	}
	require.Equalf(t, string(smAppServiceDescription), desc, "description = %q; want %q", desc, smAppServiceDescription)
	enabled, err := backend.Enabled()
	require.Falsef(t, err != nil || !enabled, "Enabled after enable = %v %v", enabled, err)
}

func TestSMAppServiceEnableReregistersWhenEnabled(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceEnabled, afterRegister: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}
	{
		_, err := backend.Enable("", false)
		require.NoError(t, err)
	}
	if !equalStrings(fake.calls, []string{"unregister", "register"}) {
		require.FailNowf(t, "test failure", "calls = %q; want unregister then register", fake.calls)
	}
}

func TestSMAppServiceEnableReportsApprovalNeeded(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceRequiresApprove}
	backend := &smAppServiceBackend{native: fake.native()}
	desc, err := backend.Enable("", false)
	require.NoErrorf(t, err, "approval-pending registration returned an error: %v", err)
	require.Equalf(t, string(smAppServiceApprovalNote), desc, "description = %q; want the approval note", desc)
	require.Containsf(t, desc, "System Settings > General > Login Items", "description %q does not name the Login Items pane", desc)
	// Upstream reads only .enabled as on, so a pending approval is not enabled.
	enabled, err := backend.Enabled()
	require.Falsef(t, err != nil || enabled, "Enabled with approval pending = %v %v; want false", enabled, err)
}

func TestSMAppServiceDisable(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		removed bool
		calls   []string
	}{
		{"enabled unregisters", smAppServiceEnabled, true, []string{"unregister"}},
		{"approval pending unregisters", smAppServiceRequiresApprove, true, []string{"unregister"}},
		{"not registered does nothing", smAppServiceNotRegistered, false, nil},
		{"not found does nothing", smAppServiceNotFound, false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &fakeSMAppService{status: tc.status}
			backend := &smAppServiceBackend{native: fake.native()}
			removed, err := backend.Disable()
			require.Falsef(t, err != nil || removed != tc.removed, "Disable = %v %v; want %v", removed, err, tc.removed)
			if !equalStrings(fake.calls, tc.calls) {
				require.FailNowf(t, "test failure", "calls = %q; want %q", fake.calls, tc.calls)
			}
		})
	}
}

func TestSMAppServiceErrorsPropagate(t *testing.T) {
	boom := errors.New("injected register failure")
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, registerErr: boom}
	backend := &smAppServiceBackend{native: fake.native()}
	{
		_, err := backend.Enable("", false)
		require.ErrorIsf(t, err, boom, "Enable error = %v; want the register error", err)
	}

	fake = &fakeSMAppService{status: smAppServiceEnabled, unregisterErr: boom}
	backend = &smAppServiceBackend{native: fake.native()}
	{
		_, err := backend.Enable("", false)
		require.ErrorIsf(t, err, boom, "Enable error = %v; want the unregister error", err)
	}
	if !equalStrings(fake.calls, []string{"unregister"}) {
		require.FailNowf(t, "test failure", "a failed unregister still registered: %q", fake.calls)
	}

	fake = &fakeSMAppService{status: smAppServiceEnabled, unregisterErr: boom}
	backend = &smAppServiceBackend{native: fake.native()}
	{
		removed, err := backend.Disable()
		require.Falsef(t, !errors.Is(err, boom) || removed, "Disable = %v %v; want the unregister error and false", removed, err)
	}
}

func TestSMAppServiceUnavailableIsAnError(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceUnavailable}
	backend := &smAppServiceBackend{native: fake.native()}
	{
		_, err := backend.Enabled()
		require.Error(t, err, "Enabled reported no error without SMAppService")
	}
	{
		_, err := backend.Enable("", false)
		require.Error(t, err, "Enable reported no error without SMAppService")
	}
	{
		_, err := backend.Disable()
		require.Error(t, err, "Disable reported no error without SMAppService")
	}
	if len(fake.calls) != 0 {
		require.FailNowf(t, "test failure", "calls without SMAppService = %q", fake.calls)
	}
}

func TestLaunchAgentBackendDelegatesToAgent(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	backend := &launchAgentBackend{agent: agent}
	{
		enabled, err := backend.Enabled()
		require.Falsef(t, err != nil || enabled, "Enabled before install = %v %v", enabled, err)
	}
	desc, err := backend.Enable("", true)
	require.Falsef(t, err != nil || desc != agent.plistPath, "Enable = %q %v; want the plist path", desc, err)
	{
		enabled, err := backend.Enabled()
		require.Falsef(t, err != nil || !enabled, "Enabled after install = %v %v", enabled, err)
	}
	if !strings.HasPrefix(backend.Describe(), "LaunchAgent at ") {
		require.FailNowf(t, "test failure", "Describe = %q", backend.Describe())
	}
	{
		removed, err := backend.Disable()
		require.Falsef(t, err != nil || !removed, "Disable = %v %v; want true", removed, err)
	}
}

func TestLoginItemStatusSMAppServiceWithLeftoverAgent(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	{
		_, err := agent.Install("", false)
		require.NoError(t, err)
	}
	fake := &fakeSMAppService{status: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}
	var out bytes.Buffer
	noErr(t, runLoginItemCommand(loginItemArgs{verb: "status"}, agent, backend, &out))
	text := out.String()
	require.Truef(t, strings.HasPrefix(text, "installed: login item (SMAppService)\n"), "status does not name the SMAppService login item:\n%s", text)
	if !strings.Contains(text, agent.plistPath) || !strings.Contains(text, "LaunchAgent") {
		require.FailNowf(t, "test failure", "status does not mention the leftover LaunchAgent at %s:\n%s", agent.plistPath, text)
	}
	if len(fake.calls) != 0 {
		require.FailNowf(t, "test failure", "status changed the login item: %q", fake.calls)
	}
	{
		_, err := agent.Status()
		require.NoErrorf(t, err, "status removed the leftover agent: %v", err)
	}
}

func TestLoginItemStatusSMAppServiceApprovalAndNoLeftover(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	fake := &fakeSMAppService{status: smAppServiceRequiresApprove}
	backend := &smAppServiceBackend{native: fake.native()}
	var out bytes.Buffer
	noErr(t, runLoginItemCommand(loginItemArgs{verb: "status"}, agent, backend, &out))
	want := "not installed\n" + smAppServiceApprovalNote + "\n"
	if out.String() != want {
		require.FailNowf(t, "test failure", "status = %q; want %q", out.String(), want)
	}
}

func TestLoginItemCommandSMAppServiceInstallRemove(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}

	var out bytes.Buffer
	noErr(t, runLoginItemCommand(loginItemArgs{verb: "install"}, agent, backend, &out))
	if out.String() != "installed: login item (SMAppService)\n" {
		require.FailNowf(t, "test failure", "install output = %q", out.String())
	}
	out.Reset()
	noErr(t, runLoginItemCommand(loginItemArgs{verb: "remove"}, agent, backend, &out))
	if out.String() != "removed: login item (SMAppService)\n" {
		require.FailNowf(t, "test failure", "remove output = %q", out.String())
	}
	status, err := agent.Status()
	require.Falsef(t, err != nil || status.Plist, "SMAppService install wrote a LaunchAgent: status=%+v err=%v", status, err)
}

func TestEnsureLaunchAtLoginWithSMAppService(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}
	config := listenerConfig{LaunchOnLogin: true}
	var errOut bytes.Buffer
	var reported []error
	report := func(err error) { reported = append(reported, err) }

	ensureLaunchAtLogin(backend, "/settings.json", true, config, &errOut, report)
	if !equalStrings(fake.calls, []string{"register"}) || len(reported) != 0 {
		require.FailNowf(t, "test failure", "first start calls = %q reports = %v", fake.calls, reported)
	}
	if !strings.Contains(errOut.String(), "installed login item (SMAppService)") {
		require.FailNowf(t, "test failure", "notice = %q", errOut.String())
	}
	// An enabled login item is left alone on the next start.
	ensureLaunchAtLogin(backend, "/settings.json", true, config, &errOut, report)
	if !equalStrings(fake.calls, []string{"register"}) {
		require.FailNowf(t, "test failure", "second start changed the login item: %q", fake.calls)
	}
	// Turning the setting off never disables the login item.
	ensureLaunchAtLogin(backend, "/settings.json", true, listenerConfig{}, &errOut, report)
	if !equalStrings(fake.calls, []string{"register"}) {
		require.FailNowf(t, "test failure", "setting off changed the login item: %q", fake.calls)
	}
}
