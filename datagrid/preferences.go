package datagrid

import (
	"cmp"
	"context"
	"slices"

	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/internal/invalid"
	"github.com/cape-ui/laravel-go/internal/signedin"
)

const PreferencesTable = "datatable_preferences"

type Preferences struct {
	Section   string
	Settings  []Setting
	Table     string
	Authorize func(r *web.Request) error
}

func (p Preferences) For(ctx context.Context, userID int64) (map[string]any, error) {
	var stored []storedPreference
	if userID != 0 {
		var err error
		stored, err = p.table().
			Select("key", "value").
			WhereEq("user_id", userID).
			WhereEq("section", p.Section).
			Get[storedPreference](ctx)
		if err != nil {
			return nil, err
		}
	}

	resolved := make(map[string]any, len(p.Settings))
	for _, setting := range p.Settings {
		resolved[setting.Key] = setting.Default
		for _, preference := range stored {
			if preference.Key != setting.Key || preference.Value == nil {
				continue
			}
			if value, ok := setting.Cast(preference.Value.V); ok {
				resolved[setting.Key] = value
			}
		}
	}

	return resolved, nil
}

func (p Preferences) Put(ctx context.Context, userID int64, key string, value any) error {
	now := date.Now(ctx)

	_, err := p.table().Upsert(ctx,
		[]db.Values{{
			"user_id":    userID,
			"section":    p.Section,
			"key":        key,
			"value":      db.NewJSON(value),
			"created_at": now,
			"updated_at": now,
		}},
		[]string{"user_id", "section", "key"},
		[]string{"value", "updated_at"},
	)

	return err
}

type storedPreference struct {
	Key   string
	Value *db.JSON[any]
}

type preferenceInput struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

func (i *preferenceInput) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Key, rule.Required),
		rule.Field(&i.Value, rule.Present),
	)
}

func (p Preferences) Update(r *web.Request) *web.Response {
	userID, err := authorized(r, p.Authorize)
	if err != nil {
		return web.Fail(err)
	}
	given, err := r.Validate[preferenceInput]()
	if err != nil {
		return web.Fail(err)
	}

	index := slices.IndexFunc(p.Settings, func(setting Setting) bool { return setting.Key == given.Key })
	if index < 0 {
		return web.Fail(invalid.Field(r, "key", "The selected key is invalid."))
	}
	value, ok := p.Settings[index].Cast(given.Value)
	if !ok {
		return web.Fail(invalid.Field(r, "value", "Not a valid value for :key.", "key", given.Key))
	}

	if err := p.Put(r, userID, given.Key, value); err != nil {
		return web.Fail(err)
	}

	return answer(map[string]any{given.Key: value})
}

func (p Preferences) table() *db.Query {
	return db.Table(cmp.Or(p.Table, PreferencesTable))
}

func authorized(r *web.Request, authorize func(r *web.Request) error) (int64, error) {
	userID, err := signedin.ID(r)
	if err != nil {
		return 0, err
	}
	if authorize != nil {
		return userID, authorize(r)
	}

	return userID, nil
}

func answer(data any) *web.Response {
	return web.JSON(map[string]any{"data": data})
}
