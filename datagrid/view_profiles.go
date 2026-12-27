package datagrid

import (
	"cmp"
	"context"
	"net/http"
	"regexp"

	"go.laravel.com/auth"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/str"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/cape-ui/laravel-go/internal/invalid"
	"github.com/cape-ui/laravel-go/internal/phpjson"
)

const ViewProfilesTable = "datatable_view_profiles"

const (
	defaultProfileLimit = 50
	defaultRefLength    = 10
	maxNameLength       = 60
)

var alphanumeric = regexp.MustCompile(`^[A-Za-z0-9]+$`)

type ViewProfiles struct {
	Section   string
	Fields    []Field
	Table     string
	Limit     int
	RefLength int
	Authorize func(r *web.Request) error
}

type Payload map[string]any

func (p *Payload) UnmarshalJSON(data []byte) error {
	object, err := phpjson.Object(data)
	*p = object

	return err
}

type Profile struct {
	Ref       string  `json:"ref"`
	Name      string  `json:"name"`
	IsDefault bool    `json:"is_default"`
	Payload   Payload `json:"payload"`
}

type SharedProfile struct {
	Profile

	Owned bool `json:"owned"`
}

// ----- Reading -----

func (p ViewProfiles) For(ctx context.Context, userID int64) ([]Profile, error) {
	stored, err := p.ownedBy(userID).OrderBy("name").Get[storedProfile](ctx)
	if err != nil {
		return nil, err
	}

	profiles := make([]Profile, 0, len(stored))
	for _, profile := range stored {
		profiles = append(profiles, profile.present())
	}

	return profiles, nil
}

func (p ViewProfiles) Default(ctx context.Context, userID int64) (*Profile, error) {
	stored, err := p.first(ctx, p.ownedBy(userID).WhereEq("is_default", true))
	if err != nil || stored == nil {
		return nil, err
	}

	return new(stored.present()), nil
}

func (p ViewProfiles) Shared(ctx context.Context, ref string, userID int64) (*SharedProfile, error) {
	stored, err := p.find(ctx, ref)
	if err != nil || stored == nil || stored.belongsTo(userID) {
		return nil, err
	}

	return &SharedProfile{Profile: stored.present()}, nil
}

// ----- Endpoints -----

type newProfile struct {
	Name    string `json:"name"`
	Payload any    `json:"payload"`
}

func (i *newProfile) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Name, rule.Required, rule.Max(maxNameLength)),
		rule.Field(&i.Payload, rule.Present),
	)
}

func (p ViewProfiles) Store(r *web.Request) *web.Response {
	userID, err := authorized(r, p.Authorize)
	if err != nil {
		return web.Fail(err)
	}
	given, err := r.Validate[newProfile]()
	if err != nil {
		return web.Fail(err)
	}
	payload, ok := payloadOf(given.Payload)
	if !ok {
		return web.Fail(missingPayload(r))
	}

	count, err := p.ownedBy(userID).Count(r)
	if err != nil {
		return web.Fail(err)
	}
	if count >= cmp.Or(p.Limit, defaultProfileLimit) {
		return web.Fail(invalid.Field(r, "name", "You have reached the maximum number of saved views."))
	}

	profile, err := p.create(r, userID, given.Name, payload)
	if err != nil {
		return web.Fail(err)
	}

	return p.answer(r, userID, profile)
}

type profileChange struct {
	Name      validation.Sometimes[string] `json:"name"`
	Payload   validation.Sometimes[any]    `json:"payload"`
	IsDefault validation.Sometimes[bool]   `json:"is_default"`
}

func (i *profileChange) Rules() validation.Rules {
	return validation.For(i,
		rule.Field(&i.Name, rule.Required, rule.Max(maxNameLength)),
		rule.Field(&i.IsDefault, rule.Required),
	)
}

func (p ViewProfiles) Update(r *web.Request) *web.Response {
	userID, err := authorized(r, p.Authorize)
	if err != nil {
		return web.Fail(err)
	}
	given, err := r.Validate[profileChange]()
	if err != nil {
		return web.Fail(err)
	}
	payload, ok := payloadOf(given.Payload.Value)
	if given.Payload.Present && !ok {
		return web.Fail(missingPayload(r))
	}
	stored, err := p.fromRoute(r, userID)
	if err != nil {
		return web.Fail(err)
	}

	err = db.Transaction(r, func(ctx context.Context) error {
		return p.change(ctx, stored, given, payload)
	})
	if err != nil {
		return web.Fail(err)
	}

	return p.answer(r, userID, stored)
}

func (p ViewProfiles) Destroy(r *web.Request) *web.Response {
	userID, err := authorized(r, p.Authorize)
	if err != nil {
		return web.Fail(err)
	}
	stored, err := p.fromRoute(r, userID)
	if err != nil {
		return web.Fail(err)
	}
	if _, err := p.table().WhereEq("id", stored.ID).Delete(r); err != nil {
		return web.Fail(err)
	}

	return p.answer(r, userID, nil)
}

func (p ViewProfiles) answer(ctx context.Context, userID int64, changed *storedProfile) *web.Response {
	profiles, err := p.For(ctx, userID)
	if err != nil {
		return web.Fail(err)
	}

	data := map[string]any{"profiles": profiles}
	if changed != nil {
		data["profile"] = changed.present()
	}

	return answer(data)
}

func payloadOf(given any) (Payload, bool) {
	switch given := given.(type) {
	case map[string]any:
		return given, true
	case []any:
		return Payload{}, len(given) == 0
	default:
		return nil, false
	}
}

func missingPayload(ctx context.Context) error {
	return invalid.Field(ctx, "payload", "The payload field must be an object.")
}

// ----- Storage -----

type storedProfile struct {
	ID        int64
	PublicRef string
	UserID    *int64
	Name      string
	IsDefault bool
	Payload   db.JSON[Payload]
}

func (s storedProfile) belongsTo(userID int64) bool {
	return s.UserID != nil && *s.UserID == userID
}

func (s storedProfile) present() Profile {
	payload := s.Payload.V
	if payload == nil {
		payload = Payload{}
	}

	return Profile{Ref: s.PublicRef, Name: s.Name, IsDefault: s.IsDefault, Payload: payload}
}

func (p ViewProfiles) table() *db.Query {
	return db.Table(cmp.Or(p.Table, ViewProfilesTable))
}

func (p ViewProfiles) section() *db.Query {
	return p.table().
		Select("id", "public_ref", "user_id", "name", "is_default", "payload").
		WhereEq("section", p.Section)
}

func (p ViewProfiles) ownedBy(userID int64) *db.Query {
	return p.section().WhereEq("user_id", userID)
}

func (p ViewProfiles) first(ctx context.Context, query *db.Query) (*storedProfile, error) {
	stored, err := query.First[storedProfile](ctx)
	if db.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	return &stored, nil
}

func (p ViewProfiles) find(ctx context.Context, ref string) (*storedProfile, error) {
	if len(ref) != p.refLength() || !alphanumeric.MatchString(ref) {
		return nil, nil
	}

	return p.first(ctx, p.section().WhereEq("public_ref", ref))
}

func (p ViewProfiles) fromRoute(r *web.Request, userID int64) (*storedProfile, error) {
	stored, err := p.find(r, r.PathValue("profile"))
	if err != nil {
		return nil, err
	}
	if stored == nil || !stored.belongsTo(userID) {
		return nil, auth.DenyWithStatus(http.StatusForbidden)
	}

	return stored, nil
}

func (p ViewProfiles) create(ctx context.Context, userID int64, name string, payload Payload) (*storedProfile, error) {
	ref, err := p.newRef(ctx)
	if err != nil {
		return nil, err
	}

	stored := storedProfile{
		PublicRef: ref,
		UserID:    &userID,
		Name:      truncated(name, maxNameLength),
		Payload:   db.NewJSON(p.sanitize(payload)),
	}
	now := date.Now(ctx)

	stored.ID, err = p.table().InsertGetID(ctx, db.Values{
		"public_ref": stored.PublicRef,
		"user_id":    userID,
		"section":    p.Section,
		"name":       stored.Name,
		"is_default": false,
		"payload":    stored.Payload,
		"created_at": now,
		"updated_at": now,
	})

	return &stored, err
}

func (p ViewProfiles) change(ctx context.Context, stored *storedProfile, given profileChange, payload Payload) error {
	values := db.Values{}
	if name, ok := given.Name.Get(); ok {
		stored.Name = truncated(name, maxNameLength)
		values["name"] = stored.Name
	}
	if given.Payload.Present {
		stored.Payload = db.NewJSON(p.sanitize(payload))
		values["payload"] = stored.Payload
	}
	if isDefault, ok := given.IsDefault.Get(); ok {
		stored.IsDefault = isDefault
		values["is_default"] = isDefault
		if isDefault {
			if err := p.clearOtherDefaults(ctx, stored); err != nil {
				return err
			}
		}
	}
	if len(values) == 0 {
		return nil
	}

	values["updated_at"] = date.Now(ctx)
	_, err := p.table().WhereEq("id", stored.ID).Update(ctx, values)

	return err
}

func (p ViewProfiles) clearOtherDefaults(ctx context.Context, stored *storedProfile) error {
	_, err := p.table().
		WhereEq("section", p.Section).
		WhereEq("user_id", *stored.UserID).
		WhereNe("id", stored.ID).
		WhereEq("is_default", true).
		Update(ctx, db.Values{"is_default": false, "updated_at": date.Now(ctx)})

	return err
}

// A payload travels to other people through a shared link, so nothing undeclared is kept.
func (p ViewProfiles) sanitize(payload Payload) Payload {
	clean := Payload{}
	for _, field := range p.Fields {
		if value, ok := field.Cast(payload[field.Key]); ok {
			clean[field.Key] = value
		}
	}

	return clean
}

func (p ViewProfiles) refLength() int {
	return cmp.Or(p.RefLength, defaultRefLength)
}

func (p ViewProfiles) newRef(ctx context.Context) (string, error) {
	for {
		ref := str.Random(p.refLength())
		taken, err := p.table().WhereEq("public_ref", ref).Exists(ctx)
		if err != nil || !taken {
			return ref, err
		}
	}
}
