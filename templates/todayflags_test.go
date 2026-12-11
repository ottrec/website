package templates

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"
)

// TestTodayFlagsTS checks that static/todayflags.ts is up to date with the
// session flags, by running the generator again, and that the generator's
// bit positions are the real ones.
func TestTodayFlagsTS(t *testing.T) {
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Skipf("go command unavailable: %v", err)
	}
	tmp := filepath.Join(t.TempDir(), "todayflags.ts")
	if out, err := exec.Command(goBin, "run", "todayflags_gen.go", tmp).CombinedOutput(); err != nil {
		t.Fatalf("todayflags_gen.go: %v\n%s", err, out)
	}
	want, err := os.ReadFile(tmp)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../static/todayflags.ts")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("static/todayflags.ts is stale; run go generate ./templates")
	}
	bits := map[string]int{}
	for _, m := range regexp.MustCompile(`(?m)^\t(\w+): 1 << (\d+),$`).FindAllSubmatch(want, -1) {
		bits[string(m[1])], _ = strconv.Atoi(string(m[2]))
	}
	for name, flag := range map[string]int{"CANCELLED": todayFCancelled, "RESV_MAYBE": todayFResvMaybe, "FIXED": todayFFixed, "SQUASH": todayFSquash} {
		if bit, ok := bits[name]; !ok || 1<<bit != flag {
			t.Errorf("flag %s is bit %d (found %v), todayview.go has %#x", name, bit, ok, flag)
		}
	}
}
