package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// The menu bar controller's side of the settings window: opening and updating
// it, applying its queued changes through the --config file, and Import and
// Export.

// settingsEnv is the model environment for the controller's current state.
func (c *menuBarController) settingsEnv() settingsWindowEnv {
	portrait := false
	if c.displays != nil {
		if ds, _, err := c.displays(); err == nil {
			portrait = portraitDisplayConnected(ds)
		}
	}
	return settingsWindowEnv{
		PortraitConnected:  portrait,
		RowErrors:          c.settingsErrors,
		HasConfig:          c.configPath != "",
		ConfigDir:          settingsConfigDir(c.configPath),
		LoginItemAvailable: c.loginItem != nil,
		LaunchAtLogin:      c.launchAtLogin,
		Version:            installedVersion(),
		SeparateSpaces:     screensHaveSeparateSpacesFunc(),
	}
}

func (c *menuBarController) settingsModel() []byte {
	return encodeSettingsWindowModel(settingsWindowModelFor(c.settings, c.settingsEnv()))
}

// openSettings opens the settings window, or brings it forward, as upstream's
// openPreferences does.
func (c *menuBarController) openSettings() error {
	if c.settingsWindow == nil {
		return nil
	}
	c.refreshLaunchAtLogin()
	return c.settingsWindow.Show(c.settingsModel())
}

// updateSettings shows the current settings in the open window.
func (c *menuBarController) updateSettings() {
	if c.settingsWindow != nil {
		c.settingsWindow.Update(c.settingsModel())
	}
}

// pollSettings applies the changes the window queued, oldest first. The window is
// updated afterwards whatever the outcome, so a refused or failed change shows the
// setting as it is. A fatal reload error stops at once.
func (c *menuBarController) pollSettings() error {
	if c.settingsWindow == nil {
		return nil
	}
	var errs []error
	handled := false
	for {
		change, ok := c.settingsWindow.Take()
		if !ok {
			break
		}
		handled = true
		err := c.applySettingsChange(change)
		// A refusal the window words itself is shown on the row until the row's
		// next change.
		delete(c.settingsErrors, change.ID)
		if msg := settingsRowError(err); msg != "" {
			if c.settingsErrors == nil {
				c.settingsErrors = map[string]string{}
			}
			c.settingsErrors[change.ID] = msg
		}
		if err != nil {
			var fatal *fatalShortcutReloadError
			if errors.As(err, &fatal) {
				return err
			}
			errs = append(errs, err)
		}
	}
	if handled {
		c.updateSettings()
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// applySettingsChange writes one change to the --config file and reloads the
// listener, as the menu items do.
func (c *menuBarController) applySettingsChange(change settingsWindowChange) error {
	if change.ID == settingsIDExportRectangleConfig {
		return c.exportRectangleConfig(change.Value)
	}
	if c.configPath == "" {
		c.log("menu bar: settings need --config so the change can be saved")
		return nil
	}
	switch change.ID {
	case settingsIDImportRectangleConfig:
		return c.importRectangleConfig(change.Value)
	}
	if change.ID == settingsIDLaunchOnLogin {
		enable, err := strconv.ParseBool(change.Value)
		if err != nil {
			return fmt.Errorf("settings window: launchOnLogin must be true or false, got %q", change.Value)
		}
		return c.setLaunchAtLogin(enable)
	}
	var applyErr error
	changed, err := editSettingsFile(c.configPath, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		changed, err := applySettingsWindowChangeOn(s, change, c.todoVisibleWidth())
		applyErr = err
		return changed && err == nil
	})
	if applyErr != nil {
		return applyErr
	}
	if err != nil || !changed {
		return err
	}
	return c.reloadListener()
}

// todoVisibleWidth is the visible width of the display the Todo sidebar uses,
// the primary display, or 0 when it is unknown.
func (c *menuBarController) todoVisibleWidth() float64 {
	if c.displays == nil {
		return 0
	}
	ds, primary, err := c.displays()
	if err != nil || primary < 0 || primary >= len(ds) {
		return 0
	}
	return ds[primary].Visible.Width
}

// exportRectangleConfig writes the settings in use to path as a Rectangle
// RectangleConfig.json document, as upstream's Export button does. It needs no
// --config file. Settings Rectangle has no key for are logged and left out.
func (c *menuBarController) exportRectangleConfig(path string) error {
	if path == "" {
		return fmt.Errorf("settings window: export needs a file")
	}
	data, notes, err := ExportRectangleConfig(c.settings)
	if err != nil {
		return err
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("settings window: export: %w", err)
	}
	for _, note := range notes {
		c.log("menu bar: export: %s: %s: %s", note.Kind, note.Key, note.Message)
	}
	c.log("menu bar: exported settings to %s", path)
	return nil
}

// importRectangleConfig replaces the --config file with the settings converted
// from the Rectangle RectangleConfig.json document at path and reloads, as
// upstream's Import button loads the file into its defaults. The window asks
// before the panel opens. A document that does not convert leaves the file as it
// was.
func (c *menuBarController) importRectangleConfig(path string) error {
	if path == "" {
		return fmt.Errorf("settings window: import needs a file")
	}
	settings, notes, err := importRectangleConfigFile(path)
	if err != nil {
		return err
	}
	for _, note := range notes {
		c.log("menu bar: import: %s: %s: %s", note.Kind, note.Key, note.Message)
	}
	if err := WriteSettingsFile(c.configPath, settings); err != nil {
		return err
	}
	c.log("menu bar: imported %s into %s", path, c.configPath)
	return c.reloadListener()
}

// importRectangleConfigFile converts the Rectangle export at path.
func importRectangleConfigFile(path string) (SettingsSnapshot, []ImportNote, error) {
	f, err := os.Open(path)
	if err != nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("open Rectangle config: %w", err)
	}
	defer f.Close()
	return ImportRectangleConfig(f)
}

// settingsConfigDir is the absolute folder of the --config file, or "" without one.
func settingsConfigDir(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return filepath.Dir(path)
}
