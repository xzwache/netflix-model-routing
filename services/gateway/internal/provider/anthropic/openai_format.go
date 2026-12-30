package anthropic

import (
	"bytes"
	"encoding/json"
	"errors"
)

// These types are the OpenAI format that agents use. We read their requests into
// them, and write Claude's answers with them.
//
// OpenAI doesn't have some fields that Claude needs, so we add them:
// thinking, cache_control, reasoning_content and anthropic_content.

type chatRequest struct {
	Model               string          `json:"model"`
	Messages            []chatMessage   `json:"messages"`
	MaxTokens           int64           `json:"max_tokens"`
	MaxCompletionTokens int64           `json:"max_completion_tokens"`
	N                   *int            `json:"n"` // How many answers to write to one question.
	Stop                stopSequences   `json:"stop"`
	Stream              bool            `json:"stream"`
	StreamOptions       streamOptions   `json:"stream_options"`
	Tools               []chatTool      `json:"tools"`
	ToolChoice          json.RawMessage `json:"tool_choice"`
	ParallelToolCalls   *bool           `json:"parallel_tool_calls"`
	ResponseFormat      *responseFormat `json:"response_format"`
	Functions           json.RawMessage `json:"functions"`
	ReasoningEffort     string          `json:"reasoning_effort"`
	Thinking            json.RawMessage `json:"thinking"`
	CacheControl        json.RawMessage `json:"cache_control"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatMessage struct {
	Role             string            `json:"role"`
	Content          chatContent       `json:"content"`
	ToolCalls        []toolCall        `json:"tool_calls"`
	ToolCallID       string            `json:"tool_call_id"`
	AnthropicContent []json.RawMessage `json:"anthropic_content"`
}

type contentPart struct {
	Type     string `json:"type"`
	Text     string `json:"text"`
	ImageURL struct {
		URL string `json:"url"`
	} `json:"image_url"`
	CacheControl json.RawMessage `json:"cache_control"`
}

// chatContent can be a string or a list of parts in JSON.
type chatContent []contentPart

func (content *chatContent) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(data, []byte(`"`)) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*content = chatContent{{Type: "text", Text: text}}
		return nil
	}
	return json.Unmarshal(data, (*[]contentPart)(content))
}

// stopSequences can be a string or a list of strings in JSON.
type stopSequences []string

func (stop *stopSequences) UnmarshalJSON(data []byte) error {
	if bytes.HasPrefix(data, []byte(`"`)) {
		var text string
		if err := json.Unmarshal(data, &text); err != nil {
			return err
		}
		*stop = stopSequences{text}
		return nil
	}
	return json.Unmarshal(data, (*[]string)(stop))
}

type chatTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
		Strict      bool            `json:"strict"`
	} `json:"function"`
	CacheControl json.RawMessage `json:"cache_control"`
}

type responseFormat struct {
	Type       string `json:"type"`
	JSONSchema struct {
		Schema json.RawMessage `json:"schema"`
	} `json:"json_schema"`
}

type toolCall struct {
	Index    *int         `json:"index,omitempty"` // Only in streams.
	ID       string       `json:"id,omitempty"`
	Type     string       `json:"type,omitempty"`
	Function functionCall `json:"function"`
}

type functionCall struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments"`
}

type chatCompletion struct {
	ID      string       `json:"id"`
	Object  string       `json:"object"`
	Created int64        `json:"created"`
	Model   string       `json:"model"`
	Choices []chatChoice `json:"choices"`
	Usage   *chatUsage   `json:"usage,omitempty"`
}

type chatChoice struct {
	Index        int          `json:"index"`
	Message      *chatAnswer  `json:"message,omitempty"`
	Delta        *answerPiece `json:"delta,omitempty"` // Only in streams.
	FinishReason *string      `json:"finish_reason"`
}

type chatAnswer struct {
	Role    string  `json:"role"`
	Content *string `json:"content"`
	answerExtras
}

type answerPiece struct {
	Role    string  `json:"role,omitempty"`
	Content *string `json:"content,omitempty"`
	answerExtras
}

type answerExtras struct {
	ToolCalls        []toolCall        `json:"tool_calls,omitempty"`
	ReasoningContent string            `json:"reasoning_content,omitempty"` // For people to read.
	AnthropicContent []json.RawMessage `json:"anthropic_content,omitempty"` // For Claude, see originalContent.
}

type chatUsage struct {
	PromptTokens        int64               `json:"prompt_tokens"`
	CompletionTokens    int64               `json:"completion_tokens"`
	TotalTokens         int64               `json:"total_tokens"`
	PromptTokensDetails promptTokensDetails `json:"prompt_tokens_details"`
}

type promptTokensDetails struct {
	CachedTokens int64 `json:"cached_tokens"`
}

type chatError struct {
	Error chatErrorDetail `json:"error"`
}

type chatErrorDetail struct {
	Message string  `json:"message"`
	Type    string  `json:"type"`
	Param   *string `json:"param"`
	Code    *string `json:"code"`
}

// parseChatRequest returns errors that are safe to show to the agent.
func parseChatRequest(body []byte) (chatRequest, error) {
	var chat chatRequest
	err := json.Unmarshal(body, &chat)
	var wrongType *json.UnmarshalTypeError
	if errors.As(err, &wrongType) && wrongType.Field != "" {
		return chatRequest{}, errors.New("wrong type of value in " + wrongType.Field)
	}
	if err != nil {
		return chatRequest{}, errors.New("request does not follow the OpenAI chat format")
	}
	return chat, nil
}
