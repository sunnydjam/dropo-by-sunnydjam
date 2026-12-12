// Package dnsmemory contains only data and signature checks. No route or
// resolver can be supplied by a catalog update.
package dnsmemory

import (
	"bytes"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const Key = "ew9CeOPwsX4ltFopEIX2Qomj2uVshUAkaAv1ia+ozE4="
const File = "dropo-dns-v1.json"
const Status = "dropo-dns-status.json"
const Limit = 65536

//go:embed catalog.json
var baseline []byte

type Rule struct {
	Service  string
	Stale    int
	Prefetch bool
	Domains  []string
}
type Record struct {
	Region, Host string
	IPs          []string
	Until        int64
}
type Catalog struct {
	Purpose         string
	Revision        int64
	Issued, Expires int64
	Rules           []Rule
	Records         []Record
	index           map[string]Rule
}

func (c *Catalog) Match(host string) (Rule, bool) {
	for host != "" {
		if rule, ok := c.index[host]; ok {
			return rule, true
		}
		_, host, _ = strings.Cut(host, ".")
	}
	return Rule{}, false
}
func (c *Catalog) Index() bool {
	c.index = make(map[string]Rule)
	for _, rule := range c.Rules {
		if rule.Service == "" || len(rule.Service) > 40 || rule.Stale < 0 || rule.Stale > 300 || len(rule.Domains) == 0 {
			return false
		}
		for _, d := range rule.Domains {
			if _, ok := c.index[d]; ok || len(c.index) >= 512 || !strings.Contains(d, ".") || len(d) > 253 || strings.HasSuffix(d, ".") {
				return false
			}
			for _, label := range strings.Split(d, ".") {
				if len(label) == 0 || len(label) > 63 || strings.Trim(label, "-") != label || strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
					return false
				}
			}
			c.index[d] = rule
		}
	}
	return len(c.index) > 0
}
func Builtin() *Catalog {
	var c Catalog
	if json.Unmarshal(baseline, &c) != nil || !c.Index() {
		panic("invalid bundled DNS policy")
	}
	return &c
}
func Public(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is4In6() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && ip.As16()[0]>>5 != 1 {
		return false
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var blocked = func() []netip.Prefix {
	var result []netip.Prefix
	for _, p := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20"} {
		result = append(result, netip.MustParsePrefix(p))
	}
	return result
}()

func strict(raw []byte, v any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}
func Verify(raw []byte) (*Catalog, error) {
	pub, _ := base64.StdEncoding.DecodeString(Key)
	return verify(raw, pub, time.Now().Unix())
}
func verify(raw []byte, key ed25519.PublicKey, now int64) (*Catalog, error) {
	var env struct{ Payload, Signature []byte }
	var c Catalog
	bad := errors.New("invalid DNS catalog")
	if len(raw) > Limit || !strict(raw, &env) || !ed25519.Verify(key, env.Payload, env.Signature) || !strict(env.Payload, &c) ||
		c.Purpose != "dropo-dns-v1" || c.Revision < 1 || c.Issued < 1 || c.Issued > now+60 || c.Expires <= c.Issued || c.Expires-c.Issued > 90*86400 || len(c.Records) > 64 || !c.Index() {
		return nil, bad
	}
	// Operator updates cannot expand stale eligibility to unrelated sites.
	base := Builtin()
	for domain, r := range c.index {
		bound, ok := base.Match(domain)
		if !ok || r.Stale > bound.Stale {
			return nil, bad
		}
	}
	for _, v := range c.Records {
		r, ok := c.Match(v.Host)
		if !ok || v.Host != strings.ToLower(v.Host) || strings.Trim(v.Host, "abcdefghijklmnopqrstuvwxyz0123456789.-") != "" ||
			(v.Region != "fr" && v.Region != "fi") || v.Until <= c.Issued || v.Until > c.Issued+int64(r.Stale) || v.Until > c.Expires || len(v.IPs) == 0 || len(v.IPs) > 16 {
			return nil, bad
		}
		for _, s := range v.IPs {
			if ip, e := netip.ParseAddr(s); e != nil || !Public(ip) {
				return nil, bad
			}
		}
	}
	return &c, nil
}
func Read(dir, name string) []byte {
	if dir == "" {
		return nil
	}
	f, e := os.Open(filepath.Join(dir, name))
	if e != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, Limit+1))
	if err != nil || len(b) > Limit {
		return nil
	}
	return b
}
func Save(dir, name string, b []byte) error {
	if dir == "" || len(b) > Limit {
		return errors.New("invalid DNS storage")
	}
	f, e := os.CreateTemp(dir, ".dns-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	if e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
