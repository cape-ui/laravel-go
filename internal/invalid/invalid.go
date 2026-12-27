package invalid

import (
	"context"

	"go.laravel.com/lang"
	"go.laravel.com/validation"
	"go.laravel.com/web"
)

func Field(ctx context.Context, field, message string, pairs ...any) error {
	var fields validation.Errors
	fields.Add(field, lang.Get(ctx, message, pairs...))

	return &web.InputError{Fields: fields}
}
