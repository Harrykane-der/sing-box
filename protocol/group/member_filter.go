//go:build with_smart

package group

import (
	"context"
	"regexp"
	"slices"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/smart/probe"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
	N "github.com/sagernet/sing/common/network"
)

// memberFilter 仅根据 include / exclude 正则决定哪些 provider 节点加入策略组
type memberFilter struct {
	include *regexp.Regexp
	exclude *regexp.Regexp
}

func newMemberFilter(_ context.Context, options option.GroupCommonOption) (*memberFilter, error) {
	return &memberFilter{
		include: (*regexp.Regexp)(options.Include),
		exclude: (*regexp.Regexp)(options.Exclude),
	}, nil
}

func (f *memberFilter) Match(detour adapter.Outbound) bool {
	if detour.Type() == C.TypeShadowTLS {
		return false
	}
	if f == nil {
		return true
	}
	tag := detour.Tag()
	if f.exclude != nil && f.exclude.MatchString(tag) {
		return false
	}
	if f.include != nil && !f.include.MatchString(tag) {
		return false
	}
	return true
}

// supportsNetwork 判定节点是否支持指定网络，若为 UDP 则需未被 probe 标记为不可用
func supportsNetwork(history adapter.URLTestHistoryStorage, detour adapter.Outbound, network string) bool {
	if !slices.Contains(detour.Network(), network) {
		return false
	}
	return network != N.NetworkUDP || !probe.UDPUnavailable(history, RealTag(detour, N.NetworkUDP))
}