package config

import (
	"context"

	"github.com/hiddify/ray2sing/ray2sing"
)

type skippedLinksKey struct{}

// WithSkippedLinks returns ctx with a place for the links a parse leaves out of the profile, and that place.
// It stays empty for a content that is not share links: such a content is read whole or not at all.
func WithSkippedLinks(ctx context.Context) (context.Context, *ray2sing.SkippedLinks) {
	skipped := new(ray2sing.SkippedLinks)
	return context.WithValue(ctx, skippedLinksKey{}, skipped), skipped
}

func tellSkippedLinks(ctx context.Context, skipped *ray2sing.SkippedLinks) {
	if place, ok := ctx.Value(skippedLinksKey{}).(*ray2sing.SkippedLinks); ok {
		*place = *skipped
	}
}
