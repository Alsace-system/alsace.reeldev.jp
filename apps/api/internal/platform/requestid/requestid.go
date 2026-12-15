// Package requestid は、リクエスト ID を context で受け渡す。
// 複数のアダプタ(HTTP ルーター、管理画面)が、互いを import せずに共有するための部品。
package requestid

import "context"

type key struct{}

// With は ctx にリクエスト ID を載せる。
func With(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, key{}, id)
}

// From は ctx のリクエスト ID を返す。無ければ空文字。
func From(ctx context.Context) string {
	id, _ := ctx.Value(key{}).(string)
	return id
}
