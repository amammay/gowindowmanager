package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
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
	err := runListener(context.Background(), f, func(Shortcut) error { actions++; return nil }, func(error) {})
	if err == nil || actions != 0 || f.stopped {
		t.Fatalf("err=%v actions=%d stopped=%v", err, actions, f.stopped)
	}
}

func TestRunListenerPollFailureStops(t *testing.T) {
	f := &fakeHotkeys{nextErr: errors.New("poll error")}
	actions := 0
	err := runListener(context.Background(), f, func(Shortcut) error { actions++; return nil }, func(error) {})
	if err == nil || actions != 0 || !f.stopped {
		t.Fatalf("err=%v actions=%d stopped=%v", err, actions, f.stopped)
	}
}
func (f *fakeHotkeys) Stop() error { f.stopped = true; return f.stopErr }

func TestRunListenerRunsActionsContinuesAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}, {Key: "B", Action: "right"}}}
	var called, reported []string
	err := runListener(ctx, f, func(s Shortcut) error {
		called = append(called, s.Action)
		if s.Action == "left" {
			return errors.New("one action failed")
		}
		cancel()
		return nil
	}, func(e error) { reported = append(reported, e.Error()) })
	if err != nil {
		t.Fatal(err)
	}
	if !f.started || !f.stopped || strings.Join(called, ",") != "left,right" || strings.Join(reported, ",") != "one action failed" {
		t.Fatalf("state: started=%v stopped=%v called=%v reported=%v", f.started, f.stopped, called, reported)
	}
}

func TestRunListenerPassesActionGroupsIntact(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	shortcut := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}}
	f := &fakeHotkeys{events: []Shortcut{shortcut}}
	if err := runListener(ctx, f, func(got Shortcut) error {
		if strings.Join(got.Actions, ",") != "left-half,right-half" {
			t.Fatalf("listener received shortcut %+v", got)
		}
		cancel()
		return nil
	}, func(error) {}); err != nil {
		t.Fatal(err)
	}
}

func TestRunListenerCancellationDuringPollSkipsAction(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}}, onNext: cancel}
	actions := 0
	if err := runListener(ctx, f, func(Shortcut) error { actions++; return nil }, func(error) {}); err != nil {
		t.Fatal(err)
	}
	if actions != 0 || !f.stopped {
		t.Fatalf("actions=%d stopped=%v", actions, f.stopped)
	}
}

func TestRunListenerCanceledBeforeStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f := &fakeHotkeys{}
	if err := runListener(ctx, f, func(Shortcut) error { return nil }, func(error) {}); err != nil {
		t.Fatal(err)
	}
	if f.started || f.stopped {
		t.Fatalf("unexpected lifecycle: started=%v stopped=%v", f.started, f.stopped)
	}
}

func TestExecuteRoutesAndRejectsBeforeEffects(t *testing.T) {
	actions, listens := 0, 0
	action := func(string, SettingsSnapshot) error { actions++; return nil }
	listen := func(ctx context.Context, _ listenerConfig, report func(error)) error {
		listens++
		return nil
	}
	if err := execute([]string{"typo"}, io.Discard, io.Discard, action, listen); err == nil {
		t.Fatal("expected invalid argument error")
	}
	if actions != 0 || listens != 0 {
		t.Fatal("invalid command caused native work")
	}
	if err := execute([]string{"right"}, io.Discard, io.Discard, action, listen); err != nil {
		t.Fatal(err)
	}
	if err := execute([]string{"listen"}, io.Discard, io.Discard, action, listen); err != nil {
		t.Fatal(err)
	}
	if actions != 1 || listens != 1 {
		t.Fatalf("actions=%d listens=%d", actions, listens)
	}
}
