package anthropic

import (
	"encoding/json"
	"fmt"
	"strings"
)

// answerBlock has the parts of a block that the OpenAI format can hold.
type answerBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

func readBlocks(content []json.RawMessage) ([]answerBlock, error) {
	blocks := make([]answerBlock, len(content))
	for i, block := range content {
		if err := json.Unmarshal(block, &blocks[i]); err != nil {
			return nil, fmt.Errorf("read Anthropic block: %w", err)
		}
	}
	return blocks, nil
}

// originalContent returns Claude's own blocks if the OpenAI format can't hold
// them exactly. The agent sends them back with its next request.
//
// Claude's thinking is signed together with everything before it. Anthropic
// refuses the next request if even the order of the blocks is different.
func originalContent(content []json.RawMessage, stopReason string) ([]json.RawMessage, error) {
	blocks, err := readBlocks(content)
	if err != nil {
		return nil, err
	}
	fits := true
	for i, block := range blocks {
		switch block.Type {
		case "tool_use":
			// The agent can't run this call, and Anthropic refuses a call without a result.
			if stopReason != "tool_use" {
				return nil, nil
			}
		case "text":
			// OpenAI has one text, and it's always before the tool calls.
			if i > 0 || strings.TrimSpace(block.Text) == "" {
				fits = false
			}
		default:
			fits = false
		}
	}
	if fits {
		return nil, nil
	}
	return content, nil
}

// streamedBlock puts a block together from the pieces in a stream.
type streamedBlock struct {
	fields map[string]json.RawMessage
	pieces map[string][]byte
}

func newStreamedBlock(start json.RawMessage) (*streamedBlock, error) {
	block := &streamedBlock{pieces: map[string][]byte{}}
	if err := json.Unmarshal(start, &block.fields); err != nil {
		return nil, fmt.Errorf("read Anthropic block: %w", err)
	}
	return block, nil
}

func (block *streamedBlock) add(delta blockDelta) {
	block.addPiece("text", delta.Text)
	block.addPiece("thinking", delta.Thinking)
	block.addPiece("signature", delta.Signature)
	block.addPiece("input", delta.PartialJSON)
}

func (block *streamedBlock) addPiece(field, piece string) {
	if piece != "" {
		block.pieces[field] = append(block.pieces[field], piece...)
	}
}

func (block *streamedBlock) finish() (json.RawMessage, error) {
	for field, piece := range block.pieces {
		if field == "input" {
			// The input is already JSON, unless the answer was cut off in the middle.
			if json.Valid(piece) {
				block.fields[field] = piece
			}
			continue
		}
		text, err := json.Marshal(string(piece))
		if err != nil {
			return nil, fmt.Errorf("write Anthropic block: %w", err)
		}
		block.fields[field] = text
	}
	return json.Marshal(block.fields)
}
