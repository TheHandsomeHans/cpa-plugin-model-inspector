//go:build windows && cgo

package main

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"cpa-model-inspector/internal/hostplugin"
)

// Simulate the native wrapper's read lock around an in-flight host callback.
// Shutdown must not clear the host API until that call has returned.
func TestABIShutdownWaitsForNativeCallback(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	p, err := hostplugin.New(func(string, []byte) (json.RawMessage, error) {
		close(entered)
		<-release
		return nil, errors.New("callback failed")
	})
	if err != nil {
		t.Fatal(err)
	}
	state.Lock()
	if state.plugin != nil {
		state.Unlock()
		t.Fatal("ABI already initialized")
	}
	state.plugin = p
	state.Unlock()
	callDone := make(chan struct{})
	go func() {
		defer close(callDone)
		state.RLock()
		defer state.RUnlock()
		state.plugin.Handle("management.handle", []byte(`{"Method":"GET","Path":"/v0/management/model-inspector/inventory"}`))
	}()
	<-entered
	done := make(chan struct{})
	go func() { cliproxyPluginShutdown(); close(done) }()
	select {
	case <-done:
		t.Fatal("shutdown released native API during callback")
	default:
	}
	close(release)
	select {
	case <-callDone:
	case <-time.After(time.Second):
		t.Fatal("callback did not finish")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown did not finish")
	}
	state.RLock()
	defer state.RUnlock()
	if state.plugin != nil {
		t.Fatal("plugin was not released")
	}
}
