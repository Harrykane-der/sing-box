package group

import (
	"context"
	"io"
	"maps"
	"math/rand/v2"
	"net"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/common/interrupt"
	"github.com/sagernet/sing-box/common/urltest"
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common"
	"github.com/sagernet/sing/common/batch"
	E "github.com/sagernet/sing/common/exceptions"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/x/list"
	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/pause"
)

func RegisterURLTest(registry *outbound.Registry) {
	outbound.Register[option.URLTestOutboundOptions](registry, C.TypeURLTest, NewURLTest)
}

var (
	_ adapter.PreMatchOutboundGroup   = (*URLTest)(nil)
	_ adapter.InterfaceUpdateListener = (*URLTest)(nil)
	_ adapter.Referrer                = (*URLTest)(nil)
)

type URLTest struct {
	outbound.Adapter
	ctx                          context.Context
	outbound                     adapter.OutboundManager
	logger                       log.ContextLogger
	tags                         []string
	link                         string
	interval                     time.Duration
	tolerance                    uint16
	idleTimeout                  time.Duration
	fallback                     URLTestFallback
	group                        *URLTestGroup
	checkAccess                  sync.Mutex
	interruptExternalConnections bool
	providerAccess               sync.Mutex
	providerUpdateCheck          providerUpdateCheckScheduler

	provider       adapter.ProviderManager
	providers      map[string]adapter.Provider
	outboundsCache map[string][]adapter.Outbound

	providerTags    []string
	exclude         *regexp.Regexp
	include         *regexp.Regexp
	useAllProviders bool
}

type URLTestFallback struct {
	enabled  bool
	maxDelay int64
}

func NewURLTest(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, options option.URLTestOutboundOptions) (adapter.Outbound, error) {
	outbound := &URLTest{
		Adapter:                      outbound.NewAdapter(C.TypeURLTest, tag, []string{N.NetworkTCP, N.NetworkUDP}, options.Outbounds),
		ctx:                          ctx,
		outbound:                     service.FromContext[adapter.OutboundManager](ctx),
		logger:                       logger,
		tags:                         options.Outbounds,
		link:                         options.URL,
		interval:                     time.Duration(options.Interval),
		tolerance:                    options.Tolerance,
		idleTimeout:                  time.Duration(options.IdleTimeout),
		interruptExternalConnections: options.InterruptExistConnections,

		provider:       service.FromContext[adapter.ProviderManager](ctx),
		providers:      make(map[string]adapter.Provider),
		outboundsCache: make(map[string][]adapter.Outbound),

		providerTags:    options.Providers,
		exclude:         (*regexp.Regexp)(options.Exclude),
		include:         (*regexp.Regexp)(options.Include),
		useAllProviders: options.UseAllProviders,
	}
	for i, tag := range outbound.tags {
		if slices.Contains(outbound.tags[:i], tag) {
			return nil, E.New("duplicate tag: ", tag)
		}
	}
	if options.Fallback.Enabled {
		outbound.fallback = URLTestFallback{
			enabled:  true,
			maxDelay: time.Duration(options.Fallback.MaxDelay).Milliseconds(),
		}
	}
	return outbound, nil
}

func (s *URLTest) Dependencies() []string {
	var providerTags []string
	if !s.useAllProviders {
		providerTags = s.providerTags
	}
	return providerDependencies(
		s.Tag(),
		s.Adapter.Dependencies(),
		s.provider,
		providerTags,
		s.useAllProviders,
		s.exclude,
		s.include,
	)
}

func (s *URLTest) Start(stage adapter.StartStage, scope *adapter.Scope) error {
	if stage != adapter.StartStateStart {
		if stage == adapter.StartStateStarted {
			s.group.PostStart()
		}
		return nil
	}
	s.providerAccess.Lock()
	defer s.providerAccess.Unlock()
	if s.useAllProviders {
		var providerTags []string
		for _, provider := range s.provider.Providers() {
			providerTags = append(providerTags, provider.Tag())
			s.providers[provider.Tag()] = provider
		}
		s.providerTags = providerTags
	} else {
		for i, tag := range s.providerTags {
			provider, loaded := s.provider.Get(tag)
			if !loaded {
				return E.New("outbound provider ", i, " not found: ", tag)
			}
			s.providers[tag] = provider
		}
	}
	if len(s.tags)+len(s.providerTags) == 0 {
		return E.New("missing outbound and provider tags")
	}

	outbounds := make([]adapter.Outbound, 0, len(s.tags))
	for i, tag := range s.tags {
		detour, loaded := s.outbound.Outbound(tag)
		if !loaded {
			return E.New("outbound ", i, " not found: ", tag)
		}
		outbounds = append(outbounds, detour)
	}
	group, err := NewURLTestGroup(s.ctx, s.outbound, s.logger, outbounds, s.link, s.interval, s.tolerance, s.idleTimeout, s.fallback, s.interruptExternalConnections)
	if err != nil {
		return err
	}
	s.group = group
	scope.Add(group.Close)
	for _, providerTag := range s.providerTags {
		p := s.providers[providerTag]
		element := p.RegisterCallback(s.onProviderUpdated)
		scope.Add(func() error { p.UnregisterCallback(element); return nil })
	}
	if len(s.providerTags) > 0 {
		// Outbounds a provider already holds (inline providers, or providers loaded
		// before this group was created) are members from the start.
		_, outbounds, outboundsCache, err := collectProviderOutbounds(
			s.Tag(),
			"",
			s.Adapter.Dependencies(),
			s.outbound,
			s.providers,
			s.providerTags,
			s.outboundsCache,
			s.exclude,
			s.include,
		)
		if err != nil {
			return err
		}
		s.outboundsCache = outboundsCache
		group.storeOutbounds(outbounds)
	}
	return nil
}

func (s *URLTest) All() []string {
	if s.group == nil {
		return slices.Clone(s.tags)
	}
	outbounds := s.group.loadOutbounds()
	tags := make([]string, 0, len(outbounds))
	for _, detour := range outbounds {
		tags = append(tags, detour.Tag())
	}
	return tags
}

func (s *URLTest) Selected(network string) adapter.Outbound {
	normNet := N.NetworkTCP
	if network == N.NetworkUDP {
		normNet = N.NetworkUDP
	}

	var outbound adapter.Outbound
	if normNet == N.NetworkUDP {
		outbound = s.group.selectedOutboundUDP.Load()
	} else {
		outbound = s.group.selectedOutboundTCP.Load()
	}

	if outbound == nil {
		newOutbound, _ := s.group.Select(normNet)
		if newOutbound != nil {
			s.group.setSelectedOutbound(normNet, newOutbound)
			outbound = newOutbound
		}
	}
	return outbound
}

func (s *URLTest) AttachConnection(closer io.Closer) func() {
	s.group.Touch()
	return s.group.interruptGroup.Add(closer, true)
}

func (s *URLTest) References() ([]string, []string) {
	group := s.group
	if group == nil {
		return nil, nil
	}
	var references []string
	selectedOutboundTCP := group.selectedOutboundTCP.Load()
	selectedOutboundUDP := group.selectedOutboundUDP.Load()
	if selectedOutboundTCP != nil {
		references = append(references, selectedOutboundTCP.Tag())
	}
	if selectedOutboundUDP != nil && selectedOutboundUDP != selectedOutboundTCP {
		references = append(references, selectedOutboundUDP.Tag())
	}
	return references, nil
}

func (s *URLTest) SelectPreMatchOutbound(metadata *adapter.InboundContext, selectOutbound func(adapter.Outbound) (adapter.Outbound, adapter.PreMatchAction)) (adapter.Outbound, adapter.PreMatchAction) {
	s.group.Touch()
	network := metadata.Network
	if network != N.NetworkUDP {
		network = N.NetworkTCP
	}
	return selectOutbound(s.Selected(network))
}

func (s *URLTest) SelectOutbound(tag string) bool {
	var target adapter.Outbound
	for _, detour := range s.group.loadOutbounds() {
		if detour.Tag() == tag {
			target = detour
			break
		}
	}
	if target == nil {
		s.logger.Error("select outbound not found: ", tag)
		return false
	}

	testLink := s.link
	if testLink == "" {
		testLink = "https://www.gstatic.com/generate_204"
	}

	testCtx, cancel := context.WithTimeout(s.ctx, 2500*time.Millisecond)
	defer cancel()

	delay, err := urltest.URLTest(testCtx, testLink, target)
	if err != nil || delay == 0 {
		s.logger.Warn("manual select ", tag, " failed availability test: ", err)
		return false
	}

	s.group.history.StoreURLTestHistory(target.Tag(), &adapter.URLTestHistory{
		Time:  time.Now(),
		Delay: delay,
	})
	realTCPTag := RealTag(target, N.NetworkTCP)
	if realTCPTag != "" && realTCPTag != target.Tag() {
		s.group.history.StoreURLTestHistory(realTCPTag, &adapter.URLTestHistory{
			Time:  time.Now(),
			Delay: delay,
		})
	}
	realUDPTag := RealTag(target, N.NetworkUDP)
	if realUDPTag != "" && realUDPTag != target.Tag() && realUDPTag != realTCPTag {
		s.group.history.StoreURLTestHistory(realUDPTag, &adapter.URLTestHistory{
			Time:  time.Now(),
			Delay: delay,
		})
	}

	if common.Contains(target.Network(), N.NetworkTCP) {
		s.group.setSelectedOutbound(N.NetworkTCP, target)
	}
	if common.Contains(target.Network(), N.NetworkUDP) {
		s.group.setSelectedOutbound(N.NetworkUDP, target)
	}

	s.group.resetTicker()
	return true
}

func (s *URLTest) URLTest(ctx context.Context) (map[string]uint16, error) {
	return s.group.URLTest(ctx)
}

func (s *URLTest) urlTest(ctx context.Context, force bool) (map[string]uint16, error) {
	return s.group.urlTest(ctx, force)
}

func (s *URLTest) CheckOutbounds() {
	s.group.CheckOutbounds(s.ctx, true)
}

func (s *URLTest) PerformUpdateCheck() {
	if s.group.performUpdateCheck() {
		s.group.history.NotifyUpdated()
	}
}

func (s *URLTest) InterfaceUpdated(ctx context.Context) {
	group := s.group
	if group == nil {
		return
	}
	if group.pause.IsDevicePaused() || group.pause.IsNetworkPaused() {
		return
	}
	go func() {
		s.checkAccess.Lock()
		defer s.checkAccess.Unlock()
		if ctx.Err() != nil {
			return
		}
		group.CheckOutbounds(ctx, true)
	}()
}

func (s *URLTest) isGroupActive() bool {
	if !s.group.started.Load() {
		return false
	}
	return time.Since(s.group.lastActive.Load()) <= s.group.idleTimeout
}

func (s *URLTest) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	s.group.Touch()
	normNet := N.NetworkTCP
	if N.NetworkName(network) == N.NetworkUDP {
		normNet = N.NetworkUDP
	}

	outbound := s.Selected(normNet)
	if outbound == nil {
		return nil, E.New("missing supported outbound")
	}

	conn, err := outbound.DialContext(ctx, network, destination)
	if err == nil {
		return s.group.interruptGroup.NewConn(conn, interrupt.IsExternalConnectionFromContext(ctx), interrupt.IsResourceDownloadFromContext(ctx)), nil
	}

	s.logger.ErrorContext(ctx, err)
	s.group.onOutboundFailed(outbound, normNet)
	return nil, err
}

func (s *URLTest) ListenPacket(ctx context.Context, destination M.Socksaddr) (net.PacketConn, error) {
	s.group.Touch()
	outbound := s.Selected(N.NetworkUDP)
	if outbound == nil {
		return nil, E.New("missing supported outbound")
	}

	conn, err := outbound.ListenPacket(ctx, destination)
	if err == nil {
		return s.group.interruptGroup.NewPacketConn(conn, interrupt.IsExternalConnectionFromContext(ctx), interrupt.IsResourceDownloadFromContext(ctx)), nil
	}

	s.logger.ErrorContext(ctx, err)
	s.group.onOutboundFailed(outbound, N.NetworkUDP)
	return nil, err
}

func (s *URLTest) onProviderUpdated(tag string) error {
	s.providerAccess.Lock()
	_, outbounds, outboundsCache, err := collectProviderOutbounds(
		s.Tag(),
		tag,
		s.Adapter.Dependencies(),
		s.outbound,
		s.providers,
		s.providerTags,
		s.outboundsCache,
		s.exclude,
		s.include,
	)
	if err != nil {
		s.providerAccess.Unlock()
		return E.Cause(err, s.Tag())
	}
	s.outboundsCache = outboundsCache
	s.group.replaceOutbounds(outbounds)
	s.providerAccess.Unlock()
	if s.isGroupActive() {
		s.group.access.Lock()
		if s.group.ticker != nil {
			s.group.ticker.Reset(s.group.interval)
		}
		s.group.access.Unlock()
		s.providerUpdateCheck.Schedule(func() {
			_, _ = s.group.urlTestWait(s.ctx, false)
		})
	}
	return nil
}

type URLTestGroup struct {
	ctx                          context.Context
	outbound                     adapter.OutboundManager
	pause                        pause.Manager
	pauseCallback                *list.Element[pause.Callback]
	logger                       log.Logger
	outbounds                    []adapter.Outbound
	outboundsAccess              sync.RWMutex
	link                         string
	interval                     time.Duration
	tolerance                    uint16
	idleTimeout                  time.Duration
	history                      *urltest.HistoryStorage
	checking                     sync.Mutex
	selectedOutboundTCP          common.TypedValue[adapter.Outbound]
	selectedOutboundUDP          common.TypedValue[adapter.Outbound]
	interruptGroup               *interrupt.Group
	interruptExternalConnections bool
	access                       sync.Mutex
	updateAccess                 sync.Mutex
	ticker                       *time.Ticker
	close                        chan struct{}
	started                      atomic.Bool
	closed                       atomic.Bool
	lastActive                   common.TypedValue[time.Time]

	probePending                 atomic.Bool
	cooldownEnd                  atomic.Int64
	emergencyCooldownEnd         atomic.Int64

	fallback URLTestFallback
}

func NewURLTestGroup(ctx context.Context, outboundManager adapter.OutboundManager, logger log.Logger, outbounds []adapter.Outbound, link string, interval time.Duration, tolerance uint16, idleTimeout time.Duration, fallback URLTestFallback, interruptExternalConnections bool) (*URLTestGroup, error) {
	if interval == 0 {
		interval = C.DefaultURLTestInterval
	}
	if tolerance == 0 {
		tolerance = 50
	}
	if idleTimeout == 0 {
		idleTimeout = C.DefaultURLTestIdleTimeout
	}
	if interval > idleTimeout {
		return nil, E.New("interval must be less or equal than idle_timeout")
	}
	history := service.PtrFromContext[urltest.HistoryStorage](ctx)
	if history == nil {
		return nil, E.New("missing URL test history storage")
	}
	group := &URLTestGroup{
		ctx:                          ctx,
		outbound:                     outboundManager,
		logger:                       logger,
		link:                         link,
		interval:                     interval,
		tolerance:                    tolerance,
		idleTimeout:                  idleTimeout,
		history:                      history,
		fallback:                     fallback,
		close:                        make(chan struct{}),
		pause:                        service.FromContext[pause.Manager](ctx),
		interruptGroup:               interrupt.NewGroup(),
		interruptExternalConnections: interruptExternalConnections,
	}
	group.storeOutbounds(outbounds)

	if tcp, _ := group.Select(N.NetworkTCP); tcp != nil {
		group.selectedOutboundTCP.Store(tcp)
	}
	if udp, _ := group.Select(N.NetworkUDP); udp != nil {
		group.selectedOutboundUDP.Store(udp)
	}

	return group, nil
}

func (g *URLTestGroup) PostStart() {
	g.access.Lock()
	defer g.access.Unlock()
	g.started.Store(true)
	g.lastActive.Store(time.Now())

	go g.startupCheckWithBackoff()
}

func (g *URLTestGroup) Touch() {
	if !g.started.Load() {
		return
	}
	g.access.Lock()
	defer g.access.Unlock()
	if g.closed.Load() {
		return
	}
	if g.ticker != nil {
		g.lastActive.Store(time.Now())
		return
	}
	ticker := time.NewTicker(g.interval)
	g.ticker = ticker
	g.pauseCallback = pause.RegisterTicker(g.pause, ticker, g.interval, nil)
	go g.loopCheck(ticker, g.close)
}

func (g *URLTestGroup) resetTicker() {
	g.access.Lock()
	defer g.access.Unlock()
	g.lastActive.Store(time.Now())
	if g.ticker != nil {
		g.ticker.Reset(g.interval)
	}
}

func (g *URLTestGroup) Close() error {
	g.access.Lock()
	defer g.access.Unlock()
	if g.closed.Swap(true) {
		return nil
	}
	if g.ticker != nil {
		g.ticker.Stop()
		g.ticker = nil
		g.pause.UnregisterCallback(g.pauseCallback)
		g.pauseCallback = nil
	}
	close(g.close)
	return nil
}

func (g *URLTestGroup) setSelectedOutbound(network string, newOutbound adapter.Outbound) bool {
	g.updateAccess.Lock()
	defer g.updateAccess.Unlock()

	var currentOutbound adapter.Outbound
	if network == N.NetworkUDP {
		currentOutbound = g.selectedOutboundUDP.Load()
	} else {
		currentOutbound = g.selectedOutboundTCP.Load()
	}

	if newOutbound == nil || newOutbound == currentOutbound {
		return false
	}

	if network == N.NetworkUDP {
		g.selectedOutboundUDP.Store(newOutbound)
	} else {
		g.selectedOutboundTCP.Store(newOutbound)
	}

	if currentOutbound != nil {
		g.interruptGroup.Interrupt(g.interruptExternalConnections)
	}
	if g.history != nil {
		g.history.NotifyUpdated()
	}
	return true
}

func (g *URLTestGroup) Select(network string) (adapter.Outbound, bool) {
	if network != N.NetworkUDP {
		network = N.NetworkTCP
	}

	outbounds := g.loadOutbounds()
	if len(outbounds) == 0 {
		return nil, false
	}

	if g.fallback.enabled {
		var (
			fallbackIgnoreOutboundDelay uint16
			fallbackIgnoreOutbound      adapter.Outbound
		)
		for _, detour := range outbounds {
			if !common.Contains(detour.Network(), network) {
				continue
			}
			history := g.history.LoadURLTestHistory(RealTag(detour, network))
			if history == nil || history.Delay == 0 {
				continue
			}
			if g.fallback.maxDelay > 0 && int64(history.Delay) > g.fallback.maxDelay {
				if fallbackIgnoreOutboundDelay == 0 || history.Delay < fallbackIgnoreOutboundDelay {
					fallbackIgnoreOutboundDelay = history.Delay
					fallbackIgnoreOutbound = detour
				}
				continue
			}
			return detour, true
		}
		if fallbackIgnoreOutbound != nil {
			return fallbackIgnoreOutbound, true
		}
		for _, detour := range outbounds {
			if common.Contains(detour.Network(), network) {
				return detour, false
			}
		}
		return nil, false
	}

	var (
		bestOutbound adapter.Outbound
		bestDelay    uint16
	)

	for _, detour := range outbounds {
		if !common.Contains(detour.Network(), network) {
			continue
		}
		history := g.history.LoadURLTestHistory(RealTag(detour, network))
		if history == nil || history.Delay == 0 {
			continue
		}
		if bestDelay == 0 || history.Delay < bestDelay {
			bestDelay = history.Delay
			bestOutbound = detour
		}
	}

	if bestOutbound == nil {
		var candidates []adapter.Outbound
		for _, detour := range outbounds {
			if common.Contains(detour.Network(), network) {
				candidates = append(candidates, detour)
			}
		}
		if len(candidates) > 0 {
			return candidates[rand.IntN(len(candidates))], false
		}
		return nil, false
	}

	var currentSelected adapter.Outbound
	if network == N.NetworkUDP {
		currentSelected = g.selectedOutboundUDP.Load()
	} else {
		currentSelected = g.selectedOutboundTCP.Load()
	}

	if currentSelected != nil && containsOutbound(outbounds, currentSelected) {
		currentHistory := g.history.LoadURLTestHistory(RealTag(currentSelected, network))
		if currentHistory != nil && currentHistory.Delay > 0 {
			if currentHistory.Delay <= bestDelay+g.tolerance {
				return currentSelected, true
			}
		}
	}

	return bestOutbound, true
}

func (g *URLTestGroup) hasAliveOutbound() bool {
	for _, detour := range g.loadOutbounds() {
		if history := g.history.LoadURLTestHistory(detour.Tag()); history != nil && history.Delay > 0 {
			return true
		}
		if history := g.history.LoadURLTestHistory(RealTag(detour, N.NetworkTCP)); history != nil && history.Delay > 0 {
			return true
		}
		if history := g.history.LoadURLTestHistory(RealTag(detour, N.NetworkUDP)); history != nil && history.Delay > 0 {
			return true
		}
	}
	return false
}

func (g *URLTestGroup) onOutboundFailed(failedOutbound adapter.Outbound, network string) {
	outbounds := g.loadOutbounds()

	if len(outbounds) <= 1 {
		return
	}

	now := time.Now().UnixNano()

	if now < g.cooldownEnd.Load() {
		return
	}

	if now < g.emergencyCooldownEnd.Load() {
		if next, exists := g.Select(network); next != nil && exists {
			g.setSelectedOutbound(network, next)
		}
		return
	}

	if !g.probePending.CompareAndSwap(false, true) {
		return
	}

	time.AfterFunc(3*time.Second, func() {
		defer g.probePending.Store(false)

		if g.ctx.Err() != nil {
			return
		}

		testCtx, cancel := context.WithTimeout(g.ctx, 2500*time.Millisecond)
		defer cancel()

		delay, err := urltest.URLTest(testCtx, g.link, failedOutbound)
		if err != nil {
			g.history.DeleteURLTestHistory(failedOutbound.Tag())
			g.history.DeleteURLTestHistory(RealTag(failedOutbound, network))

			if next, exists := g.Select(network); next != nil && exists {
				g.setSelectedOutbound(network, next)
			} else {
				candidates := make([]adapter.Outbound, 0, len(outbounds)-1)
				for _, detour := range outbounds {
					if detour.Tag() != failedOutbound.Tag() && common.Contains(detour.Network(), network) {
						candidates = append(candidates, detour)
					}
				}

				if len(candidates) > 0 {
					target := candidates[rand.IntN(len(candidates))]
					g.setSelectedOutbound(network, target)
				}

				g.emergencyCooldownEnd.Store(time.Now().Add(90 * time.Second).UnixNano())

				if time.Since(g.lastActive.Load()) <= g.idleTimeout {
					go func() {
						g.CheckOutbounds(g.ctx, false)
						g.resetTicker()
					}()
				}
			}
		} else {
			prevHistory := g.history.LoadURLTestHistory(failedOutbound.Tag())
			effectiveDelay := delay
			if prevHistory != nil && prevHistory.Delay > 0 {
				effectiveDelay = prevHistory.Delay
			}
			g.history.StoreURLTestHistory(failedOutbound.Tag(), &adapter.URLTestHistory{
				Time:  time.Now(),
				Delay: effectiveDelay,
			})

			realTag := RealTag(failedOutbound, network)
			if realTag != failedOutbound.Tag() {
				prevRealHistory := g.history.LoadURLTestHistory(realTag)
				effectiveRealDelay := delay
				if prevRealHistory != nil && prevRealHistory.Delay > 0 {
					effectiveRealDelay = prevRealHistory.Delay
				}
				g.history.StoreURLTestHistory(realTag, &adapter.URLTestHistory{
					Time:  time.Now(),
					Delay: effectiveRealDelay,
				})
			}

			g.cooldownEnd.Store(time.Now().Add(60 * time.Second).UnixNano())
		}
	})
}

func (g *URLTestGroup) startupCheckWithBackoff() {
	if g.hasAliveOutbound() {
		return
	}

	backoffs := []time.Duration{
		15 * time.Second,
		20 * time.Second,
		25 * time.Second,
	}

	for _, delay := range backoffs {
		if delay >= g.interval {
			delay = g.interval
		}

		timer := time.NewTimer(delay)
		select {
		case <-g.close:
			timer.Stop()
			return
		case <-g.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		if time.Since(g.lastActive.Load()) > g.idleTimeout {
			return
		}

		if g.hasAliveOutbound() {
			return
		}

		res, _ := g.urlTestWait(g.ctx, true)
		if len(res) > 0 {
			g.logger.Debug("urltest startup probe succeeded")
			return
		} else {
			g.logger.Debug("urltest startup probe failed, retrying after backoff: ", delay)
		}

		if delay == g.interval {
			return
		}
	}
}

func (g *URLTestGroup) loopCheck(ticker *time.Ticker, closeChan <-chan struct{}) {
	if time.Since(g.lastActive.Load()) > g.interval {
		g.lastActive.Store(time.Now())
		g.CheckOutbounds(g.ctx, false)
	}
	for {
		select {
		case <-closeChan:
			return
		case <-ticker.C:
		}
		if time.Since(g.lastActive.Load()) > g.idleTimeout {
			g.access.Lock()
			if g.ticker == ticker {
				g.ticker.Stop()
				g.ticker = nil
				g.pause.UnregisterCallback(g.pauseCallback)
				g.pauseCallback = nil
			}
			g.access.Unlock()
			return
		}
		g.CheckOutbounds(g.ctx, false)
	}
}

func (g *URLTestGroup) CheckOutbounds(ctx context.Context, force bool) {
	_, _ = g.urlTest(ctx, force)
}

func (g *URLTestGroup) URLTest(ctx context.Context) (map[string]uint16, error) {
	return g.urlTest(ctx, true)
}

func (g *URLTestGroup) urlTest(ctx context.Context, force bool) (map[string]uint16, error) {
	if !g.checking.TryLock() {
		return make(map[string]uint16), nil
	}
	defer g.checking.Unlock()
	return g.urlTestLocked(ctx, force)
}

func (g *URLTestGroup) urlTestWait(ctx context.Context, force bool) (map[string]uint16, error) {
	g.checking.Lock()
	defer g.checking.Unlock()
	return g.urlTestLocked(ctx, force)
}

func (g *URLTestGroup) urlTestLocked(ctx context.Context, force bool) (map[string]uint16, error) {
	ctx = urltest.ContextWithUnifiedDelay(ctx, urltest.UnifiedDelayFromContext(g.ctx))
	result := urlTestOutbounds(ctx, g.outbound, g.history, g.logger, g.loadOutbounds(), g.link, g.interval, force)
	select {
	case <-ctx.Done():
	default:
		g.performUpdateCheck()
	}
	g.history.NotifyUpdated()
	return result, nil
}

type urlTestResult struct {
	delay uint16
	err   error
}

type urlTestSessionKey struct {
	tag  string
	link string
}

type urlTestSessionCall struct {
	done   chan struct{}
	result urlTestResult
}

type urlTestSession struct {
	access sync.Mutex
	calls  map[urlTestSessionKey]*urlTestSessionCall
}

type urlTestSessionContextKey struct{}

type recursiveURLTestGroup interface {
	adapter.OutboundGroup
	urlTest(ctx context.Context, force bool) (map[string]uint16, error)
}

func urlTestSessionFromContext(ctx context.Context) (context.Context, *urlTestSession) {
	if session, loaded := ctx.Value(urlTestSessionContextKey{}).(*urlTestSession); loaded {
		return ctx, session
	}
	session := &urlTestSession{calls: make(map[urlTestSessionKey]*urlTestSessionCall)}
	return context.WithValue(ctx, urlTestSessionContextKey{}, session), session
}

func (s *urlTestSession) test(ctx context.Context, key urlTestSessionKey, test func() urlTestResult) (result urlTestResult) {
	s.access.Lock()
	call, loaded := s.calls[key]
	if !loaded {
		call = &urlTestSessionCall{done: make(chan struct{})}
		s.calls[key] = call
	}
	s.access.Unlock()
	if loaded {
		select {
		case <-call.done:
			return call.result
		case <-ctx.Done():
			return urlTestResult{err: ctx.Err()}
		}
	}
	defer func() {
		call.result = result
		close(call.done)
	}()
	return test()
}

type urlTestBatch struct {
	ctx      context.Context
	outbound adapter.OutboundManager
	history  *urltest.HistoryStorage
	logger   log.Logger
	session  *urlTestSession
	batch    *batch.Batch[any]
	checked  map[string]bool
	groups   []adapter.OutboundGroup
	access   sync.Mutex
	result   map[string]uint16
	stored   map[string]*adapter.URLTestHistory
	deleted  []string
}

func URLTestOutbounds(ctx context.Context, outboundManager adapter.OutboundManager, history *urltest.HistoryStorage, logger log.Logger, outbounds []adapter.Outbound, link string, interval time.Duration, force bool) map[string]uint16 {
	result := urlTestOutbounds(ctx, outboundManager, history, logger, outbounds, link, interval, force)
	history.NotifyUpdated()
	return result
}

func urlTestOutbounds(ctx context.Context, outboundManager adapter.OutboundManager, history *urltest.HistoryStorage, logger log.Logger, outbounds []adapter.Outbound, link string, interval time.Duration, force bool) map[string]uint16 {
	ctx, session := urlTestSessionFromContext(ctx)
	b, _ := batch.New(ctx, batch.WithConcurrencyNum[any](10))
	testBatch := &urlTestBatch{
		ctx:      ctx,
		outbound: outboundManager,
		history:  history,
		logger:   logger,
		session:  session,
		batch:    b,
		checked:  make(map[string]bool),
		result:   make(map[string]uint16),
		stored:   make(map[string]*adapter.URLTestHistory),
	}
	testBatch.test(outbounds, link, interval, force)
	b.Wait()
	history.UpdateURLTestHistory(testBatch.stored, testBatch.deleted)
	for _, outboundGroup := range testBatch.groups {
		groupHistory := history.LoadURLTestHistory(RealTag(outboundGroup, N.NetworkTCP))
		if groupHistory != nil {
			testBatch.result[outboundGroup.Tag()] = groupHistory.Delay
		}
	}
	return testBatch.result
}

func (b *urlTestBatch) test(outbounds []adapter.Outbound, link string, interval time.Duration, force bool) {
	for _, detour := range outbounds {
		tag := detour.Tag()
		if b.checked[tag] {
			continue
		}
		switch nested := detour.(type) {
		case recursiveURLTestGroup:
			b.checked[tag] = true
			b.groups = append(b.groups, nested)
			b.batch.Go(tag, func() (any, error) {
				nestedResult, _ := nested.urlTest(b.ctx, force)
				b.access.Lock()
				maps.Copy(b.result, nestedResult)
				b.access.Unlock()
				return nil, nil
			})
		case adapter.OutboundGroup:
			b.checked[tag] = true
			b.groups = append(b.groups, nested)
			b.test(common.FilterNotNil(common.Map(nested.All(), func(it string) adapter.Outbound {
				member, _ := b.outbound.Outbound(it)
				return member
			})), link, interval, force)
		default:
			history := b.history.LoadURLTestHistory(tag)
			if !force && history != nil && time.Since(history.Time) < interval {
				continue
			}
			b.checked[tag] = true
			b.batch.Go(tag, func() (any, error) {
				testResult := b.session.test(b.ctx, urlTestSessionKey{tag: tag, link: link}, func() urlTestResult {
					testCtx, cancel := context.WithTimeout(b.ctx, C.TCPTimeout)
					defer cancel()
					testChan := make(chan urlTestResult, 1)
					go func() {
						delay, testErr := urltest.URLTest(testCtx, link, detour)
						testChan <- urlTestResult{delay, testErr}
					}()
					select {
					case testResult := <-testChan:
						return testResult
					case <-testCtx.Done():
						return urlTestResult{err: testCtx.Err()}
					}
				})
				if testResult.err != nil {
					if b.ctx.Err() != nil {
						return nil, nil
					}
					b.logger.Debug("outbound ", tag, " unavailable: ", testResult.err)
					b.access.Lock()
					b.deleted = append(b.deleted, tag)
					b.access.Unlock()
				} else {
					b.logger.Debug("outbound ", tag, " available: ", testResult.delay, "ms")
					b.access.Lock()
					b.stored[tag] = &adapter.URLTestHistory{
						Time:  time.Now(),
						Delay: testResult.delay,
					}
					b.result[tag] = testResult.delay
					b.access.Unlock()
				}
				return nil, nil
			})
		}
	}
}

func (g *URLTestGroup) performUpdateCheck() bool {
	var updated bool
	if outbound, exists := g.Select(N.NetworkTCP); outbound != nil {
		var currentAlive bool
		selectedTCP := g.selectedOutboundTCP.Load()
		if selectedTCP != nil {
			h := g.history.LoadURLTestHistory(RealTag(selectedTCP, N.NetworkTCP))
			currentAlive = h != nil && h.Delay > 0
		}

		shouldUpdate := selectedTCP == nil ||
			(exists && outbound != selectedTCP) ||
			(!currentAlive && outbound != selectedTCP)

		if shouldUpdate {
			if g.setSelectedOutbound(N.NetworkTCP, outbound) {
				updated = true
			}
		}
	}

	if outbound, exists := g.Select(N.NetworkUDP); outbound != nil {
		var currentAlive bool
		selectedUDP := g.selectedOutboundUDP.Load()
		if selectedUDP != nil {
			h := g.history.LoadURLTestHistory(RealTag(selectedUDP, N.NetworkUDP))
			currentAlive = h != nil && h.Delay > 0
		}

		shouldUpdate := selectedUDP == nil ||
			(exists && outbound != selectedUDP) ||
			(!currentAlive && outbound != selectedUDP)

		if shouldUpdate {
			if g.setSelectedOutbound(N.NetworkUDP, outbound) {
				updated = true
			}
		}
	}
	return updated
}

func (g *URLTestGroup) loadOutbounds() []adapter.Outbound {
	g.outboundsAccess.RLock()
	defer g.outboundsAccess.RUnlock()
	return g.outbounds
}

func (g *URLTestGroup) storeOutbounds(outbounds []adapter.Outbound) {
	g.outboundsAccess.Lock()
	g.outbounds = outbounds
	g.outboundsAccess.Unlock()
}

func (g *URLTestGroup) replaceOutbounds(outbounds []adapter.Outbound) {
	g.updateAccess.Lock()
	selectedOutboundTCP := g.selectedOutboundTCP.Load()
	selectedOutboundUDP := g.selectedOutboundUDP.Load()
	g.storeOutbounds(outbounds)

	if !containsOutbound(outbounds, selectedOutboundTCP) {
		g.selectedOutboundTCP.Store(nil)
	}
	if !containsOutbound(outbounds, selectedOutboundUDP) {
		g.selectedOutboundUDP.Store(nil)
	}

	var updated bool
	if g.selectedOutboundTCP.Load() == nil {
		if outbound, _ := g.Select(N.NetworkTCP); outbound != nil {
			g.selectedOutboundTCP.Store(outbound)
			if selectedOutboundTCP != nil && outbound != selectedOutboundTCP {
				updated = true
			}
		}
	}
	if g.selectedOutboundUDP.Load() == nil {
		if outbound, _ := g.Select(N.NetworkUDP); outbound != nil {
			g.selectedOutboundUDP.Store(outbound)
			if selectedOutboundUDP != nil && outbound != selectedOutboundUDP {
				updated = true
			}
		}
	}
	g.updateAccess.Unlock()

	if updated {
		g.interruptGroup.Interrupt(g.interruptExternalConnections)
	}
	if g.history != nil {
		g.history.NotifyUpdated()
	}
}

func containsOutbound(outbounds []adapter.Outbound, selected adapter.Outbound) bool {
	if selected == nil {
		return true
	}
	return slices.Contains(outbounds, selected)
}