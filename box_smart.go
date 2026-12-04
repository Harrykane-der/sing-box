//go:build with_smart

package box

import (
	"context"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/experimental/geox"
	"github.com/sagernet/sing-box/experimental/smart"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	"github.com/sagernet/sing/service"
)

func initSmartServices(
	ctx context.Context,
	logFactory log.Factory,
	options Options,
	experimentalOptions option.ExperimentalOptions,
) []adapter.LifecycleService {
	var services []adapter.LifecycleService

	hasSmartOutbound := common.Any(options.Outbounds, func(it option.Outbound) bool {
		return it.Type == "smart" || it.Type == "smart-loadbalance" || it.Type == "smart-region"
	})
	needSmart := experimentalOptions.Smart != nil || hasSmartOutbound
	needGeoX := (experimentalOptions.Smart != nil && experimentalOptions.Smart.GeoX != nil && experimentalOptions.Smart.GeoX.Enabled) || hasSmartOutbound

	if needGeoX {
		var geoxOptions option.GeoXOptions
		if experimentalOptions.Smart != nil {
			geoxOptions = common.PtrValueOrDefault(experimentalOptions.Smart.GeoX)
		}
		geoxService := geox.NewService(ctx, logFactory.NewLogger("geox"), geoxOptions)
		service.MustRegister[adapter.GeoXService](ctx, geoxService)
		services = append(services, geoxService)
	}

	if needSmart {
		smartService := smart.NewService(ctx, logFactory.NewLogger("smart"), common.PtrValueOrDefault(experimentalOptions.Smart))
		service.MustRegister[adapter.SmartService](ctx, smartService)
		services = append(services, smartService)
	}

	return services
}