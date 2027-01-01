package hcore

import (
	"slices"
	"strings"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/common/monitoring"
	G "github.com/sagernet/sing-box/protocol/group"
	"github.com/sagernet/sing/service"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"

	sbox "github.com/sagernet/sing-box"
)

// The full list of the proxies goes to the app every second while they are tested. Made of messages, one of
// 2,255 proxies took 3.5 MB each time, in one go; iOS leaves a VPN 50 MB in all, and ended it seconds after the
// list was opened (hiddify-app#3198). So it is written proxy by proxy into one buffer, which the next list uses
// again. What goes over the wire is the same OutboundGroupList.

// listedGroup is a group as the lists tell it, without its members' infos yet.
type listedGroup struct {
	*OutboundGroup
	selectedTag   string
	members       []string // the ones to tell in it
	toldElsewhere bool     // it has more, which a selector tells
}

// listedGroups are the groups of the main list, with the one member each selected, or of the full list.
func (h *HiddifyInstance) listedGroups(box *sbox.Box, cacheFile adapter.CacheFile, onlyMain bool) []listedGroup {
	var all []adapter.OutboundGroup
	for _, it := range box.Outbound().Outbounds() {
		if group, isGroup := it.(adapter.OutboundGroup); isGroup {
			all = append(all, group)
		}
	}
	// The proxies of a selector, where the user picks, are told in it: the automatic groups have the same ones.
	var pickable map[string]struct{}
	if !onlyMain {
		count := 0
		for _, group := range all {
			if _, isSelector := group.(*G.Selector); isSelector {
				count += len(group.All())
			}
		}
		pickable = make(map[string]struct{}, count)
		for _, group := range all {
			if _, isSelector := group.(*G.Selector); isSelector {
				for _, tag := range group.All() {
					pickable[tag] = struct{}{}
				}
			}
		}
	}
	keepTopPicking := false
	if ctx := h.Context(); ctx != nil {
		if monitor := monitoring.Get(ctx); monitor != nil {
			keepTopPicking = monitor.KeepTopPicking()
		}
	}
	listed := make([]listedGroup, 0, len(all))
	for _, iGroup := range all {
		group := &OutboundGroup{Tag: iGroup.Tag(), Type: iGroup.Type(), KeepTopPicking: keepTopPicking}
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
		if !onlyMain {
			// not in the main list: nothing there shows it, and a pool's change of slots would
			// send that list again for nothing
			group.InUse = membersInUse(iGroup)
		}
		if cacheFile != nil {
			if isExpand, loaded := cacheFile.LoadGroupExpand(group.Tag); loaded {
				group.IsExpand = isExpand
			}
		}
		item := listedGroup{OutboundGroup: group, selectedTag: selectedTag, members: iGroup.All()}
		if onlyMain || !group.Selectable {
			item.members = nil
			for _, tag := range iGroup.All() {
				_, told := pickable[tag]
				switch {
				case tag == selectedTag, !onlyMain && !told:
					item.members = append(item.members, tag)
				case !onlyMain:
					item.toldElsewhere = true
				}
			}
		}
		listed = append(listed, item)
	}
	return listed
}

// pingMember is the member whose ping the row of a group shows, when that is not the group's own: a balancer
// spreading connections shows the ping of the member it stands for, its fastest, as its speeds do
// (speedTestTagOf), not of the one it picked last. Empty otherwise.
func (h *HiddifyInstance) pingMember(box *sbox.Box, outbound adapter.Outbound) string {
	group, isGroup := outbound.(adapter.OutboundGroup)
	if !isGroup || connectedVia(group) != "" {
		return ""
	}
	if member := resolveActiveOutbound(box, outbound.Tag(), h.UrlTestHistory()); member != outbound.Tag() {
		return member
	}
	return ""
}

// rowHistory is what the row of outbound tells of its last test, read into history; nil when nothing is known.
func (h *HiddifyInstance) rowHistory(box *sbox.Box, outbound adapter.Outbound, history *adapter.URLTestHistory, readHistory func(tag string, history *adapter.URLTestHistory) bool) *adapter.URLTestHistory {
	if member := h.pingMember(box, outbound); member != "" && readHistory(member, history) {
		return history
	}
	if readHistory(outbound.Tag(), history) {
		return history
	}
	return nil
}

func isVisibleTag(tag string) bool {
	return !strings.Contains(tag, "§hide§")
}

// The fields of OutboundGroupList and OutboundGroup that hold the groups and their proxies.
const (
	listGroupsField protowire.Number = 1
	groupItemsField protowire.Number = 6
)

// appendFullList appends the full list, encoded, to list. readHistory is the monitoring's ReadHistory.
func (h *HiddifyInstance) appendFullList(list []byte, readHistory func(tag string, history *adapter.URLTestHistory) bool) ([]byte, error) {
	box, ctx := h.running()
	if ctx == nil || box == nil {
		return list, nil
	}
	var (
		row     OutboundInfo
		parts   rowParts
		history adapter.URLTestHistory
		header  [2 * 10]byte
		encode  = proto.MarshalOptions{UseCachedSize: true}
		err     error
	)
	groups := h.listedGroups(box, service.FromContext[adapter.CacheFile](ctx), false)
	if cap(list) == 0 { // not by doubling, which leaves as much again behind
		rows := 0
		for _, group := range groups {
			rows += len(group.members)
		}
		list = make([]byte, 0, 1024+rows*300)
	}
	for _, group := range groups {
		start, told := len(list), 0
		if list, err = (proto.MarshalOptions{}).MarshalAppend(list, group.OutboundGroup); err != nil {
			return nil, err
		}
		for _, tag := range group.members {
			outbound, loaded := box.Outbound().Outbound(tag) // an outbound, or an endpoint
			if !loaded {
				continue
			}
			proto.Reset(&row)
			h.writeProxyInfo(&row, &parts, h.rowHistory(box, outbound, &history, readHistory), outbound)
			row.IsSelected, row.IsVisible = tag == group.selectedTag, isVisibleTag(tag)
			list = protowire.AppendTag(list, groupItemsField, protowire.BytesType)
			list = protowire.AppendVarint(list, uint64(proto.Size(&row)))
			if list, err = encode.MarshalAppend(list, &row); err != nil {
				return nil, err
			}
			told++
		}
		if told == 0 && !group.toldElsewhere { // one that has not picked yet still tells what it uses
			list = list[:start]
			continue
		}
		// what comes before the group tells its length, known only now
		head := protowire.AppendVarint(protowire.AppendTag(header[:0], listGroupsField, protowire.BytesType), uint64(len(list)-start))
		list = slices.Insert(list, start, head...)
	}
	return list, nil
}

// encodedList is the message of a list that appendFullList encoded: what a message does not know it sends as it is.
func encodedList(list []byte) *OutboundGroupList {
	message := new(OutboundGroupList)
	message.ProtoReflect().SetUnknown(list)
	return message
}
