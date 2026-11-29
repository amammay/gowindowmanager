package main

import "fmt"

// launchAtLoginBackend is the mechanism behind Launch at Login. Two exist. The
// app bundle (GoWindowManager.app, scripts/build_app.sh) registers its main app with
// SMAppService.mainApp, as upstream's LaunchOnLogin does. Any other binary keeps
// the per-user LaunchAgent in login_item.go, which the bundle does not need.
type launchAtLoginBackend interface {
	// Enabled is true when the login item is active. For SMAppService that is
	// upstream's status == .enabled, so a pending approval reads as not enabled.
	Enabled() (bool, error)
	// Enable makes the login item active for a listener started with configPath
	// (empty when there is none) and menuBar. It returns a description for output.
	Enable(configPath string, menuBar bool) (string, error)
	// Disable removes the login item. It reports false, and no error, when there
	// was nothing to remove.
	Disable() (bool, error)
	// Describe names the login item for messages.
	Describe() string
}

// launchAgentBackend is the per-user LaunchAgent. Its behavior is login_item.go's
// loginItemAgent unchanged.
type launchAgentBackend struct {
	agent *loginItemAgent
}

func (b *launchAgentBackend) Enabled() (bool, error) {
	status, err := b.agent.Status()
	if err != nil {
		return false, err
	}
	return status.Installed, nil
}

func (b *launchAgentBackend) Enable(configPath string, menuBar bool) (string, error) {
	return b.agent.Install(configPath, menuBar)
}

func (b *launchAgentBackend) Disable() (bool, error) {
	return b.agent.Remove()
}

func (b *launchAgentBackend) Describe() string {
	return "LaunchAgent at " + b.agent.plistPath
}

// SMAppService.mainApp status raw values, as the Service Management framework
// reports them. unavailableSMAppService is -1, which the native bridge returns
// before macOS 13.
const (
	smAppServiceNotRegistered   = 0
	smAppServiceEnabled         = 1
	smAppServiceRequiresApprove = 2
	smAppServiceNotFound        = 3
	smAppServiceUnavailable     = -1
)

// smAppServiceDescription names the SMAppService login item in output.
const smAppServiceDescription = "login item (SMAppService)"

// smAppServiceApprovalNote is added to the description when the login item was
// registered but the user has not approved it yet.
const smAppServiceApprovalNote = smAppServiceDescription + ": approval needed in System Settings > General > Login Items"

// smAppServiceNative is the Service Management calls the backend makes. Tests
// replace smAppService with fakes; the default calls the native bridge.
type smAppServiceNative struct {
	// Status returns the SMAppServiceStatus raw value, or -1 when unavailable.
	Status func() int
	// Register and Unregister change the main app's login item.
	Register   func() error
	Unregister func() error
}

// smAppService is the Service Management calls in use. It is a variable so tests
// can substitute fakes.
var smAppService = smAppServiceNative{
	Status:     nativeSMAppServiceStatus,
	Register:   nativeSMAppServiceRegister,
	Unregister: nativeSMAppServiceUnregister,
}

// smAppServiceBackend registers the main app with SMAppService.mainApp, as
// upstream's LaunchOnLogin does. The configPath and menuBar arguments of Enable
// are ignored: the bundle's double-click launch already runs listen --menu-bar
// with the bundle's settings file (see bundleLaunchArgs), so a registered app
// starts the same way the bundle does.
type smAppServiceBackend struct {
	native smAppServiceNative
}

func (b *smAppServiceBackend) status() (int, error) {
	status := b.native.Status()
	if status == smAppServiceUnavailable {
		return status, fmt.Errorf("launch at login: SMAppService is unavailable")
	}
	return status, nil
}

func (b *smAppServiceBackend) Enabled() (bool, error) {
	status, err := b.status()
	if err != nil {
		return false, err
	}
	return status == smAppServiceEnabled, nil
}

// Enable registers the main app. An enabled login item is unregistered first, as
// upstream's setLaunchOnLogin does, so the registration is made again. The
// description notes a registration that still needs approval in System Settings.
func (b *smAppServiceBackend) Enable(string, bool) (string, error) {
	status, err := b.status()
	if err != nil {
		return "", err
	}
	if status == smAppServiceEnabled {
		if err := b.native.Unregister(); err != nil {
			return "", fmt.Errorf("launch at login: unregister: %w", err)
		}
	}
	if err := b.native.Register(); err != nil {
		return "", fmt.Errorf("launch at login: register: %w", err)
	}
	after, err := b.status()
	if err != nil {
		return "", err
	}
	if after == smAppServiceRequiresApprove {
		return smAppServiceApprovalNote, nil
	}
	return smAppServiceDescription, nil
}

// Disable unregisters the main app when it is enabled or waiting for approval.
// Any other status has nothing to remove and reports false.
func (b *smAppServiceBackend) Disable() (bool, error) {
	status, err := b.status()
	if err != nil {
		return false, err
	}
	if status != smAppServiceEnabled && status != smAppServiceRequiresApprove {
		return false, nil
	}
	if err := b.native.Unregister(); err != nil {
		return false, fmt.Errorf("launch at login: unregister: %w", err)
	}
	return true, nil
}

func (b *smAppServiceBackend) Describe() string {
	return smAppServiceDescription
}

// launchAtLoginBackendFor returns the backend for the running binary. The app
// bundle uses SMAppService when the API is available. Otherwise, including a
// plain binary and a bundle on macOS before 13, it uses agent.
func launchAtLoginBackendFor(executable string, agent *loginItemAgent) launchAtLoginBackend {
	if isAppBundleExecutable(executable) && smAppService.Status() != smAppServiceUnavailable {
		return &smAppServiceBackend{native: smAppService}
	}
	return &launchAgentBackend{agent: agent}
}

// defaultLaunchAtLogin returns the user's LaunchAgent and the launch-at-login
// backend for the running binary.
func defaultLaunchAtLogin() (*loginItemAgent, launchAtLoginBackend, error) {
	agent, err := defaultLoginItemAgent()
	if err != nil {
		return nil, nil, err
	}
	return agent, launchAtLoginBackendFor(runningExecutablePath(), agent), nil
}
