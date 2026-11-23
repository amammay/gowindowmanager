package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"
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
	bundleExe := "/Applications/RectangleGo.app/Contents/MacOS/rectanglego"
	plainExe := "/usr/local/bin/rectanglego"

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
			if got != tc.want {
				t.Fatalf("launchAtLoginBackendFor(%q) = %s; want %s", tc.executable, got, tc.want)
			}
		})
	}
}

func TestSMAppServiceEnableRegistersWhenDisabled(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceEnabled}
	useFakeSMAppService(t, fake)
	backend := &smAppServiceBackend{native: fake.native()}

	// The configuration path and the menu bar flag have no effect on SMAppService.
	desc, err := backend.Enable("/some/settings.json", true)
	if err != nil {
		t.Fatal(err)
	}
	if !equalStrings(fake.calls, []string{"register"}) {
		t.Fatalf("calls = %q; want one register", fake.calls)
	}
	if desc != smAppServiceDescription {
		t.Fatalf("description = %q; want %q", desc, smAppServiceDescription)
	}
	enabled, err := backend.Enabled()
	if err != nil || !enabled {
		t.Fatalf("Enabled after enable = %v %v", enabled, err)
	}
}

func TestSMAppServiceEnableReregistersWhenEnabled(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceEnabled, afterRegister: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}
	if _, err := backend.Enable("", false); err != nil {
		t.Fatal(err)
	}
	if !equalStrings(fake.calls, []string{"unregister", "register"}) {
		t.Fatalf("calls = %q; want unregister then register", fake.calls)
	}
}

func TestSMAppServiceEnableReportsApprovalNeeded(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceRequiresApprove}
	backend := &smAppServiceBackend{native: fake.native()}
	desc, err := backend.Enable("", false)
	if err != nil {
		t.Fatalf("approval-pending registration returned an error: %v", err)
	}
	if desc != smAppServiceApprovalNote {
		t.Fatalf("description = %q; want the approval note", desc)
	}
	if !strings.Contains(desc, "System Settings > General > Login Items") {
		t.Fatalf("description %q does not name the Login Items pane", desc)
	}
	// Upstream reads only .enabled as on, so a pending approval is not enabled.
	enabled, err := backend.Enabled()
	if err != nil || enabled {
		t.Fatalf("Enabled with approval pending = %v %v; want false", enabled, err)
	}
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
			if err != nil || removed != tc.removed {
				t.Fatalf("Disable = %v %v; want %v", removed, err, tc.removed)
			}
			if !equalStrings(fake.calls, tc.calls) {
				t.Fatalf("calls = %q; want %q", fake.calls, tc.calls)
			}
		})
	}
}

func TestSMAppServiceErrorsPropagate(t *testing.T) {
	boom := errors.New("injected register failure")
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, registerErr: boom}
	backend := &smAppServiceBackend{native: fake.native()}
	if _, err := backend.Enable("", false); !errors.Is(err, boom) {
		t.Fatalf("Enable error = %v; want the register error", err)
	}

	fake = &fakeSMAppService{status: smAppServiceEnabled, unregisterErr: boom}
	backend = &smAppServiceBackend{native: fake.native()}
	if _, err := backend.Enable("", false); !errors.Is(err, boom) {
		t.Fatalf("Enable error = %v; want the unregister error", err)
	}
	if !equalStrings(fake.calls, []string{"unregister"}) {
		t.Fatalf("a failed unregister still registered: %q", fake.calls)
	}

	fake = &fakeSMAppService{status: smAppServiceEnabled, unregisterErr: boom}
	backend = &smAppServiceBackend{native: fake.native()}
	if removed, err := backend.Disable(); !errors.Is(err, boom) || removed {
		t.Fatalf("Disable = %v %v; want the unregister error and false", removed, err)
	}
}

func TestSMAppServiceUnavailableIsAnError(t *testing.T) {
	fake := &fakeSMAppService{status: smAppServiceUnavailable}
	backend := &smAppServiceBackend{native: fake.native()}
	if _, err := backend.Enabled(); err == nil {
		t.Fatal("Enabled reported no error without SMAppService")
	}
	if _, err := backend.Enable("", false); err == nil {
		t.Fatal("Enable reported no error without SMAppService")
	}
	if _, err := backend.Disable(); err == nil {
		t.Fatal("Disable reported no error without SMAppService")
	}
	if len(fake.calls) != 0 {
		t.Fatalf("calls without SMAppService = %q", fake.calls)
	}
}

func TestLaunchAgentBackendDelegatesToAgent(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	backend := &launchAgentBackend{agent: agent}
	if enabled, err := backend.Enabled(); err != nil || enabled {
		t.Fatalf("Enabled before install = %v %v", enabled, err)
	}
	desc, err := backend.Enable("", true)
	if err != nil || desc != agent.plistPath {
		t.Fatalf("Enable = %q %v; want the plist path", desc, err)
	}
	if enabled, err := backend.Enabled(); err != nil || !enabled {
		t.Fatalf("Enabled after install = %v %v", enabled, err)
	}
	if !strings.HasPrefix(backend.Describe(), "LaunchAgent at ") {
		t.Fatalf("Describe = %q", backend.Describe())
	}
	if removed, err := backend.Disable(); err != nil || !removed {
		t.Fatalf("Disable = %v %v; want true", removed, err)
	}
}

func TestLoginItemStatusSMAppServiceWithLeftoverAgent(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	if _, err := agent.Install("", false); err != nil {
		t.Fatal(err)
	}
	fake := &fakeSMAppService{status: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}
	var out bytes.Buffer
	if err := runLoginItemCommand(loginItemArgs{verb: "status"}, agent, backend, &out); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if !strings.HasPrefix(text, "installed: login item (SMAppService)\n") {
		t.Fatalf("status does not name the SMAppService login item:\n%s", text)
	}
	if !strings.Contains(text, agent.plistPath) || !strings.Contains(text, "LaunchAgent") {
		t.Fatalf("status does not mention the leftover LaunchAgent at %s:\n%s", agent.plistPath, text)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("status changed the login item: %q", fake.calls)
	}
	if _, err := agent.Status(); err != nil {
		t.Fatalf("status removed the leftover agent: %v", err)
	}
}

func TestLoginItemStatusSMAppServiceApprovalAndNoLeftover(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	fake := &fakeSMAppService{status: smAppServiceRequiresApprove}
	backend := &smAppServiceBackend{native: fake.native()}
	var out bytes.Buffer
	if err := runLoginItemCommand(loginItemArgs{verb: "status"}, agent, backend, &out); err != nil {
		t.Fatal(err)
	}
	want := "not installed\n" + smAppServiceApprovalNote + "\n"
	if out.String() != want {
		t.Fatalf("status = %q; want %q", out.String(), want)
	}
}

func TestLoginItemCommandSMAppServiceInstallRemove(t *testing.T) {
	agent, _ := newTestLoginItemAgent(t)
	fake := &fakeSMAppService{status: smAppServiceNotRegistered, afterRegister: smAppServiceEnabled}
	backend := &smAppServiceBackend{native: fake.native()}

	var out bytes.Buffer
	if err := runLoginItemCommand(loginItemArgs{verb: "install"}, agent, backend, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "installed: login item (SMAppService)\n" {
		t.Fatalf("install output = %q", out.String())
	}
	out.Reset()
	if err := runLoginItemCommand(loginItemArgs{verb: "remove"}, agent, backend, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "removed: login item (SMAppService)\n" {
		t.Fatalf("remove output = %q", out.String())
	}
	status, err := agent.Status()
	if err != nil || status.Plist {
		t.Fatalf("SMAppService install wrote a LaunchAgent: status=%+v err=%v", status, err)
	}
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
		t.Fatalf("first start calls = %q reports = %v", fake.calls, reported)
	}
	if !strings.Contains(errOut.String(), "installed login item (SMAppService)") {
		t.Fatalf("notice = %q", errOut.String())
	}
	// An enabled login item is left alone on the next start.
	ensureLaunchAtLogin(backend, "/settings.json", true, config, &errOut, report)
	if !equalStrings(fake.calls, []string{"register"}) {
		t.Fatalf("second start changed the login item: %q", fake.calls)
	}
	// Turning the setting off never disables the login item.
	ensureLaunchAtLogin(backend, "/settings.json", true, listenerConfig{}, &errOut, report)
	if !equalStrings(fake.calls, []string{"register"}) {
		t.Fatalf("setting off changed the login item: %q", fake.calls)
	}
}
