package dbq

import "context"

type runner interface {
	Exec(context.Context, string, ...any) (int, error)
}

func Evil(ctx context.Context, d runner) {
	_, _ = d.Exec(ctx, "x")
}
