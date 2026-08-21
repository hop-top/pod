package computeruse

import (
	"strings"
	"testing"
)

// TestMachineIDIsStableAndNonEmpty pins the identity a session needs
// to mean anything off the machine that wrote it.
//
// A session records a local port and a forward pid. Both are facts
// about ONE machine: a pid from a laptop is meaningless (or worse,
// collides) elsewhere. Stamping the machine is what lets a later
// reader tell "this record is mine to act on" from "this belongs to
// my other laptop".
func TestMachineIDIsStableAndNonEmpty(t *testing.T) {
	first := MachineID()
	if first == "" {
		t.Fatal("MachineID is empty; a session could not be attributed")
	}
	if second := MachineID(); second != first {
		t.Errorf("MachineID drifted: %q then %q", first, second)
	}
	if strings.ContainsAny(first, " \t\n") {
		t.Errorf("MachineID %q carries whitespace", first)
	}
}

// TestSessionIsLocalToThisMachine is the rule a cross-machine listing
// depends on: a record stamped elsewhere must never be treated as
// actionable here, because its pid and port name another host.
func TestSessionIsLocalToThisMachine(t *testing.T) {
	mine := Session{MachineID: MachineID()}
	if !mine.IsLocal() {
		t.Error("a session stamped by this machine reads as remote")
	}

	theirs := Session{MachineID: "some-other-laptop"}
	if theirs.IsLocal() {
		t.Error("a session from another machine reads as local; " +
			"its pid and port would be acted on here")
	}

	// A record written before machine stamping existed has no id.
	// Treating it as local preserves the old single-machine
	// behaviour rather than stranding it.
	legacy := Session{}
	if !legacy.IsLocal() {
		t.Error("an unstamped legacy session reads as remote")
	}
}
