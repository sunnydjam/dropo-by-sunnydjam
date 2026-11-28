package aicatalog

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	OpenAIModelsURL    = "https://api.openai.com/v1/models"
	ClaudeModelsURL    = "https://api.anthropic.com/v1/models"
	GeminiDiscoveryURL = "https://generativelanguage.googleapis.com/$discovery/rest?version=v1beta"
	CursorHTTP2URL     = "https://api3.cursor.sh/"
)

func ProbeForURL(target string) Probe {
	switch target {
	case OpenAIModelsURL:
		return OpenAIModels
	case ClaudeModelsURL:
		return ClaudeModels
	case GeminiDiscoveryURL:
		return GeminiDiscovery
	case CursorHTTP2URL:
		return CursorHTTP2
	}
	return 0
}

type Probe uint8

const (
	OpenAIModels Probe = iota + 1
	ClaudeModels
	GeminiDiscovery
	CursorHTTP2
)

func (p Probe) Prepare(req *http.Request) {
	if p == ClaudeModels {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
}

// Verify confirms a provider endpoint without credentials. It never treats an
// interactive login, a redirect or a geographic denial as proof of access.
func (p Probe) Verify(resp *http.Response) error {
	expected := http.StatusUnauthorized
	switch p {
	case GeminiDiscovery:
		expected = http.StatusOK
	case CursorHTTP2:
		expected = http.StatusNotFound
	}
	if resp.StatusCode == expected && p == CursorHTTP2 {
		if resp.ProtoMajor == 2 {
			return nil
		}
		return fmt.Errorf("Cursor endpoint did not negotiate HTTP/2")
	}
	if resp.StatusCode == expected {
		limit := int64(4 << 10)
		if p == GeminiDiscovery {
			limit = 1 << 20 // Google's public discovery document.
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
		if err == nil && int64(len(body)) <= limit && p.matchesResponse(body) {
			return nil
		}
	}
	return fmt.Errorf("unexpected API response (HTTP %d)", resp.StatusCode)
}

func (p Probe) matchesResponse(body []byte) bool {
	var document struct {
		ID, Name, Type string
		Error          struct{ Type, Message string }
	}
	if json.Unmarshal(body, &document) != nil {
		return false
	}
	switch p {
	case OpenAIModels:
		return document.Error.Type == "invalid_request_error" &&
			strings.HasPrefix(document.Error.Message, "Missing bearer")
	case ClaudeModels:
		return document.Type == "error" && document.Error.Type == "authentication_error"
	case GeminiDiscovery:
		return document.ID == "generativelanguage:v1beta" && document.Name == "generativelanguage"
	}
	return false
}
