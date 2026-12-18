package hcore

import (
	"context"

	"github.com/hiddify/hiddify-core/v2/hcommon"
	"github.com/hiddify/hiddify-core/v2/hcommon/constants"
)

// GetCoreVersion tells which core the app talks to: the release version and the commit it was
// built from.
func (s *CoreService) GetCoreVersion(ctx context.Context, _ *hcommon.Empty) (*CoreVersionResponse, error) {
	return &CoreVersionResponse{Version: constants.Version, Commit: constants.Commit()}, nil
}
