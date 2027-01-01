package hcore

import (
	"context"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	sbox "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/monitoring"
	"github.com/sagernet/sing-box/hiddify/redact"
	"github.com/sagernet/sing-box/hiddify/sunset"
	G "github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing-box/protocol/group/balancer"
	E "github.com/sagernet/sing/common/exceptions"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/proto"
	timestamppb "google.golang.org/protobuf/types/known/timestamppb"
)

// groupNow returns the tag currently selected by an outbound group, or "" if none.
func groupNow(group adapter.OutboundGroup) string {
	if selected := group.Selected(N.NetworkTCP); selected != nil {
		return selected.Tag()
	}
	return ""
}

// connectedVia is the outbound a group sends every connection through, or "" when it picks one
// per connection (a balancer that spreads them, see SendsThroughOne), so which one is in use is not known.
func connectedVia(group adapter.OutboundGroup) string {
	if b, ok := group.(*balancer.Balancer); ok && !b.SendsThroughOne() {
		return ""
	}
	return groupNow(group)
}

// membersInUse are the members that carry a group's connections now: the one it sends them all
// through, or the few a balancer spreads them over (Balancer.InUse). None when it chooses among all
// its members for each connection.
func membersInUse(group adapter.OutboundGroup) []string {
	if b, ok := group.(*balancer.Balancer); ok {
		return b.InUse()
	}
	if now := groupNow(group); now != "" {
		return []string{now}
	}
	return nil
}

// unreachableDelay is the delay a failed URL test records.
const unreachableDelay = monitoring.TimeoutDelay

// bestGroupMember returns the member of a group with the lowest known delay. A balancer has no
// selection before its first pick, and its group tag would otherwise be taken for the outbound
// carrying traffic.
func bestGroupMember(group adapter.OutboundGroup, history adapter.URLTestHistoryStorage) string {
	best := ""
	var bestRank uint32
	for _, tag := range group.All() {
		if rank := memberRank(history, tag); rank > 0 && (best == "" || rank < bestRank) {
			best, bestRank = tag, rank
		}
	}
	return best
}

// memberRank orders members by ping as the balancers do (balancer.Rank: a real ping that works
// before a cached one), and 0 for none or a failed one, which does not count.
func memberRank(history adapter.URLTestHistoryStorage, tag string) uint32 {
	his := memberHistory(history, tag)
	if his == nil || his.Delay == 0 || his.Delay >= unreachableDelay {
		return 0
	}
	return uint32(balancer.Rank(his))
}

// memberHistory is the result of a member a group uses: none for one keep top left at rest, which
// no group uses, whatever its last ping was.
func memberHistory(history adapter.URLTestHistoryStorage, tag string) *adapter.URLTestHistory {
	if history == nil || proxyRests(tag) {
		return nil
	}
	return history.LoadURLTestHistory(tag)
}

// proxyRests reports a proxy keep top left at rest (monitoring.Parked).
func proxyRests(tag string) bool {
	if static == nil {
		return false
	}
	if ctx := static.Context(); ctx != nil {
		if monitor := monitoring.Get(ctx); monitor != nil {
			return monitor.Parked(tag)
		}
	}
	return false
}

// spreadMember is the member a balancer that spreads connections stands for, in the app: its
// fastest by ping (memberRank: a real ping before a cached one), kept as the results come. Another
// member takes the place of one with a real ping only when faster by more than the balancers'
// tolerance, or when it stops answering; of one with a cached ping, when better at all; while a
// regular test cycle runs, only when it stops answering. Taking the fastest at every result moved
// the row between members a few milliseconds apart, so the ping the app showed jumped up and down
// with every test.
func spreadMember(group adapter.OutboundGroup, history adapter.URLTestHistoryStorage) string {
	best := bestGroupMember(group, history)
	shown.access.Lock()
	defer shown.access.Unlock()
	current := shown.members[group.Tag()]
	if current != "" && slices.Contains(group.All(), current) && keepsShown(history, current, best) {
		return current
	}
	if best != "" {
		shown.members[group.Tag()] = best
	}
	return best
}

// keepsShown says whether the member shown stays for best, the fastest now (see spreadMember).
func keepsShown(history adapter.URLTestHistoryStorage, current, best string) bool {
	rank := memberRank(history, current)
	if rank == 0 {
		return false // it stopped answering
	}
	if periodicCycleRunning() || best == "" || best == current {
		return true
	}
	// the balancers' rule: the tolerance keeps a real ping from jitter, a cached one is left for
	// any better
	threshold := balancer.SelectedThreshold(memberHistory(history, current), config.BalancerTolerance, config.BalancerToleranceRatio)
	return memberRank(history, best)+threshold >= rank
}

// shown is the member each spreading balancer stands for now (spreadMember).
var shown = struct {
	access  sync.Mutex
	members map[string]string
}{members: map[string]string{}}

// periodicCycleRunning reports a regular test cycle of the schedule in progress, during which the
// balancer holds its members (not the first cycle after start, nor one after a network change).
func periodicCycleRunning() bool {
	if static == nil {
		return false
	}
	if ctx := static.Context(); ctx != nil {
		if monitor := monitoring.Get(ctx); monitor != nil {
			return monitor.PeriodicCycleRunning()
		}
	}
	return false
}

// resolveActiveOutbound walks down the selected chain to the outbound that actually carries
// traffic, so re-testing the active proxy tests one config instead of every config in its group. A
// balancer that spreads connections (round robin, ...) uses each member in turn, so the one it
// picked last says nothing: it stands for its fastest member, by ping.
func resolveActiveOutbound(box *sbox.Box, tag string, history adapter.URLTestHistoryStorage) string {
	for depth := 0; depth < 8; depth++ {
		outbound, loaded := box.Outbound().Outbound(tag)
		if !loaded {
			return tag
		}
		group, isGroup := outbound.(adapter.OutboundGroup)
		if !isGroup {
			return tag
		}
		next := connectedVia(group)
		if next == "" {
			next = spreadMember(group, history)
		}
		if next == "" || next == tag {
			return tag
		}
		tag = next
	}
	return tag
}

// transferCheckMessage is what the automatic transfer check last told, nil when it told nothing.
func transferCheckMessage(history *adapter.URLTestHistory) *TransferCheck {
	if history == nil || history.Transfer == nil {
		return nil
	}
	return &TransferCheck{
		Passed: *history.Transfer,
		TimeMs: int32(history.TransferTime),
		At:     history.TransferAt.UnixMilli(),
	}
}

func (h *HiddifyInstance) GetProxyInfo(url_test_history *adapter.URLTestHistory, detour adapter.Outbound) *OutboundInfo {
	// historyStorage := h.UrlTestHistory()
	// if historyStorage == nil {
	// 	return nil
	// }

	out := &OutboundInfo{}
	// realTag := ""

	out.Tag = detour.Tag()
	out.Type = displayTypeWithDetail(detour) // the type, its transport and security, and why it failed; the status is out.Status
	out.Status = Status(detour.Status())
	out.Resting = proxyRests(out.Tag)
	if group, isGroup := detour.(adapter.OutboundGroup); isGroup {
		out.IsGroup = true
		gnow := groupNow(group)
		out.GroupSelectedTag = &gnow
	}
	out.TagDisplay = TrimTagName(out.Tag)
	// why it can be read or changed on the way, from its options (option.InsecureReason); a group
	// has none
	if box, _ := h.running(); box != nil {
		out.InsecureReason = adapter.InsecureReason(box.Outbound(), out.Tag)
		out.NeedsUpgrade = serverUpgrades(adapter.SunsetWarnings(box.Outbound(), out.Tag, time.Now()))
	}
	out.IsSecure = out.InsecureReason == ""

	if tag := monitoring.RealTag(detour); tag != "" {
		dtag := TrimTagName(tag)
		out.GroupSelectedTagDisplay = &dtag
		if balancer, ok := detour.(*balancer.Balancer); ok {
			if stg := balancer.Strategy(); !balancer.SendsThroughOne() {
				out.GroupSelectedTagDisplay = &stg
			}
		}
	}
	// realTag = adapter.OutboundTag(detour)

	// realTag = out.Tag

	// url_test_history := historyStorage.LoadURLTestHistory(realTag)
	if trafficManager := h.TrafficManager(); trafficManager != nil {
		up, down := trafficManager.OutboundUsage(out.Tag)
		out.Upload = up
		out.Download = down

	}
	if url_test_history != nil {
		out.UrlTestTime = timestamppb.New(url_test_history.Time)
		out.UrlTestDelay = int32(url_test_history.Delay)
		// a ping cached from the previous run is not shown and decides nothing; it only orders
		// the list, and the tests, until the real one arrives
		out.SortDelay = out.UrlTestDelay
		if url_test_history.IsFromCache {
			out.UrlTestDelay = 0
		} else {
			out.Error = url_test_history.Error // why its last URL test failed
		}
		out.Ipinfo = ipInfoMessage(url_test_history.IpInfo, url_test_history.IpInfoFromCache)
		// where its server is, its entry, beside its exit (hiddify-app #2837)
		out.ServerIpinfo = serverIpInfoMessage(url_test_history.ServerIpInfo, url_test_history.ServerIpInfoFromCache, protectedRun())
	}
	// a group shows the ping of a member, but the check went through the member
	if !out.IsGroup {
		out.TransferCheck = transferCheckMessage(url_test_history)
	}
	// not ready, so not tested: why it is not ready says more than an earlier test did
	if err := adapter.StatusError(detour); err != nil {
		out.Error = err.Error()
	}
	out.FieldErrors = fieldErrors(out.Tag)
	// its search gave up: the app may ask the user for a deep search
	out.DeepSearchAvailable = adapter.DeepSearchAvailable(detour)
	// its server waits for a code or a choice: the app asks the user (AnswerAuthChallenge)
	out.AuthChallenge = authChallenge(detour)
	if deps := detour.Dependencies(); len(deps) == 1 {
		out.Detour = deps[0]
	}
	out.Error = redact.String(out.Error) // an encrypted profile's servers are not told in errors
	key := speedKey(h.speedTestTagOf(detour))
	out.UploadSpeed, out.UploadTesting, out.UploadQueued, out.UploadSpeedCached = speedInfo(upload, key)
	out.DownloadSpeed, out.DownloadTesting, out.DownloadQueued, out.DownloadSpeedCached = speedInfo(download, key)
	// when the user last picked it; a group, an automatic mode or a list, never has one
	if !out.IsGroup {
		out.LastUse = lastUse(speedKey(out.Tag))
	}
	return out
}

func (h *HiddifyInstance) GetAllProxiesInfo(hismap map[string]*adapter.URLTestHistory, onlyGroupitems bool) *OutboundGroupList {
	box, ctx := h.running()
	if ctx == nil || box == nil {
		return nil
	}
	cacheFile := service.FromContext[adapter.CacheFile](ctx)

	// A proxy's info is made when a group lists it, once: every one for the full list, but for
	// the main list only the one each group selected. It made them all for both, and of a big
	// profile's hundreds the main list, sent as often as the full one, used a handful.
	converted := make(map[string]*OutboundInfo)
	infoOf := func(tag string) *OutboundInfo {
		if info, done := converted[tag]; done {
			return info
		}
		var info *OutboundInfo
		if it, loaded := box.Outbound().Outbound(tag); loaded { // an outbound, or an endpoint
			his := hismap[tag]
			// a balancer spreading connections shows the ping of the member it stands for, its
			// fastest, as its speeds do (speedTestTagOf), not of the one it picked last
			if group, isGroup := it.(adapter.OutboundGroup); isGroup && connectedVia(group) == "" {
				if member := resolveActiveOutbound(box, tag, h.UrlTestHistory()); member != tag {
					if memberHis, ok := hismap[member]; ok && memberHis != nil {
						his = memberHis
					}
				}
			}
			info = h.GetProxyInfo(his, it)
		}
		converted[tag] = info
		return info
	}
	var iGroups []adapter.OutboundGroup
	for _, it := range box.Outbound().Outbounds() {
		if group, isGroup := it.(adapter.OutboundGroup); isGroup {
			iGroups = append(iGroups, group)

			// up := 0
			// down := 0
			// for _, itemTag := range group.All() {
			// 	if pinfo, ok := outbounds_converted[itemTag]; ok {
			// 		up += int(pinfo.Upload)
			// 		down += int(pinfo.Download)
			// 	}
			// }
			// outbounds_converted[it.Tag()].Upload += int64(up)
			// outbounds_converted[it.Tag()].Download += int64(down)
		}
	}

	keepTopPicking := false
	if ctx := h.Context(); ctx != nil {
		if monitor := monitoring.Get(ctx); monitor != nil {
			keepTopPicking = monitor.KeepTopPicking()
		}
	}
	var groups OutboundGroupList
	for _, iGroup := range iGroups {
		var group OutboundGroup
		group.KeepTopPicking = keepTopPicking
		group.Tag = iGroup.Tag()
		group.Type = iGroup.Type()
		_, group.Selectable = iGroup.(*G.Selector)
		selectedTag := groupNow(iGroup)
		// a balancer spreading connections (round robin, ...) has no one member in use: the one it
		// picks next turns with every connection and can be one whose ping failed, which the home
		// screen took for the user's pick being down. It stands for the member it ranks first, as
		// its ping and speeds do (spreadMember).
		if connectedVia(iGroup) == "" {
			if member := spreadMember(iGroup, h.UrlTestHistory()); member != "" {
				selectedTag = member
			}
		}
		group.Selected = selectedTag
		if !onlyGroupitems {
			// not in the main list: nothing there shows it, and a pool's change of slots would
			// send that list again for nothing
			group.InUse = membersInUse(iGroup)
		}

		// outbounds_converted[iGroup.Tag()].GroupSelectedOutbound = &group.Selected
		if cacheFile != nil {
			if isExpand, loaded := cacheFile.LoadGroupExpand(group.Tag); loaded {
				group.IsExpand = isExpand
			}
		}

		for _, itemTag := range iGroup.All() {
			if onlyGroupitems && itemTag != selectedTag {
				continue
			}
			pinfo := infoOf(itemTag)
			if pinfo == nil {
				continue
			}
			pinfo.IsSelected = itemTag == selectedTag
			group.Items = append(group.Items, pinfo)
			pinfo.IsVisible = !strings.Contains(itemTag, "§hide§")

		}
		if len(group.Items) == 0 {
			continue
		}

		groups.Items = append(groups.Items, &group)

	}
	if onlyGroupitems {
		if hop := chainHop(box); hop != "" { // none with the chain off
			groups.ChainHop = infoOf(hop)
		}
		listed := slices.Collect(maps.Keys(converted))
		for _, tag := range detoursOf(box.Outbound().Outbound, listed) {
			if info := infoOf(tag); info != nil {
				groups.Detours = append(groups.Detours, info)
			}
		}
	}

	return &groups
}

// detoursOf are the proxies that the listed ones go through, nearest first, without those that are
// listed themselves. Of a group it is the member in use; of one that spreads the connections, none.
func detoursOf(find func(tag string) (adapter.Outbound, bool), listed []string) []string {
	slices.Sort(listed) // the same proxies give the same list: the main one is sent only when it changed
	seen := make(map[string]bool)
	for _, tag := range listed {
		seen[tag] = true
	}
	var detours []string
	queue := listed
	for i := 0; i < len(queue); i++ {
		out, loaded := find(queue[i])
		if !loaded {
			continue
		}
		through := out.Dependencies()
		if group, isGroup := out.(adapter.OutboundGroup); isGroup {
			through = []string{connectedVia(group)}
		} else if i >= len(listed) {
			detours = append(detours, out.Tag())
		}
		for _, tag := range through {
			if tag != "" && !seen[tag] {
				seen[tag] = true
				queue = append(queue, tag)
			}
		}
	}
	return detours
}

func isChainTag(tag string) bool {
	return config.IsChainExtraSecurityTag(tag) || config.IsChainUnblockerTag(tag)
}

// chainHop is the tag of the extra security or unblocker hop the traffic goes through now, or ""
// with the chain off. The selectable mode puts its hops under a selector and a lowest-delay
// balancer; then it follows their selection down to the hop.
func chainHop(box *sbox.Box) string {
	var tags []string
	members := make(map[string]bool) // what the selectable mode's selector and balancer hold
	for _, out := range box.Outbound().Outbounds() {
		if !isChainTag(out.Tag()) {
			continue
		}
		tags = append(tags, out.Tag())
		if group, isGroup := out.(adapter.OutboundGroup); isGroup {
			for _, member := range group.All() {
				members[member] = true
			}
		}
	}
	for _, endpoint := range box.Endpoint().Endpoints() {
		if isChainTag(endpoint.Tag()) {
			tags = append(tags, endpoint.Tag())
		}
	}
	for _, tag := range tags {
		if members[tag] {
			continue
		}
		for range 3 {
			out, _ := box.Outbound().Outbound(tag)
			group, isGroup := out.(adapter.OutboundGroup)
			if !isGroup {
				return tag
			}
			tag = groupNow(group)
		}
	}
	return ""
}

func TrimTagName(tag string) string {
	return strings.Trim(strings.Split(tag, "§")[0], " ")
}

func (s *CoreService) OutboundsInfo(req *hcommon.Empty, stream grpc.ServerStreamingServer[OutboundGroupList]) error {
	return static.AllProxiesInfoStream(stream, false)
}

func (s *CoreService) MainOutboundsInfo(req *hcommon.Empty, stream grpc.ServerStreamingServer[OutboundGroupList]) error {
	return static.AllProxiesInfoStream(stream, true)
}

func (h *HiddifyInstance) AllProxiesInfoStream(stream grpc.ServerStreamingServer[OutboundGroupList], onlyMain bool) error {
	h.MakeSureContextIsNew(stream.Context())

	ctx := h.Context()
	if ctx == nil || h.UrlTestHistory() == nil {
		return E.New("hiddify service not found")
	}
	monitor := monitoring.Get(ctx)
	if monitor == nil {
		return E.New("outbound monitoring not ready")
	}
	// The app is reading the proxies, so it wants their pings: that is activity for the
	// monitoring, which otherwise stops testing once the core has routed nothing for its idle
	// time (three URL test intervals), and the rows it had not reached stayed waiting for good.
	monitor.Touch()
	keepActive := time.NewTicker(time.Minute)
	defer keepActive.Stop()

	// The main list (each group's selected proxy, for the home screen) is not sent again while it
	// says the same: during a test of a big profile the monitoring has news every second, nearly
	// all of it about proxies the main list does not show, and every send woke the app to decode
	// it and draw the home screen again. The full list changes with every result, so comparing it
	// would only cost.
	var sent *OutboundGroupList
	send := func() error {
		info := h.GetAllProxiesInfo(monitor.OutboundsHistory(""), onlyMain)
		if onlyMain && sent != nil && info != nil && proto.Equal(sent, info) {
			return nil
		}
		sent = info
		return stream.Send(info)
	}
	if err := send(); err != nil {
		return err
	}

	urltestch, err := h.subscribeAllProxies(stream.Context(), monitor)
	if err != nil {
		return err
	}
	defer monitor.UnsubscribeGroup("", urltestch)
	speedch, unsubscribeSpeedTests := subscribeSpeedTests()
	defer unsubscribeSpeedTests()
	// a search gave up, or a deep search began: the app asks the user for one from this list, and
	// the monitoring may not test again for minutes
	deepch, unsubscribeDeepSearch := adapter.SubscribeDeepSearch()
	defer unsubscribeDeepSearch()
	// a server asked the user for a code, or got it: the code may live for half a minute only
	authch, unsubscribeAuth := adapter.SubscribeAuthChallenge()
	defer unsubscribeAuth()
	// a proxy was marked as used, or the marks were cleared
	usedch, unsubscribeUsedMarks := subscribeUsedMarks()
	defer unsubscribeUsedMarks()

	// Debounce URL-test / traffic bursts; selection events (GroupEvent.Priority) flush at once.
	const debounceWindow = 1000 * time.Millisecond
	var (
		timer   *time.Timer
		timerCh <-chan time.Time
	)
	stopTimer := func() {
		if timer == nil {
			return
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer = nil
		timerCh = nil
	}
	defer stopTimer()

	for {
		select {
		case <-stream.Context().Done():
			return nil
		case <-ctx.Done():
			return nil
		case <-keepActive.C:
			monitor.Touch()
		case <-speedch:
			// a speed test began or ended: shown with the next send
			if timer == nil {
				timer = time.NewTimer(debounceWindow)
				timerCh = timer.C
			}
		case <-deepch:
			if timer == nil {
				timer = time.NewTimer(debounceWindow)
				timerCh = timer.C
			}
		case <-authch:
			if timer == nil {
				timer = time.NewTimer(debounceWindow)
				timerCh = timer.C
			}
		case <-usedch:
			if timer == nil {
				timer = time.NewTimer(debounceWindow)
				timerCh = timer.C
			}
		case ev, ok := <-urltestch:
			if !ok {
				return nil
			}
			priority := ev.Priority
			for drain := true; drain; {
				select {
				case ev2, ok2 := <-urltestch:
					if !ok2 {
						return nil
					}
					if ev2.Priority {
						priority = true
					}
				default:
					drain = false
				}
			}
			if priority {
				stopTimer()
				if err := send(); err != nil {
					Log(LogLevel_ERROR, LogType_CORE, "failed to send outbounds info: ", err)
					return err
				}
				continue
			}
			if timer == nil {
				timer = time.NewTimer(debounceWindow)
				timerCh = timer.C
			}
		case <-timerCh:
			stopTimer()
			if err := send(); err != nil {
				Log(LogLevel_ERROR, LogType_CORE, "failed to send outbounds info: ", err)
				return err
			}
		}
	}
}

// subscribeAllProxies waits until the catch-all monitoring group exists (box start race) then
// subscribes. A failed Subscribe used to leave a nil channel and block the stream forever.
func (h *HiddifyInstance) subscribeAllProxies(streamCtx context.Context, monitor *monitoring.OutboundMonitoring) (<-chan monitoring.GroupEvent, error) {
	for attempt := 0; attempt < 20; attempt++ {
		urltestch, err := monitor.SubscribeGroup("")
		if err == nil {
			return urltestch, nil
		}
		select {
		case <-streamCtx.Done():
			return nil, streamCtx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	return nil, E.New("outbound monitoring group not ready")
}

// serverUpgrades tells the app of the compatibility paths a proxy takes, so it can warn that the
// proxy's server needs an upgrade before they are removed.
func serverUpgrades(changes []*sunset.Change) []*ServerUpgrade {
	var upgrades []*ServerUpgrade
	for _, change := range changes {
		upgrades = append(upgrades, &ServerUpgrade{
			Id:       change.ID,
			WarnFrom: timestamppb.New(change.WarnFrom),
			RemoveAt: timestamppb.New(change.RemoveAt),
		})
	}
	return upgrades
}
