package connectors

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/mydisha/keirouter/backend/internal/core"
	"github.com/mydisha/keirouter/backend/internal/transform"
	"github.com/stretchr/testify/require"
)

func TestKiroCodexCatalogDefault(t *testing.T) {
	const catalog = `{"models":[{"modelId":"gpt-5.6-sol"},{"modelId":"declared","additionalModelRequestFieldsSchema":{"properties":{"reasoning":{"properties":{"effort":{"enum":["low","high"]}}}}}}]}`
	for _, tt := range []struct {
		name, model, effort, listing, notice string
		listStatus, generationStatus         int
		wantErr                              bool
	}{
		{"listed without schema", "gpt-5.6-sol", "high", catalog, "listed without", 200, 200, false},
		{"absent from catalog", "claude-opus-5.5", "none", catalog, "not listed", 200, 200, false},
		{"declared effort forwarded", "declared", "high", catalog, "", 200, 200, false},
		{"invalid declared level", "declared", "none", catalog, "", 200, 0, true},
		{"catalog denied", "gpt-5.6-sol", "high", `{}`, "", 403, 0, true},
		{"invalid catalog envelope", "gpt-5.6-sol", "high", `{}`, "", 200, 0, true},
		{"invalid schema", "gpt-5.6-sol", "high", `{"models":[{"modelId":"gpt-5.6-sol","additionalModelRequestFieldsSchema":"broken"}]}`, "", 200, 0, true},
		{"generation denied", "claude-opus-5.5", "none", catalog, "not listed", 200, 403, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			req, err := (transform.OpenAIResponsesCodec{}).ParseRequest([]byte(`{"model":"` + tt.model + `","input":"hello","reasoning":{"effort":"` + tt.effort + `"}}`))
			require.NoError(t, err)
			var notices []string
			req.Metadata = core.RequestMetadata{SourceDialect: core.DialectOpenAIResponses, ClientKind: "codex",
				TraceStep: func(message, detail string) { notices = append(notices, message+" "+detail) }}
			listed, sent := 0, 0
			previous := sharedClient
			t.Cleanup(func() { sharedClient = previous })
			const profile = "arn:aws:codewhisperer:us-east-1:123456789012:profile/test"
			sharedClient = &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				resp := &http.Response{Header: make(http.Header)}
				require.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
				if r.Method == http.MethodGet {
					listed++
					require.Equal(t, "management.us-east-1.kiro.dev", r.URL.Host)
					require.Equal(t, profile, r.URL.Query().Get("profileArn"))
					resp.StatusCode, resp.Body = tt.listStatus, io.NopCloser(strings.NewReader(tt.listing))
					return resp, nil
				}
				sent++
				require.Equal(t, http.MethodPost, r.Method)
				require.Equal(t, "generation.invalid", r.URL.Host)
				raw, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				var body map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(raw, &body))
				require.JSONEq(t, `"`+profile+`"`, string(body["profileArn"]))
				require.Contains(t, string(body["conversationState"]), `"modelId":"`+tt.model+`"`)
				require.NotContains(t, string(raw), "max_thinking_length")
				if tt.notice != "" {
					require.NotContains(t, body, "additionalModelRequestFields")
				} else {
					require.JSONEq(t, `{"reasoning":{"effort":"high"}}`, string(body["additionalModelRequestFields"]))
				}
				resp.StatusCode = tt.generationStatus
				if resp.StatusCode == http.StatusOK {
					frames := append(encodeEventStreamFrame("assistantResponseEvent", []byte(`{"content":"Local test reply."}`)), encodeEventStreamFrame("messageStopEvent", []byte(`{}`))...)
					resp.Body = io.NopCloser(bytes.NewReader(frames))
				} else {
					resp.Body = io.NopCloser(strings.NewReader(`{"message":"access denied"}`))
				}
				return resp, nil
			})}
			reply, err := NewKiro("kiro", "https://generation.invalid").Chat(context.Background(), req, core.Credentials{
				AccessToken: "fixture", Extra: map[string]string{"kiro_auth_method": "external_idp", "kiro_profile_arn": profile},
			})
			if tt.wantErr {
				require.Error(t, err)
				if tt.generationStatus == http.StatusForbidden {
					require.Equal(t, http.StatusForbidden, core.AsProviderError(err).StatusCode)
				}
			} else {
				require.NoError(t, err)
				require.Equal(t, "Local test reply.", reply.Message.TextContent())
			}
			require.Equal(t, 1, listed)
			if tt.generationStatus == 0 {
				require.Zero(t, sent)
			} else {
				require.Equal(t, 1, sent)
			}
			if tt.notice == "" {
				require.Empty(t, notices)
			} else {
				require.Len(t, notices, 1)
				require.Contains(t, notices[0], tt.notice)
			}
		})
	}
}

func TestKiroNativeEffortWire(t *testing.T) {
	const catalog = `{"models":[
	{"modelId":"claude","additionalModelRequestFieldsSchema":{"properties":{"thinking":{"properties":{"type":{"enum":["adaptive","disabled"]}}},"output_config":{"properties":{"effort":{"enum":["low","xhigh","max"]}}}}}},
	{"modelId":"gpt","additionalModelRequestFieldsSchema":{"properties":{"reasoning":{"properties":{"effort":{"enum":["none","high","max"]}}}}}},
	{"modelId":"legacy"}]}`
	for _, tt := range []struct {
		name, model, input, fields string
		reject, responses          bool
	}{
		{"cc xhigh", "claude", `,"thinking":{"type":"adaptive"},"output_config":{"effort":"xhigh"}`, `{"thinking":{"type":"adaptive"},"output_config":{"effort":"xhigh"}}`, false, false},
		{"cc max", "claude", `,"thinking":{"type":"adaptive"},"output_config":{"effort":"max"}`, `{"thinking":{"type":"adaptive"},"output_config":{"effort":"max"}}`, false, false},
		{"cc gpt", "gpt", `,"thinking":{"type":"adaptive"},"output_config":{"effort":"high"}`, `{"reasoning":{"effort":"high"}}`, false, false},
		{"codex none", "gpt", `,"reasoning":{"effort":"none"}`, `{"reasoning":{"effort":"none"}}`, false, true},
		{"omitted", "legacy", `,"thinking":{"type":"adaptive"}`, "", false, false},
		{"disabled", "claude", `,"thinking":{"type":"disabled"},"output_config":{"effort":"xhigh"}`, "", false, false},
		{"title", "claude", `,"output_config":{"effort":"xhigh"}`, "", false, false},
		{"unlisted level", "gpt", `,"reasoning":{"effort":"xhigh"}`, "", true, true},
		{"missing schema", "legacy", `,"reasoning":{"effort":"high"}`, "", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var req *core.ChatRequest
			var err error
			if tt.responses {
				req, err = (transform.OpenAIResponsesCodec{}).ParseRequest([]byte(`{"model":"` + tt.model + `","input":"hi"` + tt.input + `}`))
			} else {
				req, err = (transform.AnthropicCodec{}).ParseRequest([]byte(`{"model":"` + tt.model + `","messages":[{"role":"user","content":"hi"}]` + tt.input + `}`))
			}
			require.NoError(t, err)
			old := sharedClient
			t.Cleanup(func() { sharedClient = old })
			var generated, listed int
			sharedClient = &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
				if r.Method == "GET" {
					listed++
					require.Equal(t, "management.us-east-1.kiro.dev", r.URL.Host)
					require.Equal(t, "/List-Available-Models", r.URL.Path)
					require.Equal(t, "EXTERNAL_IDP", r.Header.Get("TokenType"))
					return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(catalog))}, nil
				}
				generated++
				raw, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				var body map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(raw, &body))
				if tt.fields == "" {
					require.NotContains(t, body, "additionalModelRequestFields")
				} else {
					require.JSONEq(t, tt.fields, string(body["additionalModelRequestFields"]))
				}
				require.NotContains(t, string(raw), "max_thinking_length")
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(""))}, nil
			})}
			c := NewKiro("kiro", "")
			stream, err := c.Stream(context.Background(), req, core.Credentials{AccessToken: "test", Extra: map[string]string{"kiro_auth_method": "external_idp"}}, core.StreamConfig{})
			if tt.reject {
				require.Error(t, err)
				require.Equal(t, core.ErrBadRequest, core.AsProviderError(err).Kind)
				require.Zero(t, generated)
				return
			}
			require.NoError(t, err)
			for range stream {
			}
			require.Equal(t, 1, generated)
			if tt.name == "omitted" {
				require.Zero(t, listed)
			}
		})
	}
}
