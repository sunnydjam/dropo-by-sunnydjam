package aicatalog

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVerifyProviderProbe(t *testing.T) {
	for _, tc := range []struct {
		name          string
		probe         Probe
		status, proto int
		body          string
		ok            bool
	}{
		{"OpenAI credential required", OpenAIModels, 401, 2, `{"error":{"type":"invalid_request_error","message":"Missing bearer authentication in header"}}`, true},
		{"OpenAI region restricted", OpenAIModels, 403, 2, `{"error":{"code":"unsupported_country_region_territory"}}`, false},
		{"proxy login", OpenAIModels, 401, 2, "<html>Login</html>", false},
		{"Gemini discovery", GeminiDiscovery, 200, 2, `{"name":"generativelanguage","id":"generativelanguage:v1beta"}`, true},
		{"Gemini restricted", GeminiDiscovery, 403, 2, `{"error":{"status":"PERMISSION_DENIED"}}`, false},
		{"Gemini other JSON", GeminiDiscovery, 200, 2, `{"name":"another","id":"another:v1beta"}`, false},
		{"Cursor HTTP2 negotiation", CursorHTTP2, 404, 2, "", true},
		{"Cursor proxy stripped HTTP2", CursorHTTP2, 404, 1, "", false},
		{"Cursor edge denied", CursorHTTP2, 403, 2, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{StatusCode: tc.status, ProtoMajor: tc.proto, Body: io.NopCloser(strings.NewReader(tc.body))}
			if err := tc.probe.Verify(resp); (err == nil) != tc.ok {
				t.Fatalf("Verify = %v, want success=%v", err, tc.ok)
			}
		})
	}
}
