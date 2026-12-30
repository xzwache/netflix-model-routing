package anthropic

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type anthropicRequest struct {
	Model         string               `json:"model"`
	MaxTokens     int64                `json:"max_tokens"`
	System        []anthropicBlock     `json:"system,omitempty"`
	Messages      []anthropicMessage   `json:"messages"`
	StopSequences []string             `json:"stop_sequences,omitempty"`
	Stream        bool                 `json:"stream,omitempty"`
	Tools         []anthropicTool      `json:"tools,omitempty"`
	ToolChoice    *anthropicToolChoice `json:"tool_choice,omitempty"`
	OutputConfig  outputConfig         `json:"output_config,omitzero"`
	Thinking      json.RawMessage      `json:"thinking,omitempty"`
	CacheControl  json.RawMessage      `json:"cache_control,omitempty"`
}

type anthropicMessage struct {
	Role    string           `json:"role"`
	Content []anthropicBlock `json:"content"`
}

// anthropicBlock is a text, image, tool_use or tool_result, depending on Type.
type anthropicBlock struct {
	Type      string           `json:"type"`
	Text      string           `json:"text,omitempty"`
	Source    *imageSource     `json:"source,omitempty"`
	ID        string           `json:"id,omitempty"`
	Name      string           `json:"name,omitempty"`
	Input     json.RawMessage  `json:"input,omitempty"`
	ToolUseID string           `json:"tool_use_id,omitempty"`
	Content   []anthropicBlock `json:"content,omitempty"`

	CacheControl json.RawMessage `json:"cache_control,omitempty"`

	original json.RawMessage // Sent instead of the fields above.
}

func (block anthropicBlock) MarshalJSON() ([]byte, error) {
	if block.original != nil {
		return block.original, nil
	}
	type fields anthropicBlock // Without this method, or it would call itself forever.
	return json.Marshal(fields(block))
}

type imageSource struct {
	Type      string `json:"type"`
	URL       string `json:"url,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
	Strict      bool            `json:"strict,omitempty"`

	CacheControl json.RawMessage `json:"cache_control,omitempty"`
}

type anthropicToolChoice struct {
	Type            string `json:"type"`
	Name            string `json:"name,omitempty"`
	DisableParallel bool   `json:"disable_parallel_tool_use,omitempty"`
}

type outputConfig struct {
	Effort string        `json:"effort,omitempty"`
	Format *outputFormat `json:"format,omitempty"`
}

type outputFormat struct {
	Type   string          `json:"type"`
	Schema json.RawMessage `json:"schema"`
}

// toAnthropic returns errors that are safe to show to the agent.
//
// Fields without an Anthropic equivalent are left out, such as seed. So are
// temperature and top_p, because Anthropic refuses every request that has them.
func toAnthropic(chat chatRequest, defaultMaxTokens int64) (anthropicRequest, error) {
	if chat.N != nil && *chat.N != 1 {
		return anthropicRequest{}, errors.New("n must be 1 for this model")
	}
	if len(chat.Functions) > 0 {
		return anthropicRequest{}, errors.New("functions are not supported, use tools")
	}

	system, messages, err := translateMessages(chat.Messages, !slices.Contains(systemOnlyAtStart, chat.Model))
	if err != nil {
		return anthropicRequest{}, err
	}
	tools, err := translateTools(chat.Tools)
	if err != nil {
		return anthropicRequest{}, err
	}
	choice, err := translateToolChoice(chat)
	if err != nil {
		return anthropicRequest{}, err
	}
	format, err := translateResponseFormat(chat.ResponseFormat)
	if err != nil {
		return anthropicRequest{}, err
	}

	outputConf := outputConfig{Effort: translateEffort(chat.ReasoningEffort), Format: format}
	return anthropicRequest{
		Model:         chat.Model,
		MaxTokens:     cmp.Or(chat.MaxCompletionTokens, chat.MaxTokens, defaultMaxTokens),
		System:        system,
		Messages:      messages,
		StopSequences: chat.Stop,
		Stream:        chat.Stream,
		Tools:         tools,
		ToolChoice:    choice,
		OutputConfig:  outputConf,
		Thinking:      chat.Thinking,
		CacheControl:  chat.CacheControl,
	}, nil
}

// systemOnlyAtStart are the models that refuse system messages later in the
// conversation. New models accept them, so this list doesn't grow.
var systemOnlyAtStart = []string{
	"claude-sonnet-5",
	"claude-opus-4-7",
	"claude-opus-4-6",
	"claude-sonnet-4-6",
	"claude-opus-4-5", "claude-opus-4-5-20251101",
	"claude-haiku-4-5", "claude-haiku-4-5-20251001",
}

// translateMessages also returns the system prompt, which Anthropic keeps apart.
//
// A system message from the middle of the conversation stays there. Moving it
// to the system prompt would change what Claude saw before its earlier thinking,
// and Anthropic refuses that.
func translateMessages(chat []chatMessage, systemAnywhere bool) (system []anthropicBlock, messages []anthropicMessage, err error) {
	var late []anthropicBlock // System messages that wait for the end of the user's turn.
	for i, message := range chat {
		blocks, err := translateContent(message.Content)
		if err != nil {
			return nil, nil, fmt.Errorf("messages[%d]: %w", i, err)
		}

		switch message.Role {
		case "system", "developer":
			if systemAnywhere && len(messages) > 0 {
				late = append(late, blocks...)
			} else {
				system = append(system, blocks...)
			}
		case "user":
			messages = appendBlocks(messages, "user", blocks)
		case "assistant":
			calls, err := translateToolCalls(message.ToolCalls)
			if err != nil {
				return nil, nil, fmt.Errorf("messages[%d]: %w", i, err)
			}
			blocks = append(blocks, calls...)
			if len(message.AnthropicContent) > 0 {
				blocks = originalBlocks(message.AnthropicContent)
			}
			messages = appendBlocks(appendSystem(messages, late), "assistant", blocks)
			late = nil
		case "tool":
			result := anthropicBlock{Type: "tool_result", ToolUseID: message.ToolCallID, Content: blocks}
			messages = appendBlocks(messages, "user", []anthropicBlock{result})
		default:
			return nil, nil, fmt.Errorf("messages[%d]: role %q is not supported", i, message.Role)
		}
	}
	if len(messages) == 0 {
		return nil, nil, errors.New("messages must have at least one user message")
	}
	return system, appendSystem(messages, late), nil
}

// appendSystem follows Anthropic's rule that a system message comes right after
// a user message. Without one, the text itself becomes the user message.
func appendSystem(messages []anthropicMessage, blocks []anthropicBlock) []anthropicMessage {
	if len(messages) > 0 && messages[len(messages)-1].Role == "user" {
		return appendBlocks(messages, "system", blocks)
	}
	return appendBlocks(messages, "user", blocks)
}

// originalBlocks are what originalContent gave to the agent earlier.
func originalBlocks(content []json.RawMessage) []anthropicBlock {
	blocks := make([]anthropicBlock, len(content))
	for i, block := range content {
		blocks[i].original = block
	}
	return blocks
}

// appendBlocks joins neighbours with the same role, because Anthropic wants
// the results of parallel tool calls in one message.
func appendBlocks(messages []anthropicMessage, role string, blocks []anthropicBlock) []anthropicMessage {
	if len(blocks) == 0 {
		return messages
	}
	if last := len(messages) - 1; last >= 0 && messages[last].Role == role {
		messages[last].Content = append(messages[last].Content, blocks...)
		return messages
	}
	return append(messages, anthropicMessage{Role: role, Content: blocks})
}

func translateContent(content chatContent) ([]anthropicBlock, error) {
	var blocks []anthropicBlock
	for _, part := range content {
		switch part.Type {
		case "text":
			// Anthropic refuses empty text, but agents often send it with tool calls.
			if strings.TrimSpace(part.Text) != "" {
				blocks = append(blocks, anthropicBlock{Type: "text", Text: part.Text, CacheControl: part.CacheControl})
			}
		case "image_url":
			source, err := translateImage(part.ImageURL.URL)
			if err != nil {
				return nil, err
			}
			blocks = append(blocks, anthropicBlock{Type: "image", Source: source, CacheControl: part.CacheControl})
		case "refusal":
			// An earlier refusal of an OpenAI model has nothing to tell this one.
		default:
			return nil, fmt.Errorf("content type %q is not supported for this model", part.Type)
		}
	}
	return blocks, nil
}

func translateImage(url string) (*imageSource, error) {
	inline, isInline := strings.CutPrefix(url, "data:")
	if !isInline {
		return &imageSource{Type: "url", URL: url}, nil
	}
	mediaType, data, found := strings.Cut(inline, ";base64,")
	if !found {
		return nil, errors.New("inline image must look like data:image/png;base64,...")
	}
	return &imageSource{Type: "base64", MediaType: mediaType, Data: data}, nil
}

func translateToolCalls(calls []toolCall) ([]anthropicBlock, error) {
	var blocks []anthropicBlock
	for _, call := range calls {
		arguments := cmp.Or(call.Function.Arguments, "{}")
		var object map[string]json.RawMessage
		if err := json.Unmarshal([]byte(arguments), &object); err != nil || object == nil {
			return nil, fmt.Errorf("arguments of tool call %q are not a JSON object", call.ID)
		}
		blocks = append(blocks, anthropicBlock{
			Type:  "tool_use",
			ID:    call.ID,
			Name:  call.Function.Name,
			Input: json.RawMessage(arguments),
		})
	}
	return blocks, nil
}

func translateTools(tools []chatTool) ([]anthropicTool, error) {
	var translated []anthropicTool
	for i, tool := range tools {
		if tool.Type != "function" {
			return nil, fmt.Errorf("tools[%d]: type %q is not supported for this model", i, tool.Type)
		}
		schema := tool.Function.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object"}`)
		}
		translated = append(translated, anthropicTool{
			Name:         tool.Function.Name,
			Description:  tool.Function.Description,
			InputSchema:  schema,
			Strict:       tool.Function.Strict,
			CacheControl: tool.CacheControl,
		})
	}
	return translated, nil
}

func translateToolChoice(chat chatRequest) (*anthropicToolChoice, error) {
	if len(chat.Tools) == 0 {
		return nil, nil
	}
	choice, err := parseToolChoice(chat.ToolChoice)
	if err != nil {
		return nil, err
	}
	oneAtATime := chat.ParallelToolCalls != nil && !*chat.ParallelToolCalls
	choice.DisableParallel = oneAtATime && choice.Type != "none"
	return choice, nil
}

func parseToolChoice(data json.RawMessage) (*anthropicToolChoice, error) {
	switch string(data) {
	case "", "null", `"auto"`:
		return &anthropicToolChoice{Type: "auto"}, nil
	case `"none"`:
		return &anthropicToolChoice{Type: "none"}, nil
	case `"required"`:
		return &anthropicToolChoice{Type: "any"}, nil
	}

	var named chatTool
	if err := json.Unmarshal(data, &named); err != nil || named.Type != "function" || named.Function.Name == "" {
		return nil, errors.New("tool_choice is not supported for this model")
	}
	return &anthropicToolChoice{Type: "tool", Name: named.Function.Name}, nil
}

// translateEffort uses the lowest effort for "none", because most Claude models
// can't turn thinking off.
func translateEffort(effort string) string {
	if effort == "none" || effort == "minimal" {
		return "low"
	}
	return effort
}

func translateResponseFormat(format *responseFormat) (*outputFormat, error) {
	if format == nil || format.Type == "text" {
		return nil, nil
	}
	if format.Type != "json_schema" || len(format.JSONSchema.Schema) == 0 {
		return nil, errors.New("response_format must be text or json_schema with a schema for this model")
	}
	return &outputFormat{Type: "json_schema", Schema: format.JSONSchema.Schema}, nil
}
