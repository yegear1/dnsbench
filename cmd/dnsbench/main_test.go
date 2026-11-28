package main

import "testing"

func TestRunSmoke(t *testing.T) {
	if code := run([]string{"--version"}); code != 0 {
		t.Fatalf("expected exit code 0 for --version, got %d", code)
	}
	if code := run(nil); code != 0 {
		t.Fatalf("expected exit code 0 for default usage, got %d", code)
	}
}
