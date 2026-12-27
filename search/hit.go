package search

import (
	"encoding/json"

	"github.com/cape-ui/laravel-go/internal/phpjson"
)

type Hit struct {
	Title    string
	URL      string
	Subtitle string
	Icon     string
	Kind     string
	Data     Data
}

type Data map[string]any

type Tip struct {
	Example     string `json:"example"`
	Description string `json:"description"`
}

type hitJSON struct {
	Title    string  `json:"title"`
	URL      string  `json:"url"`
	Subtitle *string `json:"subtitle"`
	Icon     *string `json:"icon"`
	Kind     *string `json:"kind"`
	Data     Data    `json:"data"`
}

func (h Hit) MarshalJSON() ([]byte, error) {
	data := h.Data
	if data == nil {
		data = Data{}
	}

	return json.Marshal(hitJSON{
		Title:    h.Title,
		URL:      h.URL,
		Subtitle: nullable(h.Subtitle),
		Icon:     nullable(h.Icon),
		Kind:     nullable(h.Kind),
		Data:     data,
	})
}

func (h *Hit) UnmarshalJSON(data []byte) error {
	var stored hitJSON
	if err := json.Unmarshal(data, &stored); err != nil {
		return err
	}

	*h = Hit{
		Title:    stored.Title,
		URL:      stored.URL,
		Subtitle: textOr(stored.Subtitle),
		Icon:     textOr(stored.Icon),
		Kind:     textOr(stored.Kind),
		Data:     stored.Data,
	}

	return nil
}

func (d *Data) UnmarshalJSON(data []byte) error {
	object, err := phpjson.Object(data)
	*d = object

	return err
}

func nullable(text string) *string {
	if text == "" {
		return nil
	}

	return &text
}

func textOr(text *string) string {
	if text == nil {
		return ""
	}

	return *text
}
