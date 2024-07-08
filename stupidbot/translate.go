package stupidbot

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/disgoorg/json"
)

func NewTranslator() *Translator {
	return &Translator{
		Client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

type Translator struct {
	Client *http.Client
}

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
		return "", "", err
	}

	rs, err := t.Client.Do(rq)
	if err != nil {
		return "", "", err
	}

	defer rs.Body.Close()

	var data []any
	if err = json.NewDecoder(rs.Body).Decode(&data); err != nil {
		return "", "", err
	}

	translated := data[0].([]any)[0].([]any)[0].(string)
	sourceLanguage := data[2].(string)

	return translated, sourceLanguage, nil
}
