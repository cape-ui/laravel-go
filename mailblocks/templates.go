package mailblocks

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/cape-ui/laravel-go/internal/mustache"
)

//go:generate cp $CAPE_UI/src/mail/templates.json templates.json
//go:generate cp $CAPE_UI/src/mail/examples.json testdata/examples.json

//go:embed templates.json
var source []byte

var templates = sync.OnceValue(func() map[string]mustache.Template {
	var sources map[string]string
	if err := json.Unmarshal(source, &sources); err != nil {
		panic(fmt.Sprintf("cape: the mail templates cannot be read: %v", err))
	}

	parsed := make(map[string]mustache.Template, len(sources))
	for name, text := range sources {
		template, err := mustache.Parse(text)
		if err != nil {
			panic(fmt.Sprintf("cape: the mail template %s cannot be read: %v", name, err))
		}
		parsed[name] = template
	}

	return parsed
})

func render(name string, view mustache.View) string {
	template, ok := templates()[name]
	if !ok {
		panic("cape: there is no mail template " + name)
	}

	return template.Render(view)
}
