package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
)

const modelField = "model"

type chatRequest struct {
	alias  string
	fields map[string]json.RawMessage
}

// readChatRequest returns errors that are safe to show to the agent.
func readChatRequest(body io.Reader) (*chatRequest, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, err
		}
		// The real error can contain internal network addresses.
		return nil, errors.New("could not read the request")
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, errors.New("request is not a JSON object")
	}
	var alias string
	if err := json.Unmarshal(fields[modelField], &alias); err != nil || alias == "" {
		return nil, errors.New("model must be a name")
	}
	return &chatRequest{alias: alias, fields: fields}, nil
}

func (chat chatRequest) bodyFor(model string) ([]byte, error) {
	if model == "" {
		return nil, errors.New("model must not be empty")
	}

	name, err := json.Marshal(model)
	if err != nil {
		return nil, fmt.Errorf("write model name: %w", err)
	}
	// A copy, because failover will ask for a body for each model.
	fields := maps.Clone(chat.fields)
	fields[modelField] = name
	body, err := json.Marshal(fields)
	if err != nil {
		return nil, fmt.Errorf("write provider request: %w", err)
	}
	return body, nil
}
