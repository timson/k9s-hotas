package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/timson/k9s-hotas/internal/k9s"
	"github.com/timson/k9s-hotas/internal/runstate"
	"github.com/timson/k9s-hotas/internal/safety"
)

func TestPluginsCommandIsMadeAbsolute(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if status := run([]string{"plugins", "--command", "bin/k9s-hotas"}, nil, &stdout, &stderr); status != 0 {
		t.Fatalf("status = %d, stderr = %q", status, stderr.String())
	}
	absolute, err := filepath.Abs("bin/k9s-hotas")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stdout.String(), "command: "+absolute) {
		t.Fatalf("plugin command was not absolute:\n%s", stdout.String())
	}
}

func TestK9sLaunchArgsForceRequestedAccessMode(t *testing.T) {
	writeArgs := k9sLaunchArgs([]string{"--readonly"}, []string{"-n", "default"}, true)
	if writeArgs[len(writeArgs)-1] != "--write" {
		t.Fatalf("write args = %v", writeArgs)
	}
	readOnlyArgs := k9sLaunchArgs([]string{"--write"}, nil, false)
	if readOnlyArgs[len(readOnlyArgs)-1] != "--readonly" {
		t.Fatalf("read-only args = %v", readOnlyArgs)
	}
}

func TestNativeRequestActionsUseSafetyGateActions(t *testing.T) {
	tests := map[runstate.RequestKind]string{
		runstate.RequestScale:           "resource.scale",
		runstate.RequestRestartWorkload: "resource.restart",
		runstate.RequestRestartPod:      "resource.restart",
		runstate.RequestDelete:          "resource.delete",
	}
	for request, expected := range tests {
		action, err := nativeRequestAction(request)
		if err != nil {
			t.Fatal(err)
		}
		if action != expected {
			t.Fatalf("nativeRequestAction(%q) = %q, want %q", request, action, expected)
		}
	}
}

func TestNativeScaleZeroRequiresAdmin(t *testing.T) {
	zero, one := 0, 1
	if nativeScaleTargetAllowed(&zero, true, false, safety.ModeOperate) {
		t.Fatal("OPERATE mode allowed scale to zero")
	}
	if nativeScaleTargetAllowed(&zero, false, false, safety.ModeAdmin) {
		t.Fatal("scale to zero ignored allowZero")
	}
	if !nativeScaleTargetAllowed(&zero, true, false, safety.ModeAdmin) {
		t.Fatal("ADMIN mode with allowZero rejected zero")
	}
	if !nativeScaleTargetAllowed(&one, false, false, safety.ModeOperate) {
		t.Fatal("OPERATE mode rejected nonzero target")
	}
	if nativeScaleTargetAllowed(&one, false, true, safety.ModeOperate) {
		t.Fatal("OPERATE mode accepted an ADMIN-only scale profile")
	}
	if !nativeScaleTargetAllowed(&one, false, true, safety.ModeAdmin) {
		t.Fatal("ADMIN mode rejected an ADMIN-only scale profile")
	}
}

func TestNativeDeleteDialogDisarmsOutsideAdmin(t *testing.T) {
	dialogs := &k9s.NativeDialogs{}
	if _, err := dialogs.Open(runstate.RequestDelete, nil, time.Unix(100, 0)); err != nil {
		t.Fatal(err)
	}
	if nativeDialogAllowed(dialogs, safety.ModeOperate, false, false) {
		t.Fatal("native delete dialog remained authorized in OPERATE mode")
	}
	if !nativeDialogAllowed(dialogs, safety.ModeAdmin, false, false) {
		t.Fatal("native delete dialog was not authorized in ADMIN mode")
	}
}

func TestRequestCommandSignalsRunningWrapper(t *testing.T) {
	store, err := runstate.New(runstate.Snapshot{MutationsEnabled: true, Mode: "operate"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	t.Setenv(runstate.StatePathEnv, store.Path())
	var stdout, stderr bytes.Buffer
	if status := run([]string{
		"request", "scale",
		"--resource-group", "apps",
		"--resource-version", "v1",
		"--resource-name", "deployments",
		"--namespace", "default",
		"--name", "api",
	}, nil, &stdout, &stderr); status != 0 {
		t.Fatalf("status = %d, stderr = %q", status, stderr.String())
	}
	requests, err := store.DrainRequests()
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0].Kind != runstate.RequestScale {
		t.Fatalf("requests = %#v", requests)
	}
	if requests[0].Target == nil || requests[0].Target.Name != "api" || requests[0].Target.Resource != "deployments" {
		t.Fatalf("request target = %#v", requests[0].Target)
	}
}

func TestScaleDialogUsesPageActionsForProfileSelection(t *testing.T) {
	dialogs := &k9s.NativeDialogs{}
	if action := contextualScaleProfileAction("page.down", dialogs); action != "" {
		t.Fatalf("inactive dialog action = %q", action)
	}
	value := 5
	if _, err := dialogs.Open(runstate.RequestScale, &value, time.Now()); err != nil {
		t.Fatal(err)
	}
	if action := contextualScaleProfileAction("page.up", dialogs); action != "scale.profile.previous" {
		t.Fatalf("page up action = %q", action)
	}
	if action := contextualScaleProfileAction("page.down", dialogs); action != "scale.profile.next" {
		t.Fatalf("page down action = %q", action)
	}
}
