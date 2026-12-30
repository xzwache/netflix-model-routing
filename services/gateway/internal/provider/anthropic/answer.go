package anthropic

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type anthropicAnswer struct {
	ID         string            `json:"id"`
	Model      string            `json:"model"`
	Content    []json.RawMessage `json:"content"`
	StopReason string            `json:"stop_reason"`
	Usage      anthropicUsage    `json:"usage"`
}

type anthropicUsage struct {
	InputTokens         int64 `json:"input_tokens"`
	CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
	CacheReadTokens     int64 `json:"cache_read_input_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
}

func (usage anthropicUsage) toChat() *chatUsage {
	// Anthropic counts cached tokens apart, OpenAI counts them in the prompt.
	prompt := usage.InputTokens + usage.CacheCreationTokens + usage.CacheReadTokens
	return &chatUsage{
		PromptTokens:        prompt,
		CompletionTokens:    usage.OutputTokens,
		TotalTokens:         prompt + usage.OutputTokens,
		PromptTokensDetails: promptTokensDetails{CachedTokens: usage.CacheReadTokens},
	}
}

func fromAnthropic(body []byte) (*chatCompletion, error) {
	var answer anthropicAnswer
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("read Anthropic answer: %w", err)
	}

	blocks, err := readBlocks(answer.Content)
	if err != nil {
		return nil, err
	}
	original, err := originalContent(answer.Content, answer.StopReason)
	if err != nil {
		return nil, err
	}

	var text, reasoning strings.Builder
	var calls []toolCall
	for _, block := range blocks {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "thinking":
			reasoning.WriteString(block.Thinking)
		case "tool_use":
			// With another stop reason the arguments may be incomplete.
			if answer.StopReason != "tool_use" {
				continue
			}
			calls = append(calls, toolCall{
				ID:       block.ID,
				Type:     "function",
				Function: functionCall{Name: block.Name, Arguments: string(block.Input)},
			})
		}
	}

	message := &chatAnswer{Role: "assistant", answerExtras: answerExtras{
		ToolCalls:        calls,
		ReasoningContent: reasoning.String(),
		AnthropicContent: original,
	}}
	if text.Len() > 0 || len(calls) == 0 {
		content := text.String()
		message.Content = &content
	}
	return &chatCompletion{
		ID:      answer.ID,
		Object:  "chat.completion",
		Created: time.Now().Unix(),
		Model:   answer.Model,
		Choices: []chatChoice{{Message: message, FinishReason: finishReason(answer.StopReason)}},
		Usage:   answer.Usage.toChat(),
	}, nil
}

func finishReason(stopReason string) *string {
	reason := "stop"
	switch stopReason {
	case "tool_use":
		reason = "tool_calls"
	case "refusal":
		reason = "content_filter"
	case "max_tokens", "model_context_window_exceeded", "schema_enforcement_failed":
		// All of them mean that the answer is not complete.
		reason = "length"
	}
	return &reason
}

type anthropicError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
	Details struct {
		Code *string `json:"error_code"`
	} `json:"details"`
}

func fromAnthropicError(body []byte) chatError {
	var answer struct {
		Error anthropicError `json:"error"`
	}
	// A proxy in front of Anthropic can answer with HTML.
	if err := json.Unmarshal(body, &answer); err != nil || answer.Error.Type == "" {
		return chatError{Error: chatErrorDetail{Message: "provider returned an error", Type: "api_error"}}
	}
	return chatError{Error: chatErrorDetail{
		Message: answer.Error.Message,
		Type:    answer.Error.Type,
		Code:    answer.Error.Details.Code,
	}}
}
