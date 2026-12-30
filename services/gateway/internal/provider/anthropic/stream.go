package anthropic

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"
)

// anthropicStream reads Anthropic events and gives them out as OpenAI chunks.
type anthropicStream struct {
	body         io.ReadCloser
	lines        *bufio.Reader
	includeUsage bool

	ready bytes.Buffer // Translated, but not read yet.
	err   error        // Returned when ready is empty.

	id        string
	model     string
	created   int64
	usage     anthropicUsage
	toolCalls int
	emptyCall bool // The current tool call has no arguments yet.

	block   *streamedBlock    // Still arriving.
	content []json.RawMessage // Complete blocks.
}

type anthropicEvent struct {
	Type         string          `json:"type"`
	Message      anthropicAnswer `json:"message"`
	ContentBlock json.RawMessage `json:"content_block"`
	Delta        blockDelta      `json:"delta"`
	Usage        anthropicUsage  `json:"usage"`
	Error        anthropicError  `json:"error"`
}

type blockDelta struct {
	Type        string `json:"type"`
	Text        string `json:"text"`
	Thinking    string `json:"thinking"`
	Signature   string `json:"signature"`
	PartialJSON string `json:"partial_json"`
	StopReason  string `json:"stop_reason"`
}

func newAnthropicStream(body io.ReadCloser, includeUsage bool) *anthropicStream {
	return &anthropicStream{
		body:         body,
		lines:        bufio.NewReader(body),
		includeUsage: includeUsage,
		created:      time.Now().Unix(),
	}
}

func (stream *anthropicStream) Close() error { return stream.body.Close() }

func (stream *anthropicStream) Read(buffer []byte) (int, error) {
	for stream.ready.Len() == 0 {
		if stream.err != nil {
			return 0, stream.err
		}
		stream.err = stream.readLine()
	}
	return stream.ready.Read(buffer)
}

// readLine returns io.EOF only after the last event of a complete answer.
func (stream *anthropicStream) readLine() error {
	line, err := stream.lines.ReadBytes('\n')
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	if err != nil {
		return err
	}
	// The event type is also in the data, so other lines are not needed.
	data, found := bytes.CutPrefix(line, []byte("data:"))
	if !found {
		return nil
	}
	var event anthropicEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return fmt.Errorf("read Anthropic event: %w", err)
	}
	return stream.translate(event)
}

// translate ignores unknown events, because Anthropic may add new ones.
func (stream *anthropicStream) translate(event anthropicEvent) error {
	switch event.Type {
	case "message_start":
		stream.id, stream.model = event.Message.ID, event.Message.Model
		stream.usage = event.Message.Usage
		empty := ""
		return stream.writePiece(answerPiece{Role: "assistant", Content: &empty}, nil)
	case "content_block_start":
		return stream.startBlock(event.ContentBlock)
	case "content_block_delta":
		return stream.translateDelta(event.Delta)
	case "content_block_stop":
		return stream.finishBlock()
	case "message_delta":
		stream.usage = latestUsage(stream.usage, event.Usage)
		if event.Delta.StopReason == "" {
			return nil
		}
		original, err := originalContent(stream.content, event.Delta.StopReason)
		if err != nil {
			return err
		}
		piece := answerPiece{answerExtras: answerExtras{AnthropicContent: original}}
		return stream.writePiece(piece, finishReason(event.Delta.StopReason))
	case "message_stop":
		return stream.finish()
	case "ping":
		stream.writeKeepAlive()
	case "error":
		return fmt.Errorf("anthropic stopped the answer: %s: %s", event.Error.Type, event.Error.Message)
	}
	return nil
}

func (stream *anthropicStream) startBlock(start json.RawMessage) error {
	var err error
	if stream.block, err = newStreamedBlock(start); err != nil {
		return err
	}
	var block answerBlock
	if err := json.Unmarshal(start, &block); err != nil {
		return fmt.Errorf("read Anthropic block: %w", err)
	}
	if block.Type != "tool_use" {
		return nil
	}
	stream.toolCalls++
	stream.emptyCall = true
	return stream.writeToolCall(toolCall{
		ID:       block.ID,
		Type:     "function",
		Function: functionCall{Name: block.Name},
	})
}

func (stream *anthropicStream) translateDelta(delta blockDelta) error {
	if stream.block == nil {
		return errors.New("anthropic sent a piece of an unknown block")
	}
	stream.block.add(delta)

	switch delta.Type {
	case "text_delta":
		return stream.writePiece(answerPiece{Content: &delta.Text}, nil)
	case "thinking_delta":
		if delta.Thinking == "" {
			stream.writeKeepAlive()
			return nil
		}
		return stream.writePiece(answerPiece{answerExtras: answerExtras{ReasoningContent: delta.Thinking}}, nil)
	case "input_json_delta":
		if delta.PartialJSON == "" {
			return nil
		}
		return stream.writeArguments(delta.PartialJSON)
	}
	return nil
}

func (stream *anthropicStream) finishBlock() error {
	if stream.block == nil {
		return errors.New("anthropic finished an unknown block")
	}
	block, err := stream.block.finish()
	if err != nil {
		return err
	}
	stream.content = append(stream.content, block)
	stream.block = nil

	if !stream.emptyCall {
		return nil
	}
	// Agents parse the arguments, and an empty string is not JSON.
	return stream.writeArguments("{}")
}

func (stream *anthropicStream) finish() error {
	if stream.includeUsage {
		if err := stream.writeChunk([]chatChoice{}, stream.usage.toChat()); err != nil {
			return err
		}
	}
	stream.ready.WriteString("data: [DONE]\n\n")
	return io.EOF
}

func (stream *anthropicStream) writeArguments(arguments string) error {
	stream.emptyCall = false
	return stream.writeToolCall(toolCall{Function: functionCall{Arguments: arguments}})
}

func (stream *anthropicStream) writeToolCall(call toolCall) error {
	index := stream.toolCalls - 1
	call.Index = &index
	return stream.writePiece(answerPiece{answerExtras: answerExtras{ToolCalls: []toolCall{call}}}, nil)
}

// writeKeepAlive sends a comment, which agents ignore. Without it, an agent
// could give up while Claude is thinking.
func (stream *anthropicStream) writeKeepAlive() {
	stream.ready.WriteString(": keep-alive\n\n")
}

func (stream *anthropicStream) writePiece(piece answerPiece, finishReason *string) error {
	return stream.writeChunk([]chatChoice{{Delta: &piece, FinishReason: finishReason}}, nil)
}

func (stream *anthropicStream) writeChunk(choices []chatChoice, usage *chatUsage) error {
	chunk, err := json.Marshal(chatCompletion{
		ID:      stream.id,
		Object:  "chat.completion.chunk",
		Created: stream.created,
		Model:   stream.model,
		Choices: choices,
		Usage:   usage,
	})
	if err != nil {
		return fmt.Errorf("write chunk: %w", err)
	}
	fmt.Fprintf(&stream.ready, "data: %s\n\n", chunk)
	return nil
}

// latestUsage works because Anthropic counts from the start of the answer in
// every event, and leaves out the counts that didn't change.
func latestUsage(before, now anthropicUsage) anthropicUsage {
	return anthropicUsage{
		InputTokens:         max(before.InputTokens, now.InputTokens),
		CacheCreationTokens: max(before.CacheCreationTokens, now.CacheCreationTokens),
		CacheReadTokens:     max(before.CacheReadTokens, now.CacheReadTokens),
		OutputTokens:        max(before.OutputTokens, now.OutputTokens),
	}
}
