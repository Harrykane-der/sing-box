//go:build !with_smart

package box

import (
	"context"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
)

func initSmartServices(
	ctx context.Context,
	logFactory log.Factory,
	options Options,
	experimentalOptions option.ExperimentalOptions,
) []adapter.LifecycleService {
	return nil
}