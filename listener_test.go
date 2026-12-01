package main

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeHotkeys struct {
	events            []Shortcut
	started, stopped  bool
	startErr, stopErr error
	onNext            func()
	nextErr           error
}

func (f *fakeHotkeys) Start() error { f.started = true; return f.startErr }
func (f *fakeHotkeys) Next(time.Duration) (Shortcut, error) {
	if f.nextErr != nil {
		return Shortcut{}, f.nextErr
	}
	if len(f.events) == 0 {
		return Shortcut{}, errors.New("test end")
	}
	e := f.events[0]
	f.events = f.events[1:]
	if f.onNext != nil {
		f.onNext()
	}
	return e, nil
}

func TestRunListenerStartFailureDoesNotAct(t *testing.T) {
	f := &fakeHotkeys{startErr: errors.New("registration conflict"), events: []Shortcut{{Key: "A", Action: "left"}}}
	actions := 0
	err := runListener(context.Background(), f, listenerLoop{action: func(Shortcut) error { actions++; return nil }, report: func(error) {}})
	if err == nil || actions != 0 || f.stopped {
		require.FailNowf(t, "test failure", "err=%v actions=%d stopped=%v", err, actions, f.stopped)
	}
}

func TestRunListenerPollFailureStops(t *testing.T) {
	f := &fakeHotkeys{nextErr: errors.New("poll error")}
	actions := 0
	err := runListener(context.Background(), f, listenerLoop{action: func(Shortcut) error { actions++; return nil }, report: func(error) {}})
	if err == nil || actions != 0 || !f.stopped {
		require.FailNowf(t, "test failure", "err=%v actions=%d stopped=%v", err, actions, f.stopped)
	}
}
func (f *fakeHotkeys) Stop() error { f.stopped = true; return f.stopErr }

func TestRunListenerRunsActionsContinuesAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}, {Key: "B", Action: "right"}}}
	var called, reported []string
	err := runListener(ctx, f, listenerLoop{action: func(s Shortcut) error {
		called = append(called, s.Action)
		if s.Action == "left" {
			return errors.New("one action failed")
		}
		cancel()
		return nil
	}, report: func(e error) { reported = append(reported, e.Error()) }})
	require.NoError(t, err)
	if !f.started || !f.stopped || strings.Join(called, ",") != "left,right" || strings.Join(reported, ",") != "one action failed" {
		require.FailNowf(t, "test failure", "state: started=%v stopped=%v called=%v reported=%v", f.started, f.stopped, called, reported)
	}
}

func TestRunListenerPassesActionGroupsIntact(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shortcut := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}}
	f := &fakeHotkeys{events: []Shortcut{shortcut}}
	noErr(t, runListener(ctx, f, listenerLoop{action: func(got Shortcut) error {
		require.Equalf(t, "left-half,right-half", strings.Join(got.Actions, ","), "listener received shortcut %+v", got)
		cancel()
		return nil
	}, report: func(error) {}}))
}

func TestRunListenerCancellationDuringPollSkipsAction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}}, onNext: cancel}
	actions := 0
	noErr(t, runListener(ctx, f, listenerLoop{action: func(Shortcut) error { actions++; return nil }, report: func(error) {}}))
	if actions != 0 || !f.stopped {
		require.FailNowf(t, "test failure", "actions=%d stopped=%v", actions, f.stopped)
	}
}

func TestRunListenerCanceledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeHotkeys{}
	noErr(t, runListener(ctx, f, listenerLoop{action: func(Shortcut) error { return nil }, report: func(error) {}}))
	if f.started || f.stopped {
		require.FailNowf(t, "test failure", "unexpected lifecycle: started=%v stopped=%v", f.started, f.stopped)
	}
}

func TestExecuteRoutesAndRejectsBeforeEffects(t *testing.T) {
	actions, listens := 0, 0
	action := func(string, SettingsSnapshot) error { actions++; return nil }
	listen := func(ctx context.Context, _ listenerConfig, _ *listenerReload, _ listenOptions, report func(error)) error {
		listens++
		return nil
	}
	{
		err := execute([]string{"typo"}, io.Discard, io.Discard, action, listen)
		require.Error(t, err, "expected invalid argument error")
	}
	require.False(t, actions != 0 || listens != 0, "invalid command caused native work")
	noErr(t, execute([]string{"right"}, io.Discard, io.Discard, action, listen))
	noErr(t, execute([]string{"listen"}, io.Discard, io.Discard, action, listen))
	require.Falsef(t, actions != 1 || listens != 1, "actions=%d listens=%d", actions, listens)
}

type fakeReconfigurableHotkeys struct {
	fakeHotkeys
	registered []Shortcut
	startCalls [][]Shortcut
	startErrs  []error
	stopCalls  int
}

func (f *fakeReconfigurableHotkeys) StartWithShortcuts(shortcuts []Shortcut) error {
	copyOf := append([]Shortcut(nil), shortcuts...)
	f.startCalls = append(f.startCalls, copyOf)
	if len(f.startErrs) > 0 {
		err := f.startErrs[0]
		f.startErrs = f.startErrs[1:]
		if err != nil {
			return err
		}
	}
	f.registered = copyOf
	return nil
}

func (f *fakeReconfigurableHotkeys) Stop() error {
	f.stopCalls++
	f.stopped = true
	return f.stopErr
}

func TestListenerReloadSuccessAppliesNewSettingsAndDispatch(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	oldShortcut := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	newShortcut := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{fakeHotkeys: fakeHotkeys{events: []Shortcut{newShortcut}}}
	f.registered = []Shortcut{oldShortcut}
	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGHUP
	applied := 0
	reload := &listenerReload{signals: signals, config: listenerConfig{Shortcuts: []Shortcut{oldShortcut}}, load: func() (listenerConfig, error) {
		return listenerConfig{Shortcuts: []Shortcut{newShortcut}}, nil
	}, apply: func(config listenerConfig) {
		applied++
		assert.Equalf(t, string("right-half"), config.Shortcuts[0].Action, "applied config = %+v", config)
	}}
	var actions []string
	err := runListener(ctx, f, listenerLoop{action: func(shortcut Shortcut) error {
		if f.registered[0].Key != shortcut.Key {
			require.FailNowf(t, "test failure", "stale shortcut dispatched: %+v; active=%+v", shortcut, f.registered)
		}
		actions = append(actions, shortcut.Action)
		cancel()
		return nil
	}, report: func(error) {}, reload: reload})
	require.NoError(t, err)
	if applied != 1 || strings.Join(actions, ",") != "right-half" || reload.config.Shortcuts[0].Key != "B" || f.stopCalls != 2 {
		require.FailNowf(t, "test failure", "applied=%d actions=%v config=%+v stopCalls=%d", applied, actions, reload.config, f.stopCalls)
	}
}

func TestListenerReloadInvalidConfigKeepsExistingRegistration(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	invalid := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "not-an-action"}
	f := &fakeReconfigurableHotkeys{fakeHotkeys: fakeHotkeys{events: []Shortcut{old}}}
	f.registered = []Shortcut{old}
	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGHUP
	applied, reports := 0, 0
	reload := &listenerReload{signals: signals, config: listenerConfig{Shortcuts: []Shortcut{old}}, load: func() (listenerConfig, error) { return listenerConfig{Shortcuts: []Shortcut{invalid}}, nil }, apply: func(listenerConfig) { applied++ }}
	err := runListener(ctx, f, listenerLoop{action: func(shortcut Shortcut) error { cancel(); return nil }, report: func(error) { reports++ }, reload: reload})
	require.NoError(t, err)
	if f.stopCalls != 1 || len(f.startCalls) != 0 || applied != 0 || reports != 1 || reload.config.Shortcuts[0].Key != "A" {
		require.FailNowf(t, "test failure", "stops=%d starts=%d applied=%d reports=%d config=%+v", f.stopCalls, len(f.startCalls), applied, reports, reload.config)
	}
}

func TestReplaceShortcutBindingsRestoresOldAfterConflict(t *testing.T) {
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	next := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{startErrs: []error{errors.New("native conflict"), nil}}
	err := replaceShortcutBindings(f, []Shortcut{old}, []Shortcut{next})
	var fatal *fatalShortcutReloadError
	require.Falsef(t, err == nil || errors.As(err, &fatal), "expected recoverable conflict, got %v", err)
	if len(f.registered) != 1 || f.registered[0].Key != "A" || f.stopCalls != 2 || len(f.startCalls) != 2 {
		require.FailNowf(t, "test failure", "registrar not restored: %+v stops=%d starts=%v", f.registered, f.stopCalls, f.startCalls)
	}
}

func TestReplaceShortcutBindingsFatalWhenRollbackFails(t *testing.T) {
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	next := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{startErrs: []error{errors.New("native conflict"), errors.New("restore conflict")}}
	err := replaceShortcutBindings(f, []Shortcut{old}, []Shortcut{next})
	var fatal *fatalShortcutReloadError
	require.ErrorAsf(t, err, &fatal, "expected fatal rollback error, got %v", err)
}

func TestListenerReloadFatalFailureStillCleansUp(t *testing.T) {
	ctx := context.Background()
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	next := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{fakeHotkeys: fakeHotkeys{events: []Shortcut{next}}, startErrs: []error{errors.New("native conflict"), errors.New("restore conflict")}}
	f.registered = []Shortcut{old}
	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGHUP
	reload := &listenerReload{signals: signals, config: listenerConfig{Shortcuts: []Shortcut{old}}, load: func() (listenerConfig, error) { return listenerConfig{Shortcuts: []Shortcut{next}}, nil }}
	err := runListener(ctx, f, listenerLoop{action: func(Shortcut) error { require.FailNow(t, "action ran after fatal reload failure"); return nil }, report: func(error) {}, reload: reload})
	var fatal *fatalShortcutReloadError
	if !errors.As(err, &fatal) || !f.stopped {
		require.FailNowf(t, "test failure", "err=%v cleanup=%v", err, f.stopped)
	}
}

func TestListenerReloadUnregisterFailureIsFatal(t *testing.T) {
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	next := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{fakeHotkeys: fakeHotkeys{stopErr: errors.New("unregister failure")}}
	f.registered = []Shortcut{old}
	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGHUP
	reload := &listenerReload{signals: signals, config: listenerConfig{Shortcuts: []Shortcut{old}}, load: func() (listenerConfig, error) { return listenerConfig{Shortcuts: []Shortcut{next}}, nil }}
	err := runListener(context.Background(), f, listenerLoop{action: func(Shortcut) error { return nil }, report: func(error) {}, reload: reload})
	var fatal *fatalShortcutReloadError
	if !errors.As(err, &fatal) || f.stopCalls != 2 {
		require.FailNowf(t, "test failure", "err=%v stop calls=%d", err, f.stopCalls)
	}
}

func TestListenerCancellationDuringReloadDoesNotReplaceBindings(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	signals := make(chan os.Signal, 1)
	signals <- syscall.SIGHUP
	f := &fakeReconfigurableHotkeys{}
	reload := &listenerReload{signals: signals, config: listenerConfig{Shortcuts: []Shortcut{old}}, load: func() (listenerConfig, error) {
		cancel()
		return listenerConfig{Shortcuts: []Shortcut{old}}, nil
	}}
	noErr(t, runListener(ctx, f, listenerLoop{action: func(Shortcut) error { require.FailNow(t, "unexpected action"); return nil }, report: func(error) {}, reload: reload}))
	if f.stopCalls != 1 || len(f.startCalls) != 0 {
		require.FailNowf(t, "test failure", "stops=%d registrations=%d; want only final cleanup", f.stopCalls, len(f.startCalls))
	}
}

func TestListenerReportsPollAndCleanupErrors(t *testing.T) {
	pollErr := errors.New("poll failed")
	stopErr := errors.New("cleanup failed")
	f := &fakeHotkeys{nextErr: pollErr, stopErr: stopErr}
	err := runListener(context.Background(), f, listenerLoop{action: func(Shortcut) error { return nil }, report: func(error) {}})
	require.Falsef(t, !errors.Is(err, pollErr) || !errors.Is(err, stopErr), "error %v must include both poll and cleanup failures", err)
}
