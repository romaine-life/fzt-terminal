package main

import "testing"

func TestMenuFirstRow(t *testing.T) {
	m := menuYAML(3)
	if want := "- name: " + firstRow + " item 0\n"; m[:len(want)] != want {
		t.Errorf("menu starts %q, want %q", m[:len(want)], want)
	}
}
