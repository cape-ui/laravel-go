package signedin

import (
	"context"
	"fmt"
	"strconv"

	"go.laravel.com/auth"
)

func ID(ctx context.Context) (int64, error) {
	if err := auth.Authenticated(ctx); err != nil {
		return 0, err
	}

	id, err := strconv.ParseInt(auth.ID(ctx), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("cape: users need a numeric id: %w", err)
	}

	return id, nil
}
