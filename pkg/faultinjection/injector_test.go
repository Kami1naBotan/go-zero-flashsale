package faultinjection

import "testing"

func TestKeyNormalizesPrefix(t *testing.T) {
	injector := New(nil, true, "flashsale:fault")
	if got, want := injector.Key("point"), "flashsale:fault:point"; got != want {
		t.Fatalf("Key() = %q, want %q", got, want)
	}
}

func TestDisableWithoutRedis(t *testing.T) {
	injector := New(nil, true, "")
	if injector.Enabled() {
		t.Fatal("injector without redis must be disabled")
	}
}

func TestInjectedErrorDetection(t *testing.T) {
	err := Error(PointOrderAfterCommitBeforeAck)
	if !IsInjected(err) {
		t.Fatal("expected injected error")
	}
}
