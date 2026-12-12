package main

import (
	"context"
	"net"
	"os"
	"testing"
	"time"
)

func TestRecoveryGuestPhysicalTLS(t *testing.T) {
	if os.Getenv("DROPO_RECOVERY_LAB") != "1" {
		t.Skip("dedicated Hyper-V acceptance only")
	}
	if _, err := os.Stat(`C:\ProgramData\DropoLab\isolation.json`); err != nil || os.Getenv("COMPUTERNAME") != "DROPO-LAB" {
		t.Fatal("isolated guest required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	p := recoveryProber{direct: recoveryPhysicalDial, allowed: validRecoveryHost}
	if !p.control(ctx) {
		t.Fatal("could not validate HTTPS on the guest's explicitly bound physical interface")
	}
	_, idx := residentialPhysicalNetwork()
	if _, err := net.InterfaceByIndex(int(idx)); err != nil {
		t.Fatal(err)
	}
}
