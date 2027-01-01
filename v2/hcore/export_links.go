package hcore

import (
	"context"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/experimental/libbox"
)

// ExportLinks writes the proxies of a config as share links, for the app's share dialog. Why it can not is in the
// response, without values of the config.
func (s *CoreService) ExportLinks(ctx context.Context, in *ExportLinksRequest) (*ExportLinksResponse, error) {
	exported, err := config.ExportLinks(libbox.FromContext(ctx, nil), &config.ReadOptions{Content: string(in.Content)})
	if err != nil {
		return &ExportLinksResponse{Error: err.Error()}, nil
	}
	resp := &ExportLinksResponse{Skipped: skippedLinks(exported.Skipped.Links), SkippedLinks: int32(exported.Skipped.Count)}
	for _, link := range exported.Links {
		resp.Links = append(resp.Links, &ExportedLink{Name: link.Name, Link: link.Link, Lost: link.Lost})
	}
	return resp, nil
}
