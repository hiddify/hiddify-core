package panel

import (
	"context"
	"errors"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sagernet/bbolt"
	"github.com/sagernet/sing-box/adapter"
	tun "github.com/sagernet/sing-tun"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/service"
)

// InboundPrefix starts the tag of every server of the panel but the plain proxy, which is the LAN
// sharing port, SharedPrefix.
const (
	InboundPrefix = "panel-"
	SharedPrefix  = "lan-sharing-in"
)

// flushInterval is how often the counted bytes are written: what a killed process loses at most.
const flushInterval = 30 * time.Second

type counter struct{ up, down atomic.Int64 }

var (
	// countAccess guards counters and ids
	countAccess sync.Mutex
	counters    = map[string]*counter{} // by user ID, not yet written
	ids         = map[string]string{}   // user name to ID, of the running config
	// flushAccess keeps a reset from being undone by a flush under way
	flushAccess sync.Mutex
)

// SetUsers tells which users the running config serves, to file their traffic under their IDs.
func SetUsers(users []User) {
	countAccess.Lock()
	defer countAccess.Unlock()
	for _, user := range users {
		ids[user.Name] = user.ID
	}
}

// forget drops the user's counter: what its open connections still carry is not counted any more.
func forget(id string) {
	countAccess.Lock()
	defer countAccess.Unlock()
	for name, userID := range ids {
		if userID == id {
			delete(ids, name)
		}
	}
	delete(counters, id)
}

// counterOf is the counter of the user with the name now. A connection keeps it: another user can get the name later.
func counterOf(name string) *counter {
	countAccess.Lock()
	defer countAccess.Unlock()
	id, known := ids[name]
	if !known {
		return &counter{} // deleted meanwhile
	}
	c, ok := counters[id]
	if !ok {
		c = &counter{}
		counters[id] = c
	}
	return c
}

// pending takes (with take) or reads the bytes counted and not yet written, by user ID.
func pending(take bool) map[string]Traffic {
	countAccess.Lock()
	defer countAccess.Unlock()
	result := make(map[string]Traffic)
	for id, c := range counters {
		var up, down int64
		if take {
			up, down = c.up.Swap(0), c.down.Swap(0)
		} else {
			up, down = c.up.Load(), c.down.Load()
		}
		if up != 0 || down != 0 {
			result[id] = Traffic{up, down}
		}
	}
	return result
}

// Flush writes the counted bytes. Nothing is opened or written when there are none.
func Flush() error {
	flushAccess.Lock()
	defer flushAccess.Unlock()
	add := pending(true)
	if len(add) == 0 {
		return nil
	}
	if err := addTraffic(add); err != nil {
		// kept for the next flush
		countAccess.Lock()
		defer countAccess.Unlock()
		for id, more := range add {
			if c := counters[id]; c != nil {
				c.up.Add(more.Upload)
				c.down.Add(more.Download)
			}
		}
		return err
	}
	return nil
}

// TrafficByID is every user's traffic, what is not yet written included.
func TrafficByID() (map[string]Traffic, error) {
	flushAccess.Lock()
	defer flushAccess.Unlock()
	traffic, err := storedTraffic()
	if err != nil {
		return nil, err
	}
	for id, more := range pending(false) {
		total := traffic[id]
		traffic[id] = Traffic{total.Upload + more.Upload, total.Download + more.Download}
	}
	return traffic, nil
}

// ResetTraffic sets a user's traffic to zero.
func ResetTraffic(id string) error {
	flushAccess.Lock()
	defer flushAccess.Unlock()
	countAccess.Lock()
	if c := counters[id]; c != nil {
		c.up.Store(0)
		c.down.Store(0)
	}
	countAccess.Unlock()
	return open(func(tx *bbolt.Tx) error {
		return errors.Join(tx.Bucket(trafficBucket).Delete([]byte(id)), markReset(tx, id))
	})
}

// Meter counts the traffic of the panel's users. It is a service of each running core: it joins the
// router's trackers as it starts, and writes the counters now and then and as it closes. A
// connection of any other inbound passes it untouched.
type Meter struct {
	context func() context.Context
	onError func(error)
	stop    chan struct{}
	done    chan struct{}
}

var (
	_ adapter.LifecycleService  = (*Meter)(nil)
	_ adapter.ConnectionTracker = (*Meter)(nil)
)

// NewMeter is the meter of one core; instance gives its context, there from the start on.
func NewMeter(instance func() context.Context, onError func(error)) *Meter {
	return &Meter{context: instance, onError: onError}
}

func (m *Meter) Name() string { return "panel meter" }

func (m *Meter) Start(stage adapter.StartStage, _ *adapter.Scope) error {
	if stage == adapter.StartStatePostStart {
		pages.Lock()
		pages.owner = m
		pages.Unlock()
		if err := SyncPage(); err != nil && m.onError != nil {
			m.onError(err) // the servers run without the pages
		}
		return nil
	}
	if stage != adapter.StartStateInitialize {
		return nil
	}
	router := service.FromContext[adapter.Router](m.context())
	if router == nil {
		return nil
	}
	router.AppendTracker(m) // before any inbound listens
	m.stop, m.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(m.done)
		ticker := time.NewTicker(flushInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				m.flush()
			case <-m.stop:
				return
			}
		}
	}()
	return nil
}

func (m *Meter) flush() {
	if err := Flush(); err != nil && m.onError != nil {
		m.onError(err)
	}
}

func (m *Meter) Close() error {
	if m.stop == nil {
		return nil
	}
	close(m.stop)
	<-m.done
	m.stop = nil
	m.flush()
	pages.Lock()
	owner := pages.owner == m
	pages.Unlock()
	if owner {
		closePage()
	}
	return nil
}

func counterFor(metadata adapter.InboundContext) *counter {
	if metadata.User == "" || metadata.User == ReservedName && strings.HasPrefix(metadata.Inbound, SharedPrefix) ||
		!strings.HasPrefix(metadata.Inbound, InboundPrefix) && !strings.HasPrefix(metadata.Inbound, SharedPrefix) {
		return nil
	}
	return counterOf(metadata.User)
}

func (m *Meter) RoutedConnection(_ context.Context, conn net.Conn, metadata adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) net.Conn {
	c := counterFor(metadata)
	if c == nil {
		return conn
	}
	return bufio.NewInt64CounterConn(conn, []*atomic.Int64{&c.up}, []*atomic.Int64{&c.down})
}

func (m *Meter) RoutedPacketConnection(_ context.Context, conn N.PacketConn, metadata adapter.InboundContext, _ adapter.Rule, outbound adapter.Outbound) N.PacketConn {
	conn = guardPackets(conn, metadata, outbound)
	c := counterFor(metadata)
	if c == nil {
		return conn
	}
	return bufio.NewInt64CounterPacketConn(conn, []*atomic.Int64{&c.up}, nil, []*atomic.Int64{&c.down}, nil)
}

func (m *Meter) RoutedFlow(_ context.Context, metadata adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) tun.FlowTracker {
	c := counterFor(metadata)
	if c == nil {
		return nil
	}
	return flowMeter{c}
}

type flowMeter struct{ c *counter }

func (f flowMeter) AttachFlow(tun.FlowHandle)     {}
func (f flowMeter) CountForward(n int)            { f.c.up.Add(int64(n)) }
func (f flowMeter) CountReverse(n int)            { f.c.down.Add(int64(n)) }
func (f flowMeter) FlowEstablished()              {}
func (f flowMeter) CloseFlow(tun.FlowCloseReason) {}
