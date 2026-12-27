//go:build linux

package killswitch

import (
	"fmt"

	"github.com/sagernet/nftables"
	"github.com/sagernet/nftables/binaryutil"
	"github.com/sagernet/nftables/expr"
	"golang.org/x/sys/unix"
)

type nftBackend struct{}

func platformBackend() backend { return nftBackend{} }

// engage replaces the table in one netlink batch, which the kernel applies whole or not at all: a
// table set again (new options, a service started again) never leaves a moment without the rule.
func (nftBackend) engage(options Options, _ *State) error {
	conn, err := nftables.New()
	if err != nil {
		return fmt.Errorf("open nftables: %w", err)
	}
	defer conn.CloseLasting()
	if existing, err := findTable(conn); err != nil {
		return err
	} else if existing != nil {
		conn.DelTable(existing)
	}
	table := conn.AddTable(&nftables.Table{Name: nftTable, Family: nftables.TableFamilyINet})
	hooks := map[string]*nftables.ChainHook{
		"output":      nftables.ChainHookOutput,
		"forward":     nftables.ChainHookForward,
		"postrouting": nftables.ChainHookPostrouting,
	}
	chains := make(map[string]*nftables.Chain)
	for _, chain := range nftChains {
		policy := nftables.ChainPolicyAccept
		if chain.drop {
			policy = nftables.ChainPolicyDrop
		}
		chains[chain.name] = conn.AddChain(&nftables.Chain{
			Name: chain.name, Table: table, Type: nftables.ChainTypeFilter,
			Hooknum: hooks[chain.name], Priority: nftables.ChainPriorityFilter, Policy: &policy,
		})
	}
	for _, rule := range nftRules(options) {
		conn.AddRule(&nftables.Rule{Table: table, Chain: chains[rule.chain], Exprs: nftExprs(rule)})
	}
	if err := conn.Flush(); err != nil {
		return fmt.Errorf("set the nftables rule: %w", err)
	}
	return nil
}

func (nftBackend) release(*State) error {
	conn, err := nftables.New()
	if err != nil {
		return fmt.Errorf("open nftables: %w", err)
	}
	defer conn.CloseLasting()
	table, err := findTable(conn)
	if err != nil || table == nil {
		return err
	}
	conn.DelTable(table)
	if err := conn.Flush(); err != nil {
		return fmt.Errorf("remove the nftables rule: %w", err)
	}
	return nil
}

func (nftBackend) active() (bool, error) {
	conn, err := nftables.New()
	if err != nil {
		return false, fmt.Errorf("open nftables: %w", err)
	}
	defer conn.CloseLasting()
	table, err := findTable(conn)
	return table != nil, err
}

func findTable(conn *nftables.Conn) (*nftables.Table, error) {
	tables, err := conn.ListTablesOfFamily(nftables.TableFamilyINet)
	if err != nil {
		return nil, fmt.Errorf("list nftables tables: %w", err)
	}
	for _, table := range tables {
		if table.Name == nftTable {
			return table, nil
		}
	}
	return nil, nil
}

// nftExprs is rule as nftables expressions: each match loads a field into register 1 and compares
// it, and the rule ends with its verdict.
func nftExprs(rule nftRule) []expr.Any {
	var exprs []expr.Any
	compare := func(load expr.Any, op expr.CmpOp, data []byte) {
		exprs = append(exprs, load, &expr.Cmp{Op: op, Register: 1, Data: data})
	}
	match := func(load expr.Any, data []byte) { compare(load, expr.CmpOpEq, data) }
	meta := func(key expr.MetaKey) expr.Any { return &expr.Meta{Key: key, Register: 1} }
	switch rule.family {
	case 4:
		match(meta(expr.MetaKeyNFPROTO), []byte{unix.NFPROTO_IPV4})
	case 6:
		match(meta(expr.MetaKeyNFPROTO), []byte{unix.NFPROTO_IPV6})
	}
	if rule.inInterface != "" {
		match(meta(expr.MetaKeyIIFNAME), interfaceName(rule.inInterface))
	}
	if rule.outInterface != "" {
		match(meta(expr.MetaKeyOIFNAME), interfaceName(rule.outInterface))
	}
	for _, name := range rule.notOutInterfaces {
		compare(meta(expr.MetaKeyOIFNAME), expr.CmpOpNeq, interfaceName(name))
	}
	if rule.mark != 0 {
		match(meta(expr.MetaKeyMARK), binaryutil.NativeEndian.PutUint32(rule.mark))
	}
	if rule.protocol != 0 {
		match(meta(expr.MetaKeyL4PROTO), []byte{rule.protocol})
	}
	transport := func(offset, length uint32) expr.Any {
		return &expr.Payload{DestRegister: 1, Base: expr.PayloadBaseTransportHeader, Offset: offset, Len: length}
	}
	if rule.sourcePort != 0 {
		match(transport(0, 2), binaryutil.BigEndian.PutUint16(rule.sourcePort))
	}
	if rule.destinationPort != 0 {
		match(transport(2, 2), binaryutil.BigEndian.PutUint16(rule.destinationPort))
	}
	if rule.protocol == protocolICMPv6 {
		match(transport(0, 1), []byte{rule.icmpType})
	}
	if rule.destination.IsValid() {
		// the destination address, masked to the prefix
		offset, length := uint32(16), uint32(4)
		if !rule.destination.Addr().Is4() {
			offset, length = 24, 16
		}
		network := rule.destination.Masked().Addr().AsSlice()
		mask := make([]byte, length)
		for bit := 0; bit < rule.destination.Bits(); bit++ {
			mask[bit/8] |= 0x80 >> (bit % 8)
		}
		exprs = append(exprs,
			&expr.Payload{DestRegister: 1, Base: expr.PayloadBaseNetworkHeader, Offset: offset, Len: length},
			&expr.Bitwise{SourceRegister: 1, DestRegister: 1, Len: length, Mask: mask, Xor: make([]byte, length)},
			&expr.Cmp{Op: expr.CmpOpEq, Register: 1, Data: network},
		)
	}
	verdict := expr.VerdictAccept
	if rule.drop {
		verdict = expr.VerdictDrop
	}
	return append(exprs, &expr.Verdict{Kind: verdict})
}

// interfaceName is name as the kernel compares it: IFNAMSIZ bytes, padded with zeros.
func interfaceName(name string) []byte {
	data := make([]byte, unix.IFNAMSIZ)
	copy(data, name)
	return data
}
