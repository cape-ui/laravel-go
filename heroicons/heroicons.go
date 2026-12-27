package heroicons

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"
)

//go:generate go run ./generate $HEROICONS_SVG

//go:embed icons.json
var source []byte

type Icon struct {
	Box    string `json:"box"`
	Stroke bool   `json:"stroke"`
	HTML   string `json:"html"`
}

var (
	once  sync.Once
	icons map[string]Icon
)

func Set(names []string) map[string]Icon {
	once.Do(func() {
		if err := json.Unmarshal(source, &icons); err != nil {
			panic(fmt.Errorf("cape: the embedded icons are damaged: %w", err))
		}
	})

	named := make(map[string]Icon, len(names))
	for _, name := range names {
		if icon, ok := icons[name]; ok {
			named[name] = icon
		}
	}

	return named
}
