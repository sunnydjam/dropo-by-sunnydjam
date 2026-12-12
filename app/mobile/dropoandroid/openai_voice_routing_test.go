package dropoandroid

import (
	"context"
	"dropocore/aicatalog"
	"encoding/json"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing-box/route/rule"
	M "github.com/sagernet/sing/common/metadata"
)

func TestVoiceRuleRequiresVerifiedMediaAndClientIdentity(t *testing.T) {
	fields := []struct {
		name  string
		value string
		owner *adapter.ConnectionOwner
	}{
		{"package_name", "com.android.chrome", &adapter.ConnectionOwner{AndroidPackageNames: []string{"com.android.chrome"}}},
		{"process_path_regex", `(?i)(^|[\\/])chrome\.exe$`, &adapter.ConnectionOwner{ProcessPath: `C:\Browser\Chrome.EXE`}},
	}
	for _, field := range fields {
		t.Run(field.name, func(t *testing.T) {
			var options option.Rule
			raw, err := json.Marshal(aicatalog.VoiceRule(field.name, []string{field.value}, "proxy"))
			if err != nil {
				t.Fatal(err)
			}
			if err := options.UnmarshalJSONContext(context.Background(), raw); err != nil {
				t.Fatal(err)
			}
			voice, err := rule.NewRule(context.Background(), log.NewNOPFactory().Logger(), options, true)
			if err != nil {
				t.Fatal(err)
			}
			for _, tc := range []struct {
				name, address, network, domain string
				owner                          *adapter.ConnectionOwner
				want                           bool
			}{
				{"voice", "102.37.57.54:3478", "udp", "", field.owner, true},
				{"unrelated domain at same IP", "102.37.57.54:3478", "udp", "ordinary.example", field.owner, false},
				{"unknown owner", "102.37.57.54:3478", "udp", "", nil, false},
				{"shared subnet", "102.37.57.53:3478", "udp", "", field.owner, false},
				{"other port", "102.37.57.54:443", "udp", "", field.owner, false},
				{"TCP", "102.37.57.54:3478", "tcp", "", field.owner, false},
			} {
				flow := adapter.InboundContext{Destination: M.ParseSocksaddr(tc.address), Domain: tc.domain, Network: tc.network, ProcessInfo: tc.owner}
				if got := voice.Match(&flow); got != tc.want {
					t.Errorf("%s: match = %v, want %v", tc.name, got, tc.want)
				}
			}
		})
	}
}
