package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"gateway/internal/config"
	"gateway/internal/models"
	"gateway/internal/provider"
)

const hello = `{"model":"claude","messages":[{"role":"user","content":"Hi"}]}`

func timeouts() config.Provider {
	return config.Provider{
		DialTimeout:             5 * time.Second,
		ResponseHeaderTimeout:   5 * time.Second,
		StreamInactivityTimeout: 5 * time.Second,
		RequestTimeout:          5 * time.Second,
	}
}

func ask(t *testing.T, cfg config.Provider, body string, handler http.HandlerFunc) (*provider.Answer, error) {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	cfg.URL, cfg.Key = upstream.URL, config.NewSecret("sk-ant-test")
	unknown := func(string) models.Metadata { return models.Metadata{} }
	anthropic := New(config.Anthropic{Provider: cfg, DefaultMaxTokens: 500}, unknown)
	return anthropic.Chat(context.Background(), []byte(body))
}

func reply(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}
}

func readBody(t *testing.T, answer *provider.Answer) string {
	t.Helper()
	body, err := io.ReadAll(answer.Body)
	if err := errors.Join(err, answer.Body.Close()); err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// checkJSON ignores spaces and the order of fields.
func checkJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var gotValue, wantValue any
	if err := json.Unmarshal([]byte(want), &wantValue); err != nil {
		t.Fatalf("wrong JSON in the test: %v", err)
	}
	if err := json.Unmarshal(got, &gotValue); err != nil || !reflect.DeepEqual(gotValue, wantValue) {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestSendsRequestAndReturnsAnswer(t *testing.T) {
	answer, err := ask(t, timeouts(), hello, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/messages" || r.Header.Get("X-Api-Key") != "sk-ant-test" || r.Header.Get("Anthropic-Version") != "2026-10-21" {
			t.Errorf("provider got %s with wrong headers", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		checkJSON(t, body, `{"model":"claude","max_tokens":500,"messages":[{"role":"user","content":[{"type":"text","text":"Hi"}]}]}`)
		io.WriteString(w, `{"id":"msg_1","model":"claude","content":[{"type":"text","text":"Hello"}],"stop_reason":"end_turn"}`)
	})
	if err != nil {
		t.Fatal(err)
	}
	if body := readBody(t, answer); answer.Status != http.StatusOK || !strings.Contains(body, `"content":"Hello"`) {
		t.Errorf("got %d %s", answer.Status, body)
	}
}

func TestTranslatesErrors(t *testing.T) {
	tests := map[string]struct {
		status     int
		body, want string
	}{
		"overloaded": {529, `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`,
			`{"error":{"message":"Overloaded","type":"overloaded_error","param":null,"code":null}}`},
		"with a code": {429, `{"error":{"type":"rate_limit_error","message":"Limit","details":{"error_code":"spend"}}}`,
			`{"error":{"message":"Limit","type":"rate_limit_error","param":null,"code":"spend"}}`},
		"not JSON": {502, `<html>`,
			`{"error":{"message":"provider returned an error","type":"api_error","param":null,"code":null}}`},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			answer, err := ask(t, timeouts(), hello, reply(test.status, test.body))
			if err != nil {
				t.Fatal(err)
			}
			if answer.Status != test.status || answer.RetryAfter != "7" {
				t.Errorf("got %+v", answer)
			}
			checkJSON(t, []byte(readBody(t, answer)), test.want)
		})
	}
}

func TestReportsRefusedKey(t *testing.T) {
	if _, err := ask(t, timeouts(), hello, reply(http.StatusUnauthorized, "")); !errors.Is(err, provider.ErrKeyRefused) {
		t.Errorf("got %v, want ErrKeyRefused", err)
	}
}

func TestStopsSilentStream(t *testing.T) {
	cfg := timeouts()
	cfg.StreamInactivityTimeout = 20 * time.Millisecond
	body := strings.Replace(hello, "{", `{"stream":true,`, 1)
	answer, err := ask(t, cfg, body, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, streamStart)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	if err != nil {
		t.Fatal(err)
	}
	defer answer.Body.Close()
	if _, err := io.ReadAll(answer.Body); !errors.Is(err, provider.ErrStreamInactive) {
		t.Errorf("got %v, want ErrStreamInactive", err)
	}
}

func checkTranslation(t *testing.T, metadata models.Metadata, request, want string) {
	t.Helper()
	chat, err := parseChatRequest([]byte(request))
	if err != nil {
		t.Fatal(err)
	}
	translated, err := toAnthropic(chat, metadata, 500)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(translated)
	if err != nil {
		t.Fatal(err)
	}
	checkJSON(t, got, want)
}

func TestToAnthropicTranslatesWholeConversation(t *testing.T) {
	checkTranslation(t, models.Metadata{}, `{
		"model": "claude", "max_completion_tokens": 50, "stop": "END", "stream": true,
		"temperature": 0.2, "seed": 1, "reasoning_effort": "high", "thinking": {"type": "adaptive", "display": "summarized"},
		"cache_control": {"type": "ephemeral"}, "parallel_tool_calls": false, "tool_choice": "auto",
		"messages": [
			{"role": "system", "content": [{"type": "text", "text": "Be short.", "cache_control": {"type": "ephemeral"}}]},
			{"role": "user", "content": [
				{"type": "text", "text": "Weather here?"},
				{"type": "image_url", "image_url": {"url": "data:image/png;base64,AAAA"}},
				{"type": "image_url", "image_url": {"url": "https://test/a.png"}}
			]},
			{"role": "assistant", "content": null, "tool_calls": [
				{"id": "a", "type": "function", "function": {"name": "weather", "arguments": "{\"city\":\"Oslo\"}"}},
				{"id": "b", "type": "function", "function": {"name": "time", "arguments": ""}}
			]},
			{"role": "tool", "tool_call_id": "a", "content": "rain"},
			{"role": "tool", "tool_call_id": "b", "content": ""},
			{"role": "developer", "content": "Use Celsius."},
			{"role": "user", "content": "So?"}
		],
		"tools": [
			{"type": "function", "function": {"name": "weather", "description": "Get it", "strict": true, "parameters": {"type": "object", "required": ["city"]}}},
			{"type": "function", "function": {"name": "time"}, "cache_control": {"type": "ephemeral", "ttl": "1h"}}
		],
		"response_format": {"type": "json_schema", "json_schema": {"name": "x", "schema": {"type": "object"}}}
	}`, `{
		"model": "claude", "max_tokens": 50, "stop_sequences": ["END"], "stream": true,
		"thinking": {"type": "adaptive", "display": "summarized"}, "cache_control": {"type": "ephemeral"},
		"system": [{"type": "text", "text": "Be short.", "cache_control": {"type": "ephemeral"}}],
		"messages": [
			{"role": "user", "content": [
				{"type": "text", "text": "Weather here?"},
				{"type": "image", "source": {"type": "base64", "media_type": "image/png", "data": "AAAA"}},
				{"type": "image", "source": {"type": "url", "url": "https://test/a.png"}}
			]},
			{"role": "assistant", "content": [
				{"type": "tool_use", "id": "a", "name": "weather", "input": {"city": "Oslo"}},
				{"type": "tool_use", "id": "b", "name": "time", "input": {}}
			]},
			{"role": "user", "content": [
				{"type": "tool_result", "tool_use_id": "a", "content": [{"type": "text", "text": "rain"}]},
				{"type": "tool_result", "tool_use_id": "b"},
				{"type": "text", "text": "So?"}
			]},
			{"role": "system", "content": [{"type": "text", "text": "Use Celsius."}]}
		],
		"tools": [
			{"name": "weather", "description": "Get it", "strict": true, "input_schema": {"type": "object", "required": ["city"]}},
			{"name": "time", "input_schema": {"type": "object"}, "cache_control": {"type": "ephemeral", "ttl": "1h"}}
		],
		"tool_choice": {"type": "auto", "disable_parallel_tool_use": true},
		"output_config": {"effort": "high", "format": {"type": "json_schema", "schema": {"type": "object"}}}
	}`)
}

func TestToAnthropicPlacesSystemMessages(t *testing.T) {
	text := func(text string) string { return `[{"type":"text","text":"` + text + `"}]` }
	tests := map[string]struct {
		allowed    models.SystemMessagePlacement
		chat, want string
	}{
		"stays after the user": {models.SystemAnywhere,
			`{"role":"user","content":"a"},{"role":"system","content":"b"},{"role":"assistant","content":"c"},{"role":"user","content":"d"}`,
			`"messages":[{"role":"user","content":` + text("a") + `},{"role":"system","content":` + text("b") + `},
				{"role":"assistant","content":` + text("c") + `},{"role":"user","content":` + text("d") + `}]`},
		"no user before it": {"",
			`{"role":"user","content":"a"},{"role":"assistant","content":"b"},{"role":"system","content":"c"}`,
			`"messages":[{"role":"user","content":` + text("a") + `},{"role":"assistant","content":` + text("b") + `},{"role":"user","content":` + text("c") + `}]`},
		"old model": {models.SystemOnlyAtStart,
			`{"role":"user","content":"a"},{"role":"system","content":"b"}`,
			`"system":` + text("b") + `,"messages":[{"role":"user","content":` + text("a") + `}]`},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			checkTranslation(t, models.Metadata{SystemMessagePlacement: test.allowed},
				`{"model":"claude","messages":[`+test.chat+`]}`, `{"model":"claude","max_tokens":500,`+test.want+`}`)
		})
	}
}

func TestTranslateEffort(t *testing.T) {
	noEffort := models.Metadata{SupportedEfforts: []string{}}
	tests := []struct {
		effort string
		model  models.Metadata
		want   string
	}{
		{"", models.Metadata{}, ""},
		{"none", models.Metadata{}, "low"},
		{"minimal", models.Metadata{}, "low"},
		{"high", models.Metadata{}, "high"},
		{"none", noEffort, ""},
	}
	for _, test := range tests {
		if got := translateEffort(test.effort, test.model); got != test.want {
			t.Errorf("%q with %+v: got %q, want %q", test.effort, test.model, got, test.want)
		}
	}
}

// Text and calls between the thinking, and empty thinking, are what the OpenAI
// format can't hold.
const thinkingContent = `[
	{"type":"thinking","thinking":"","signature":"s1"},
	{"type":"text","text":"Let me look <here>."},
	{"type":"tool_use","id":"a","name":"weather","input":{"city":"Oslo"}},
	{"type":"redacted_thinking","data":"secret"},
	{"type":"thinking","thinking":"Now the time.","signature":"s2"},
	{"type":"tool_use","id":"b","name":"time","input":{}}
]`

const thinkingCalls = `[
	{"id":"a","type":"function","function":{"name":"weather","arguments":"{\"city\":\"Oslo\"}"}},
	{"id":"b","type":"function","function":{"name":"time","arguments":"{}"}}
]`

// checkGoesBack sends an answer back the way an agent does, and checks that
// Claude gets exactly what it wrote.
func checkGoesBack(t *testing.T, message string) {
	t.Helper()
	checkTranslation(t, models.Metadata{}, `{"model":"claude","messages":[{"role":"user","content":"Hi"},`+message+`,
			{"role":"tool","tool_call_id":"a","content":"rain"},{"role":"tool","tool_call_id":"b","content":"noon"}]}`,
		`{"model":"claude","max_tokens":500,"messages":[
			{"role":"user","content":[{"type":"text","text":"Hi"}]},
			{"role":"assistant","content":`+thinkingContent+`},
			{"role":"user","content":[
				{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"rain"}]},
				{"type":"tool_result","tool_use_id":"b","content":[{"type":"text","text":"noon"}]}]}]}`)
}

func TestThinkingGoesBackUnchanged(t *testing.T) {
	completion, err := fromAnthropic([]byte(`{"content":` + thinkingContent + `,"stop_reason":"tool_use"}`))
	if err != nil {
		t.Fatal(err)
	}
	message, err := json.Marshal(completion.Choices[0].Message)
	if err != nil {
		t.Fatal(err)
	}
	checkJSON(t, message, `{"role":"assistant","content":"Let me look <here>.","reasoning_content":"Now the time.",
		"tool_calls":`+thinkingCalls+`,"anthropic_content":`+thinkingContent+`}`)
	checkGoesBack(t, string(message))
}

func TestStreamedThinkingGoesBackUnchanged(t *testing.T) {
	events := `data: {"type":"message_start","message":{"id":"msg_1","model":"claude"}}
data: {"type":"content_block_start","content_block":{"type":"thinking","thinking":"","signature":""}}
data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":""}}
data: {"type":"content_block_delta","delta":{"type":"signature_delta","signature":"s1"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"text","text":""}}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"Let me "}}
data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"look <here>."}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"tool_use","id":"a","name":"weather","input":{}}}
data: {"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}
data: {"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"\"Oslo\"}"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"redacted_thinking","data":"secret"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"thinking","thinking":"","signature":""}}
data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"Now "}}
data: {"type":"content_block_delta","delta":{"type":"thinking_delta","thinking":"the time."}}
data: {"type":"content_block_delta","delta":{"type":"signature_delta","signature":"s2"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"tool_use","id":"b","name":"time","input":{}}}
data: {"type":"content_block_stop"}
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}
data: {"type":"message_stop"}
`
	got, err := io.ReadAll(openStream(events, false))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Count(got, []byte(": keep-alive\n\n")) != 1 {
		t.Errorf("want one keep-alive for the empty thinking, got:\n%s", got)
	}

	var reasoning, original string
	for line := range strings.Lines(string(got)) {
		var chunk struct {
			Choices []struct {
				Delta struct {
					Reasoning string          `json:"reasoning_content"`
					Original  json.RawMessage `json:"anthropic_content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		data, found := strings.CutPrefix(line, "data: {")
		if !found {
			continue
		}
		if err := json.Unmarshal([]byte("{"+data), &chunk); err != nil {
			t.Fatal(err)
		}
		reasoning += chunk.Choices[0].Delta.Reasoning
		original += string(chunk.Choices[0].Delta.Original)
	}
	if reasoning != "Now the time." {
		t.Errorf("got reasoning %q", reasoning)
	}
	checkGoesBack(t, `{"role":"assistant","content":"Let me look <here>.","tool_calls":`+thinkingCalls+`,"anthropic_content":`+original+`}`)
}

func TestOriginalContent(t *testing.T) {
	const text, call = `{"type":"text","text":"Hi"}`, `{"type":"tool_use","id":"a"}`
	tests := map[string]struct {
		content, stop string
		kept          bool
	}{
		"text and call":        {text + "," + call, "tool_use", false},
		"nothing":              {``, "refusal", false},
		"two texts":            {text + "," + text, "end_turn", true},
		"text after call":      {call + "," + text, "tool_use", true},
		"new block":            {`{"type":"new"}`, "end_turn", true},
		"thinking, cut call":   {`{"type":"thinking"},` + call, "max_tokens", false},
		"thinking, whole text": {`{"type":"thinking"},` + text, "end_turn", true},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			var content []json.RawMessage
			if err := json.Unmarshal([]byte("["+test.content+"]"), &content); err != nil {
				t.Fatal(err)
			}
			if got, err := originalContent(content, test.stop); err != nil || (got != nil) != test.kept {
				t.Errorf("got %s and error %v", got, err)
			}
		})
	}
}

func TestStreamedCallCutInTheMiddle(t *testing.T) {
	events := streamStart + `data: {"type":"content_block_start","content_block":{"type":"tool_use","id":"a","name":"weather","input":{}}}
data: {"type":"content_block_delta","delta":{"type":"input_json_delta","partial_json":"{\"ci"}}
data: {"type":"content_block_stop"}
data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}
data: {"type":"message_stop"}
`
	got, err := io.ReadAll(openStream(events, false))
	if err != nil || !bytes.Contains(got, []byte(`"finish_reason":"length"`)) {
		t.Errorf("got %s and error %v", got, err)
	}
}

func TestParseToolChoice(t *testing.T) {
	tests := map[string]anthropicToolChoice{
		``:           {Type: "auto"},
		`"none"`:     {Type: "none"},
		`"required"`: {Type: "any"},
		`{"type":"function","function":{"name":"weather"}}`: {Type: "tool", Name: "weather"},
	}
	for choice, want := range tests {
		if got, err := parseToolChoice(json.RawMessage(choice)); err != nil || *got != want {
			t.Errorf("%s: got %+v and error %v", choice, got, err)
		}
	}
}

func TestRefusesWhatItCannotTranslate(t *testing.T) {
	tests := map[string]struct{ fields, problem string }{
		"no messages":     {`"messages":[]`, "at least one"},
		"wrong type":      {`"messages":"hi"`, "messages"},
		"several answers": {`"n":2`, "n must be 1"},
		"old functions":   {`"functions":[]`, "use tools"},
		"unknown role":    {`"messages":[{"role":"robot","content":"hi"}]`, "robot"},
		"audio":           {`"messages":[{"role":"user","content":[{"type":"input_audio"}]}]`, "input_audio"},
		"broken image":    {`"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:x"}}]}]`, "inline image"},
		"broken call":     {`"messages":[{"role":"assistant","tool_calls":[{"id":"a","function":{"arguments":"{"}}]}]`, "not a JSON object"},
		"unknown tool":    {`"tools":[{"type":"custom"}]`, "custom"},
		"any JSON":        {`"response_format":{"type":"json_object"}`, "json_schema"},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			body := `{"model":"claude","messages":[{"role":"user","content":"Hi"}],` + test.fields + `}`
			answer, err := ask(t, timeouts(), body, func(http.ResponseWriter, *http.Request) {
				t.Error("provider was called")
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := readBody(t, answer); answer.Status != http.StatusBadRequest || !strings.Contains(got, test.problem) {
				t.Errorf("got %d %s", answer.Status, got)
			}
		})
	}
}

func TestFromAnthropic(t *testing.T) {
	const tool = `{"type":"tool_use","id":"a","name":"weather","input":{"city":"Oslo"}}`
	const call = `[{"id":"a","type":"function","function":{"name":"weather","arguments":"{\"city\":\"Oslo\"}"}}]`
	tests := map[string]struct{ content, stop, message, finish string }{
		"text":       {`{"type":"text","text":"Hi"}`, "end_turn", `{"role":"assistant","content":"Hi"}`, "stop"},
		"tool":       {tool, "tool_use", `{"role":"assistant","content":null,"tool_calls":` + call + `}`, "tool_calls"},
		"cut tool":   {tool, "max_tokens", `{"role":"assistant","content":""}`, "length"},
		"bad schema": {tool, "schema_enforcement_failed", `{"role":"assistant","content":""}`, "length"},
		"refusal":    {``, "refusal", `{"role":"assistant","content":""}`, "content_filter"},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			completion, err := fromAnthropic([]byte(`{"id":"msg_1","model":"claude","content":[` + test.content + `],"stop_reason":"` + test.stop + `",
				"usage":{"input_tokens":1,"cache_creation_input_tokens":2,"cache_read_input_tokens":3,"output_tokens":4}}`))
			if err != nil {
				t.Fatal(err)
			}
			completion.Created = 9
			got, err := json.Marshal(completion)
			if err != nil {
				t.Fatal(err)
			}
			checkJSON(t, got, `{"id":"msg_1","object":"chat.completion","created":9,"model":"claude",
				"choices":[{"index":0,"message":`+test.message+`,"finish_reason":"`+test.finish+`"}],
				"usage":{"prompt_tokens":6,"completion_tokens":4,"total_tokens":10,"prompt_tokens_details":{"cached_tokens":3}}}`)
		})
	}
}

const streamStart = `event: message_start
data: {"type":"message_start","message":{"id":"msg_1","model":"claude","usage":{"input_tokens":5,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: ping
data: {"type":"ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hi"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

`

const streamEnd = `event: content_block_start
data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"a","name":"weather","input":{}}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":""}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":"}}

event: content_block_delta
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"1}"}}

event: content_block_stop
data: {"type":"content_block_stop","index":1}

event: content_block_start
data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"b","name":"time","input":{}}}

event: content_block_stop
data: {"type":"content_block_stop","index":2}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":7}}

event: message_stop
data: {"type":"message_stop"}

`

func openStream(events string, includeUsage bool) *anthropicStream {
	// One byte at a time, because the network can split an event anywhere.
	body := iotest.OneByteReader(strings.NewReader(events))
	stream := newAnthropicStream(io.NopCloser(body), includeUsage)
	stream.created = 9
	return stream
}

func TestStream(t *testing.T) {
	got, err := io.ReadAll(openStream(streamStart+streamEnd, true))
	if err != nil {
		t.Fatal(err)
	}
	chunk := func(choice string) string {
		return `{"id":"msg_1","object":"chat.completion.chunk","created":9,"model":"claude","choices":[` + choice + `]`
	}
	piece := func(delta string) string {
		return chunk(`{"index":0,"delta":`+delta+`,"finish_reason":null}`) + `}`
	}
	want := []string{
		piece(`{"role":"assistant","content":""}`),
		": keep-alive",
		piece(`{"content":"Hi"}`),
		piece(`{"tool_calls":[{"index":0,"id":"a","type":"function","function":{"name":"weather","arguments":""}}]}`),
		piece(`{"tool_calls":[{"index":0,"function":{"arguments":"{\"city\":"}}]}`),
		piece(`{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]}`),
		piece(`{"tool_calls":[{"index":1,"id":"b","type":"function","function":{"name":"time","arguments":""}}]}`),
		piece(`{"tool_calls":[{"index":1,"function":{"arguments":"{}"}}]}`),
		chunk(`{"index":0,"delta":{},"finish_reason":"tool_calls"}`) + `}`,
		chunk(``) + `,"usage":{"prompt_tokens":5,"completion_tokens":7,"total_tokens":12,"prompt_tokens_details":{"cached_tokens":0}}}`,
	}

	lines := bytes.Split(bytes.TrimSpace(got), []byte("\n\n"))
	if len(lines) != len(want)+1 || string(lines[len(lines)-1]) != "data: [DONE]" {
		t.Fatalf("got %d events:\n%s", len(lines), got)
	}
	for i := range want {
		if string(lines[i]) == want[i] {
			continue
		}
		checkJSON(t, bytes.TrimPrefix(lines[i], []byte("data: ")), want[i])
	}
}

func TestStreamLeavesOutUsage(t *testing.T) {
	got, err := io.ReadAll(openStream(streamStart+streamEnd, false))
	if err != nil || bytes.Contains(got, []byte("usage")) {
		t.Errorf("got %s and error %v", got, err)
	}
}

func TestStreamReportsIncompleteAnswer(t *testing.T) {
	tests := map[string]struct{ events, problem string }{
		"connection ended": {streamStart, io.ErrUnexpectedEOF.Error()},
		"error event":      {streamStart + `data: {"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}` + "\n\n", "overloaded_error"},
		"unknown block":    {streamStart + `data: {"type":"content_block_delta"}` + "\n\n", "unknown block"},
		"unknown end":      {streamStart + `data: {"type":"content_block_stop"}` + "\n\n", "unknown block"},
		"not JSON":         {streamStart + "data: {\n\n", "read Anthropic event"},
	}
	for title, test := range tests {
		t.Run(title, func(t *testing.T) {
			got, err := io.ReadAll(openStream(test.events, false))
			if err == nil || !strings.Contains(err.Error(), test.problem) {
				t.Errorf("got error %v", err)
			}
			if !bytes.Contains(got, []byte("Hi")) || bytes.Contains(got, []byte("[DONE]")) {
				t.Errorf("got %s", got)
			}
		})
	}
}
