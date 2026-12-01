package main

import "testing"

func TestStartupBackgroundColour(t *testing.T) {
	for _, testCase := range []struct {
		name       string
		themeMode  string
		systemDark bool
		wantDark   bool
	}{
		{"explicit dark ignores light system", "dark", false, true},
		{"explicit light ignores dark system", "light", true, false},
		{"auto follows dark system", "auto", true, true},
		{"auto follows light system", "auto", false, false},
		{"unset follows dark system", "", true, true},
		{"unset follows light system", "", false, false},
		{"unknown value follows system", "sepia", true, true},
	} {
		got := startupBackgroundColour(testCase.themeMode, testCase.systemDark)
		want := lightWindowBackground
		if testCase.wantDark {
			want = darkWindowBackground
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", testCase.name, got, want)
		}
	}
}

func TestWindowBackgroundsAreOpaqueAndDistinct(t *testing.T) {
	if darkWindowBackground == lightWindowBackground {
		t.Fatal("dark and light backgrounds must differ")
	}
	if darkWindowBackground.Alpha != 255 || lightWindowBackground.Alpha != 255 {
		t.Fatalf("backgrounds must be opaque: %+v %+v", darkWindowBackground, lightWindowBackground)
	}
}
