package regionmap

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestMirrorRotationRestartAndReplay(t *testing.T) {
	key, signer, _ := ed25519.GenerateKey(nil)
	d := directory{key: key, path: filepath.Join(t.TempDir(), "snapshot.json")}
	seal := func(p Addresses) []byte {
		body, _ := json.Marshal(p)
		raw, _ := json.Marshal(map[string][]byte{"Payload": body, "Signature": ed25519.Sign(signer, body)})
		return raw
	}
	a := Addresses{1, France, Finland, "dropo-regions-v1"}
	original := seal(a)
	if err := d.accept(original, true); err != nil {
		t.Fatal(err)
	}
	a.Revision++
	a.Finland = "8.8.4.4"
	next := seal(a)
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(next) }))
	defer mirror.Close()
	d.fetch(context.Background(), mirror.Client(), mirror.URL)
	if got := d.current.Load(); got == nil || *got != a {
		t.Fatalf("new address missing: %v", got)
	}
	if err := d.accept(next, true); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(d.path)
	if err != nil {
		t.Fatal(err)
	}
	restarted := directory{key: key, path: d.path}
	if err := restarted.accept(saved, false); err != nil {
		t.Fatal(err)
	}
	conflict := a
	conflict.France = "8.8.8.8"
	invalid := [][]byte{original, seal(conflict), next[:len(next)-1], make([]byte, maxBytes+1)}
	for _, ip := range []string{"127.0.0.1", "100.95.77.8", "192.0.2.12", "::1", "224.0.0.1", "10.0.0.1", "0.0.0.1"} {
		private := a
		private.Revision++
		private.Finland = ip
		invalid = append(invalid, seal(private))
	}
	forged := a
	forged.Revision++
	_, other, _ := ed25519.GenerateKey(nil)
	signer = other
	invalid = append(invalid, seal(forged))
	for i, raw := range invalid {
		if restarted.accept(raw, true) == nil {
			t.Errorf("accepted invalid %d", i)
		}
	}
	if got := restarted.current.Load(); *got != a {
		t.Fatal("rejection changed active record")
	}
	disk, _ := os.ReadFile(d.path)
	if string(disk) != string(saved) {
		t.Fatal("rejection changed disk")
	}
}
