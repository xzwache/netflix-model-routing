package anthropic

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"gateway/internal/config"
	"gateway/internal/models"
	"gateway/internal/provider/httpclient"
)

type MetadataAPI struct {
	url    string
	key    config.Secret
	client *httpclient.Client
}

func NewMetadataAPI(cfg config.Anthropic) *MetadataAPI {
	return &MetadataAPI{url: cfg.URL, key: cfg.Key, client: httpclient.New(cfg.Provider)}
}

type metadataAnswer struct {
	Capabilities *struct {
		Effort struct {
			Low    capability `json:"low"`
			Medium capability `json:"medium"`
			High   capability `json:"high"`
			XHigh  capability `json:"xhigh"`
			Max    capability `json:"max"`
		} `json:"effort"`
	} `json:"capabilities"`
}

type capability struct {
	Supported bool `json:"supported"`
}

func (anthropic *MetadataAPI) FetchModelMetadata(ctx context.Context, model string) (metadata models.Metadata, err error) {
	address := anthropic.url + "/models/" + url.PathEscape(model)
	response, err := anthropic.client.Get(ctx, address, newHeader(anthropic.key))
	if err != nil {
		return models.Metadata{}, err
	}
	defer func() { err = errors.Join(err, response.Body.Close()) }()

	if response.StatusCode != http.StatusOK {
		return models.Metadata{}, fmt.Errorf("status %d", response.StatusCode)
	}
	var answer metadataAnswer
	if err := json.NewDecoder(response.Body).Decode(&answer); err != nil {
		return models.Metadata{}, fmt.Errorf("read model metadata: %w", err)
	}
	return models.Metadata{SupportedEfforts: answer.supportedEfforts()}, nil
}

func (answer metadataAnswer) supportedEfforts() []string {
	if answer.Capabilities == nil {
		return nil
	}
	effort := answer.Capabilities.Effort
	efforts := []string{} // Not nil, because we know the answer even if it's "none".
	for _, level := range []struct {
		name string
		capability
	}{
		{"low", effort.Low},
		{"medium", effort.Medium},
		{"high", effort.High},
		{"xhigh", effort.XHigh},
		{"max", effort.Max},
	} {
		if level.Supported {
			efforts = append(efforts, level.name)
		}
	}
	return efforts
}
