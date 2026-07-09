//go:build darwin

package main

import (
	"sort"
	"strings"
	"testing"
)

// The cost of a second language is drift. This makes drift a build failure
// rather than a bare key printed to a user's terminal.
func TestLangTablesHaveIdenticalKeys(t *testing.T) {
	var missingFR, extraFR []string
	for k := range en {
		if _, ok := fr[k]; !ok {
			missingFR = append(missingFR, k)
		}
	}
	for k := range fr {
		if _, ok := en[k]; !ok {
			extraFR = append(extraFR, k)
		}
	}
	sort.Strings(missingFR)
	sort.Strings(extraFR)
	if len(missingFR) > 0 {
		t.Errorf("keys present in en, missing in fr: %v", missingFR)
	}
	if len(extraFR) > 0 {
		t.Errorf("keys present in fr, missing in en: %v", extraFR)
	}
}

// A format string that loses or gains a verb prints garbage like %!s(MISSING).
func TestLangTablesHaveMatchingVerbs(t *testing.T) {
	for k, enMsg := range en {
		if got, want := countVerbs(fr[k]), countVerbs(enMsg); got != want {
			t.Errorf("key %q: fr has %d format verbs, en has %d", k, got, want)
		}
	}
}

func countVerbs(s string) int {
	n := 0
	for i := 0; i < len(s)-1; i++ {
		if s[i] != '%' {
			continue
		}
		if s[i+1] == '%' {
			i++
			continue
		}
		n++
	}
	return n
}

// Every key referenced from the registry must exist, or a note renders as its
// own key.
func TestRegistryNoteKeysExist(t *testing.T) {
	home := "/tmp/fake"
	for _, tgt := range registry(home) {
		if tgt.Note == "" {
			continue
		}
		if _, ok := en[tgt.Note]; !ok {
			t.Errorf("target %q references unknown message key %q", tgt.ID, tgt.Note)
		}
	}
	for _, s := range suggestions(home) {
		if _, ok := en[s.Why]; !ok {
			t.Errorf("suggestion %q references unknown message key %q", s.Cmd, s.Why)
		}
	}
}

func TestLocaleSelection(t *testing.T) {
	cases := []struct {
		name               string
		lcAll, lcMsg, lang string
		french             bool
	}{
		{"unset", "", "", "", false},
		{"LANG french", "", "", "fr_FR.UTF-8", true},
		{"LANG english", "", "", "en_US.UTF-8", false},
		{"LC_ALL wins over LANG", "en_US.UTF-8", "", "fr_FR.UTF-8", false},
		{"LC_ALL french wins", "fr_FR.UTF-8", "", "en_US.UTF-8", true},
		{"LC_MESSAGES beats LANG", "", "fr_FR.UTF-8", "en_US.UTF-8", true},
		{"C locale", "C", "", "fr_FR.UTF-8", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LC_ALL", tc.lcAll)
			t.Setenv("LC_MESSAGES", tc.lcMsg)
			t.Setenv("LANG", tc.lang)
			if got := localeIsFrench(); got != tc.french {
				t.Errorf("localeIsFrench() = %v, want %v", got, tc.french)
			}
		})
	}
}

// An unknown key must never reach the terminal as a bare key when English has it.
func TestTranslateFallsBackToEnglish(t *testing.T) {
	active = table{} // simulate an incomplete table
	if got := t2("clean.nothing"); got != en["clean.nothing"] {
		t.Errorf("t() = %q, want English fallback", got)
	}
	if got := t2("no.such.key"); got != "no.such.key" {
		t.Errorf("t() = %q, want the key itself", got)
	}
	if strings.TrimSpace(t2("usage")) == "" {
		t.Error("usage must never be empty")
	}
	active = nil
}

// t2 aliases t so the test's *testing.T shadow does not collide.
func t2(k string) string { return t(k) }
