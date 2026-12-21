package translate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

func New() *Translator {
	return &Translator{
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

type Translator struct {
	client *http.Client
}

// Translate translates text from one language to another and returns the translated text and the detected source language.
func (t *Translator) Translate(ctx context.Context, text string, from string, to string) (string, string, error) {
	values := url.Values{
		"client": {"gtx"},
		"sl":     {from},
		"tl":     {to},
		"dt":     {"t"},
		"q":      {text},
	}

	rq, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://translate.googleapis.com/translate_a/single?"+values.Encode(), nil)
	if err != nil {
		return "", "", fmt.Errorf("failed to create request: %w", err)
	}

	rs, err := t.client.Do(rq)
	if err != nil {
		return "", "", fmt.Errorf("failed to do request: %w", err)
	}
	defer func() {
		_ = rs.Body.Close()
	}()

	if rs.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("unexpected status code: %d", rs.StatusCode)
	}

	var data []any
	if err = json.NewDecoder(rs.Body).Decode(&data); err != nil {
		return "", "", fmt.Errorf("failed to decode response: %w", err)
	}

	translated, sourceLanguage, ok := parseResponse(data)
	if !ok {
		return "", "", errors.New("unexpected response format")
	}

	return translated, sourceLanguage, nil
}

func parseResponse(data []any) (string, string, bool) {
	if len(data) < 3 {
		return "", "", false
	}
	sentences, ok := data[0].([]any)
	if !ok {
		return "", "", false
	}

	var translated string
	for _, s := range sentences {
		sentence, ok := s.([]any)
		if !ok || len(sentence) == 0 {
			continue
		}
		part, ok := sentence[0].(string)
		if !ok {
			continue
		}
		translated += part
	}

	sourceLanguage, _ := data[2].(string)
	return translated, sourceLanguage, true
}
