package requestid

import (
	"context"
	"uuid"
)

type key struct{}

func New(ctx context.Context) context.Context {
	return context.WithValue(ctx, key{}, "req_"+uuid.NewV7().String())
}

func From(ctx context.Context) string {
	id, _ := ctx.Value(key{}).(string)
	return id
}
