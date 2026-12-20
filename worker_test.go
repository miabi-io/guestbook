package main

import "testing"

func TestBlockedWord(t *testing.T) {
	words := []string{"spam", "scam"}
	cases := map[string]string{
		"Great demo!":            "",
		"buy SPAM now":           "spam",
		"it's a scam.":           "scam",
		"scampi for dinner":      "",
		"spam-free zone, honest": "spam",
	}
	for text, want := range cases {
		if got := blockedWord(text, words); got != want {
			t.Errorf("blockedWord(%q) = %q, want %q", text, got, want)
		}
	}
}
