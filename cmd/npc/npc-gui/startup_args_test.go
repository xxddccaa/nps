package main

import "testing"

func TestBuildRunCommandQuotesPathAndAddsHiddenFlag(t *testing.T) {
	for _, testCase := range []struct{ exePath, want string }{
		{`C:\Program Files\NPS\NPS Client\npc-gui.exe`, `"C:\Program Files\NPS\NPS Client\npc-gui.exe" --hidden`},
		{`C:\Users\小明\AppData\Local\Programs\npc-gui.exe`, `"C:\Users\小明\AppData\Local\Programs\npc-gui.exe" --hidden`},
		{`D:\npc-gui.exe`, `"D:\npc-gui.exe" --hidden`},
	} {
		if got := buildRunCommand(testCase.exePath); got != testCase.want {
			t.Errorf("buildRunCommand(%q) = %q, want %q", testCase.exePath, got, testCase.want)
		}
	}
}

func TestHasHiddenFlag(t *testing.T) {
	for _, testCase := range []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{}, false},
		{[]string{"--hidden"}, true},
		{[]string{"-hidden"}, true},
		{[]string{"--HIDDEN"}, true},
		{[]string{"--other", "--hidden", "x"}, true},
		{[]string{"--hidden-not"}, false},
		{[]string{"hidden"}, false},
		{[]string{`C:\Program Files\npc-gui.exe`}, false},
	} {
		if got := hasHiddenFlag(testCase.args); got != testCase.want {
			t.Errorf("hasHiddenFlag(%v) = %v, want %v", testCase.args, got, testCase.want)
		}
	}
}

func TestIsLegacyRunCommand(t *testing.T) {
	const exePath = `C:\Program Files\NPS\npc-gui.exe`
	for _, testCase := range []struct {
		current string
		want    bool
	}{
		{exePath, true},
		{`"` + exePath + `"`, true},
		{`c:\program files\nps\NPC-GUI.EXE`, true},
		{buildRunCommand(exePath), false},
		{`D:\Downloads\npc-gui.exe`, false},
		{``, false},
	} {
		if got := isLegacyRunCommand(testCase.current, exePath); got != testCase.want {
			t.Errorf("isLegacyRunCommand(%q) = %v, want %v", testCase.current, got, testCase.want)
		}
	}
}
