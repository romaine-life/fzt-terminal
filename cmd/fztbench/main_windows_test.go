package main

import "testing"

// A path with a space reaches tmux quoted for CreateProcess, and tmux's parser gets its
// backslashes and quotes escaped (an unescaped \U is a parse error).
func TestProgram(t *testing.T) {
	got := program(`C:\Program Files\at-home\fzt\current\fzt.exe`, "--yaml", `C:\Users\x\menu.yaml`)
	want := `"\"C:\\Program Files\\at-home\\fzt\\current\\fzt.exe\"" "--yaml" "C:\\Users\\x\\menu.yaml"`
	if got != want {
		t.Errorf("program() = %s\nwant        %s", got, want)
	}
}

func TestMenuFirstRow(t *testing.T) {
	m := menuYAML(3)
	if want := "- name: " + firstRow + " item 0\n"; m[:len(want)] != want {
		t.Errorf("menu starts %q, want %q", m[:len(want)], want)
	}
}
