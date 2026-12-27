package config

import (
	"context"

	"github.com/hiddify/ray2sing/ray2sing"
)

type skippedLinksKey struct{}

// WithSkippedLinks returns ctx with a place for what a parse leaves out of the profile, and that place: the
// share links, Clash proxies and Xray outbounds that can not be read next to others that can. It stays empty
// for a sing-box config, whose broken outbounds stay in the profile and show their error there.
func WithSkippedLinks(ctx context.Context) (context.Context, *ray2sing.SkippedLinks) {
	skipped := new(ray2sing.SkippedLinks)
	return context.WithValue(ctx, skippedLinksKey{}, skipped), skipped
}

// tellSkippedLinks tells what the parse left out, added up from its steps in order.
func tellSkippedLinks(ctx context.Context, steps ...*ray2sing.SkippedLinks) {
	place, ok := ctx.Value(skippedLinksKey{}).(*ray2sing.SkippedLinks)
	if !ok {
		return
	}
	*place = ray2sing.SkippedLinks{}
	for _, step := range steps {
		place.Count += step.Count
		if place.FirstReason == "" {
			place.FirstReason = step.FirstReason
		}
	}
}

// addSkipped counts one more left out.
func addSkipped(skipped *ray2sing.SkippedLinks, reason string) {
	skipped.Count++
	if skipped.FirstReason == "" {
		skipped.FirstReason = reason
	}
}
