package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWindowsLogBudgetAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	a := &App{logPath: filepath.Join(dir, "dropo-20261201-120000.log")}
	if err := a.openLogFile(); err != nil {
		t.Fatal(err)
	}
	defer a.closeLogFile()
	payload := strings.Repeat("x", int(logSegment)/4)
	for i := 0; i < 52; i++ {
		a.writeLog(fmt.Sprintf("entry-%02d %s", i, payload))
	}
	files, err := logSegments(dir)
	if err != nil {
		t.Fatal(err)
	}
	var size int64
	for _, f := range files {
		size += f.Size()
	}
	if size > logBudget || size < logBudget-2*logSegment {
		t.Fatalf("retained %d bytes", size)
	}
	var snapshot bytes.Buffer
	if err = a.visitLogSegments(func(r io.Reader) error { _, e := io.Copy(&snapshot, r); return e }); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(snapshot.Bytes(), []byte("entry-00 ")) || !bytes.Contains(snapshot.Bytes(), []byte("entry-51 ")) {
		t.Fatal("snapshot did not keep most recent lines")
	}
}
func TestLegacyOversizeLogRetainsTail(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "dropo-20260101-000000.log")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Seek(logBudget, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = f.WriteString("\nlatest message\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	a := &App{logPath: filepath.Join(dir, "dropo-20261201-120000.log")}
	if err = a.openLogFile(); err != nil {
		t.Fatal(err)
	}
	a.closeLogFile()
	tail, err := os.ReadFile(path)
	if err != nil || string(tail) != "latest message\n" {
		t.Fatalf("legacy tail %q: %v", tail, err)
	}
}

func TestSupportVPNProxyRequiresDedicatedVPNRule(t *testing.T) {
	link := map[string]any{"inbound": []string{windowsProtectedLinkInbound}, "outbound": "auto-select"}
	config := map[string]any{
		"route":     map[string]any{"rules": []any{link}},
		"outbounds": []any{map[string]any{"type": "vless", "tag": "auto-select"}},
		"inbounds": []any{map[string]any{"type": "mixed", "listen_port": 8190}, map[string]any{
			"type": "socks", "tag": windowsProtectedLinkInbound, "listen": "127.0.0.1", "listen_port": 8191,
			"users": []any{map[string]any{"username": windowsProtectedLinkInbound, "password": "fixture"}},
		}},
	}
	if got := supportVPNProxy(config); got != "socks5://protected-router-link:fixture@127.0.0.1:8191" {
		t.Fatalf("wrong VPN probe inbound %q", got)
	}
	link["outbound"] = "direct"
	if supportVPNProxy(config) != "" {
		t.Fatal("ordinary policy cannot establish a VPN measurement")
	}
}

func TestMergeTemporaryLogsPreservesUnrelatedFiles(t *testing.T) {
	temp, logs := t.TempDir(), t.TempDir()
	name := "dropo-20261010-101010.log"
	for _, item := range []struct{ dir, name, text string }{{temp, name, "latest actions"}, {logs, name, "older"}, {temp, "other.log", "keep"}} {
		if err := os.WriteFile(filepath.Join(item.dir, item.name), []byte(item.text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Unix(100, 0)
	if err := os.Chtimes(filepath.Join(logs, name), old, old); err != nil {
		t.Fatal(err)
	}
	if err := mergeTemporaryLogs(temp, logs); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(filepath.Join(logs, name)); err != nil || string(data) != "latest actions" {
		t.Fatal("missing latest session", err)
	}
	if _, err := os.Stat(filepath.Join(temp, name)); !os.IsNotExist(err) {
		t.Fatal("duplicate remained")
	}
	if _, err := os.Stat(filepath.Join(temp, "other.log")); err != nil {
		t.Fatal(err)
	}
}
