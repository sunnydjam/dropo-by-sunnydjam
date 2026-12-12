package dnsmemory

import (
	"crypto/ed25519"
	"encoding/json"
	"testing"
	"time"
)

func TestEmbeddedBounds(t *testing.T) {
	c := Builtin()
	for host, want := range map[string]int{"gateway.discord.gg": 300, "kws2.web.telegram.org": 60, "a.googlevideo.com": 30, "api.anthropic.com": 60, "discord.com.example.org": 0, "example.org": 0, "openai.com.evil": 0} {
		r, _ := c.Match(host)
		if r.Stale != want {
			t.Fatal(host, r)
		}
	}
}
func TestSignedPolicy(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	now := time.Now().Unix()
	c := Builtin()
	c.Revision++
	c.Issued = now
	c.Expires = now + 3600
	c.Records = []Record{{Host: "discord.com", Region: "fi", IPs: []string{"162.159.128.233"}, Until: now + 40}}
	sign := func() []byte {
		b, _ := json.Marshal(c)
		r, _ := json.Marshal(map[string][]byte{"Payload": b, "Signature": ed25519.Sign(priv, b)})
		return r
	}
	raw := sign()
	if _, err := verify(raw, pub, now); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(raw); err == nil {
		t.Fatal("wrong signing key")
	}
	for _, ip := range []string{"127.0.0.1", "::1", "fe80::1", "100.70.1.1", "198.18.0.1", "::ffff:192.168.1.8", "2001:db8::1", "0.0.0.0", "localhost"} {
		c.Records[0].IPs = []string{ip}
		if _, err := verify(sign(), pub, now); err == nil {
			t.Error("nonpublic snapshot", ip)
		}
	}
	c.Records = nil
	c.Rules[0].Domains = []string{"bank.invalid"}
	if _, err := verify(sign(), pub, now); err == nil {
		t.Fatal("arbitrary domain accepted")
	}
	c.Rules[0].Domains = []string{"googlevideo.com"}
	if _, err := verify(sign(), pub, now); err == nil {
		t.Fatal("TTL escalation")
	}
	if _, err := verify(raw, pub, now-120); err == nil {
		t.Fatal("future policy")
	}
	if _, err := verify(append(raw, raw...), pub, now); err == nil {
		t.Fatal("appended bytes")
	}
}
func TestAtomicReplacement(t *testing.T) {
	d := t.TempDir()
	for _, b := range []string{"first", "second"} {
		if Save(d, File, []byte(b)) != nil || string(Read(d, File)) != b {
			t.Fatal("file replacement")
		}
	}
	if Save(d, File, make([]byte, Limit+1)) == nil || string(Read(d, File)) != "second" {
		t.Fatal("overlimit replaced file")
	}
}
