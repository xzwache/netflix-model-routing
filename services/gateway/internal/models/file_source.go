package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"gateway/internal/routing"
)

type FileSource struct {
	path string
}

// OpenFileSource reads the file once, so a mistake in it stops the gateway at startup.
func OpenFileSource(path string) (*FileSource, error) {
	source := &FileSource{path: path}
	if _, err := source.read(); err != nil {
		return nil, err
	}
	return source, nil
}

func (source *FileSource) FetchMetadata(context.Context, []routing.Target) (MetadataByTarget, error) {
	return source.read()
}

func (source *FileSource) read() (MetadataByTarget, error) {
	data, err := os.ReadFile(source.path)
	if err != nil {
		return nil, fmt.Errorf("open models file: %w", err)
	}
	metadata, err := parseMetadata(data)
	if err != nil {
		return nil, fmt.Errorf("read models file %s: %w", source.path, err)
	}
	return metadata, nil
}

func parseMetadata(data []byte) (MetadataByTarget, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields() // A typo must be an error, not a silent gap.
	var metadata MetadataByTarget
	if err := decoder.Decode(&metadata); err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("there is something after the JSON object")
	}

	for target, model := range metadata {
		if err := model.validate(); err != nil {
			return nil, fmt.Errorf("model %q: %w", target, err)
		}
	}
	return metadata, nil
}
