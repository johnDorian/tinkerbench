package runner

import "testing"

// Fritzing builds perfboards of any size itself, so the unknown-part check must let them through.
func TestPerfboardsAreBuiltIn(t *testing.T) {
	for _, id := range []string{"30.20PerfboardModuleID", "5.5PerfboardModuleID", "WireModuleID", "PerfboardModuleID"} {
		if !builtin(id) {
			t.Errorf("%s is not built in", id)
		}
	}
	for _, id := range []string{"300.20PerfboardModuleID", "15.20Stripboard2ModuleID", "NoSuchModuleID"} {
		if builtin(id) {
			t.Errorf("%s is built in", id)
		}
	}
}

// The real render says this for every perfboard in the sketch. It is harmless, so it is not a warning;
// a missing part of the sketch still is.
func TestScanLogSkipsPerfboardModuleWarning(t *testing.T) {
	log := `module id 14.10PerfboardModuleID not found in database
"module id 14.10PerfboardModuleID not found in database"
module id 555ModuleID not found in database
missing part R9`
	modules := []string{"14.10PerfboardModuleID", "555ModuleID"}
	errs, warns := scanLog(log, modules)
	if len(errs) != 0 {
		t.Errorf("errors: %v", errs)
	}
	want := []string{"module id 555ModuleID not found in database", "missing part R9"}
	if len(warns) != len(want) {
		t.Fatalf("warnings = %q, want %q", warns, want)
	}
	for i := range want {
		if warns[i] != want[i] {
			t.Errorf("warning %d = %q, want %q", i, warns[i], want[i])
		}
	}
}
