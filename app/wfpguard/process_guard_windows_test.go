//go:build windows && amd64

package wfpguard

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"
)

func TestProcessGuardNativeABI(t *testing.T) {
	if unsafe.Sizeof(processFilter{}) != 200 ||
		unsafe.Offsetof(processFilter{}.Context) != 152 ||
		unsafe.Offsetof(processFilter{}.EffectiveWeight) != 184 ||
		unsafe.Sizeof(processFilterCondition{}) != 40 ||
		unsafe.Sizeof(processFilterEnum{}) != 72 {
		t.Fatalf("unexpected WFP native structures: filter=%d condition=%d enum=%d",
			unsafe.Sizeof(processFilter{}), unsafe.Sizeof(processFilterCondition{}), unsafe.Sizeof(processFilterEnum{}))
	}
}

func TestNativeProcessGuardInHyperV(t *testing.T) {
	if os.Getenv("DROPO_PROCESS_GUARD_LAB") != "1" || os.Getenv("COMPUTERNAME") != "DROPO-LAB" {
		t.Skip("dedicated Hyper-V guest only")
	}
	var marker struct {
		GuestOnly bool
		Platform  string
	}
	data, err := os.ReadFile(`C:\ProgramData\DropoLab\isolation.json`)
	if err != nil || json.Unmarshal(data, &marker) != nil || !marker.GuestOnly || marker.Platform != "hyper-v" {
		t.Fatal("isolated guest marker is missing")
	}
	if path := os.Getenv("DROPO_PROCESS_GUARD_FIXTURE_EXE"); path != "" {
		if filepath.Base(path) != "DropoGuardTest.exe" {
			t.Fatal("unexpected child fixture path")
		}
		if err := ReplaceProcessGuard([]string{path}, nil); err != nil {
			t.Fatal(err)
		}
		return
	}
	original := filepath.Join(os.Getenv("SystemRoot"), "System32", "curl.exe")
	data, err = os.ReadFile(original)
	if err != nil {
		t.Fatal(err)
	}
	protected := filepath.Join(t.TempDir(), "DropoGuardTest.exe")
	if err := os.WriteFile(protected, data, 0700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := ReplaceProcessGuard(nil, nil); err != nil {
			t.Errorf("clean up lab WFP filters: %v", err)
		}
	})
	probe := func(path string, expected bool) {
		t.Helper()
		body, err := exec.Command(path, "--disable", "--noproxy", "*", "-4", "-fsS",
			"--max-time", "6", "-o", "NUL", "-w", "%{http_code}", "https://example.com/").CombinedOutput()
		ok := err == nil && strings.TrimSpace(string(body)) == "200"
		if ok != expected {
			t.Fatalf("%s: reachable=%v want %v: %v %s", filepath.Base(path), ok, expected, err, body)
		}
	}
	probe(protected, true)
	child := exec.Command(os.Args[0], "-test.run=^TestNativeProcessGuardInHyperV$")
	child.Env = append(os.Environ(), "DROPO_PROCESS_GUARD_FIXTURE_EXE="+protected)
	if result, err := child.CombinedOutput(); err != nil {
		t.Fatalf("install WFP rules in child: %v %s", err, result)
	}
	// The process that installed the policy has exited. The kernel deny must
	// remain active until the explicit disarm below.
	probe(protected, false)
	probe(original, true)
	if err := ReplaceProcessGuard(nil, nil); err != nil {
		t.Fatal(err)
	}
	probe(protected, true)
}
