package search

import (
	"context"

	engine "go.laravel.com/search"
)

type Source struct {
	Key     string
	Label   string
	Search  func(ctx context.Context, query string, limit int) ([]Hit, error)
	Visible func(ctx context.Context) (bool, error)
	Leads   func(query string) bool
	Tips    []Tip
}

func Models[T any](hit func(record T) Hit, narrow ...func(*engine.Builder[T]) *engine.Builder[T]) func(ctx context.Context, query string, limit int) ([]Hit, error) {
	return func(ctx context.Context, query string, limit int) ([]Hit, error) {
		matching := engine.Query[T](query).Limit(limit)
		for _, scope := range narrow {
			matching = scope(matching)
		}

		records, err := matching.Get(ctx)
		if err != nil {
			return nil, err
		}

		hits := make([]Hit, 0, len(records))
		for _, record := range records {
			hits = append(hits, hit(record))
		}

		return hits, nil
	}
}

func (s Source) visibleTo(ctx context.Context) (bool, error) {
	if s.Visible == nil {
		return true, nil
	}

	return s.Visible(ctx)
}

func (s Source) rank(query string) int {
	if s.Leads != nil && s.Leads(query) {
		return 0
	}

	return 1
}
