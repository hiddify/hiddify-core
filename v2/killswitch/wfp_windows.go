//go:build windows && (amd64 || arm64)

package killswitch

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	fwpuclnt                     = windows.NewLazySystemDLL("fwpuclnt.dll")
	procFwpmEngineOpen0          = fwpuclnt.NewProc("FwpmEngineOpen0")
	procFwpmEngineClose0         = fwpuclnt.NewProc("FwpmEngineClose0")
	procFwpmTransactionBegin0    = fwpuclnt.NewProc("FwpmTransactionBegin0")
	procFwpmTransactionCommit0   = fwpuclnt.NewProc("FwpmTransactionCommit0")
	procFwpmTransactionAbort0    = fwpuclnt.NewProc("FwpmTransactionAbort0")
	procFwpmProviderAdd0         = fwpuclnt.NewProc("FwpmProviderAdd0")
	procFwpmProviderDeleteByKey0 = fwpuclnt.NewProc("FwpmProviderDeleteByKey0")
	procFwpmProviderGetByKey0    = fwpuclnt.NewProc("FwpmProviderGetByKey0")
	procFwpmSubLayerAdd0         = fwpuclnt.NewProc("FwpmSubLayerAdd0")
	procFwpmSubLayerDeleteByKey0 = fwpuclnt.NewProc("FwpmSubLayerDeleteByKey0")
	procFwpmSubLayerGetByKey0    = fwpuclnt.NewProc("FwpmSubLayerGetByKey0")
	procFwpmFilterAdd0           = fwpuclnt.NewProc("FwpmFilterAdd0")
	procFwpmFilterDeleteByKey0   = fwpuclnt.NewProc("FwpmFilterDeleteByKey0")
	procFwpmFilterGetByKey0      = fwpuclnt.NewProc("FwpmFilterGetByKey0")
	procFwpmFreeMemory0          = fwpuclnt.NewProc("FwpmFreeMemory0")
	procFwpmGetAppIdFromFileName = fwpuclnt.NewProc("FwpmGetAppIdFromFileName0")

	ntdll                      = windows.NewLazySystemDLL("ntdll.dll")
	procRtlDowncaseUnicodeChar = ntdll.NewProc("RtlDowncaseUnicodeChar")
)

// fwpCall calls a WFP function, whose result is a Win32 error code.
//
// The callers pass pointers to their own variables as uintptr. uintptrescapes puts those variables
// on the heap and keeps them alive for the call, as it does for LazyProc.Call: on the stack, which
// moves when it grows on the way to the call, WFP wrote to the old one, and an engine opened read
// as 0.
//
//go:uintptrescapes
func fwpCall(proc *windows.LazyProc, arguments ...uintptr) error {
	if err := proc.Find(); err != nil {
		return err
	}
	result, _, _ := proc.Call(arguments...)
	return wfpResult(result)
}

func wfpFilterKey(index int) guid {
	key := wfpFilterKeyBase
	key.Data4[7] = byte(index)
	return key
}

type wfpBackend struct{}

func platformBackend() backend { return wfpBackend{} }

// engine opens a session that is not dynamic: what it adds stays when it closes.
func openEngine() (uintptr, error) {
	var engine uintptr
	err := fwpCall(procFwpmEngineOpen0, 0, rpcCAuthnDefault, 0, 0, uintptr(unsafe.Pointer(&engine)))
	if err != nil {
		return 0, fmt.Errorf("open the Windows filtering engine: %w", err)
	}
	return engine, nil
}

// transaction runs operation in one WFP transaction: the rule changes whole or not at all.
func transaction(engine uintptr, operation func() error) error {
	if err := fwpCall(procFwpmTransactionBegin0, engine, 0); err != nil {
		return fmt.Errorf("begin a firewall transaction: %w", err)
	}
	if err := operation(); err != nil {
		_ = fwpCall(procFwpmTransactionAbort0, engine)
		return err
	}
	if err := fwpCall(procFwpmTransactionCommit0, engine); err != nil {
		_ = fwpCall(procFwpmTransactionAbort0, engine)
		return fmt.Errorf("commit a firewall transaction: %w", err)
	}
	return nil
}

func (wfpBackend) engage(options Options, _ *State) error {
	filters, err := wfpFilters(options)
	if err != nil {
		return err
	}
	executable := options.Executable
	if executable == "" {
		if executable, err = os.Executable(); err != nil {
			return err
		}
	}
	appID, err := appIDOf(executable)
	if err != nil {
		return fmt.Errorf("the application ID of %s: %w", executable, err)
	}
	defer fwpCall(procFwpmFreeMemory0, uintptr(unsafe.Pointer(&appID)))
	appIDs := []*fwpByteBlob{appID}
	if lower := lowercaseAppID(appID); lower != nil {
		appIDs = append(appIDs, lower)
	}
	engine, err := openEngine()
	if err != nil {
		return err
	}
	defer fwpCall(procFwpmEngineClose0, engine)
	// the filters set before are replaced in the same transaction, so the rule never lapses
	return transaction(engine, func() error {
		if err := deleteFilters(engine); err != nil {
			return err
		}
		if err := ensureProviderAndSublayer(engine); err != nil {
			return err
		}
		for index, filter := range filters {
			if err := addFilter(engine, index, filter, appIDs); err != nil {
				return fmt.Errorf("add the filter %s: %w", filter, err)
			}
		}
		return nil
	})
}

func (wfpBackend) release(*State) error {
	engine, err := openEngine()
	if err != nil {
		return err
	}
	defer fwpCall(procFwpmEngineClose0, engine)
	return transaction(engine, func() error {
		if err := deleteFilters(engine); err != nil {
			return err
		}
		if found, err := objectExists(procFwpmSubLayerGetByKey0, engine, &wfpSublayerKey, fwpErrSublayerNotFound); err != nil {
			return err
		} else if found {
			if err := fwpCall(procFwpmSubLayerDeleteByKey0, engine, uintptr(unsafe.Pointer(&wfpSublayerKey))); err != nil {
				return fmt.Errorf("delete the sublayer: %w", err)
			}
		}
		if found, err := objectExists(procFwpmProviderGetByKey0, engine, &wfpProviderKey, fwpErrProviderNotFound); err != nil || !found {
			return err
		}
		if err := fwpCall(procFwpmProviderDeleteByKey0, engine, uintptr(unsafe.Pointer(&wfpProviderKey))); err != nil {
			return fmt.Errorf("delete the provider: %w", err)
		}
		return nil
	})
}

// active is whether a filter of the rule is in place: the rule is set whole or not at all.
func (wfpBackend) active() (bool, error) {
	engine, err := openEngine()
	if err != nil {
		return false, err
	}
	defer fwpCall(procFwpmEngineClose0, engine)
	for index := 0; index < wfpMaxFilters; index++ {
		key := wfpFilterKey(index)
		found, err := objectExists(procFwpmFilterGetByKey0, engine, &key, fwpErrFilterNotFound)
		if err != nil || found {
			return found, err
		}
	}
	return false, nil
}

// objectExists gets an object by its key and frees it: whether it exists.
func objectExists(get *windows.LazyProc, engine uintptr, key *guid, notFound uint32) (bool, error) {
	var object uintptr
	err := fwpCall(get, engine, uintptr(unsafe.Pointer(key)), uintptr(unsafe.Pointer(&object)))
	if errors.Is(err, syscall.Errno(notFound)) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%s: %w", get.Name, err)
	}
	_ = fwpCall(procFwpmFreeMemory0, uintptr(unsafe.Pointer(&object)))
	return true, nil
}

// deleteFilters deletes every filter key the rule may use. Each is looked up first: a call that
// fails inside a transaction is better avoided than ignored.
func deleteFilters(engine uintptr) error {
	for index := 0; index < wfpMaxFilters; index++ {
		key := wfpFilterKey(index)
		found, err := objectExists(procFwpmFilterGetByKey0, engine, &key, fwpErrFilterNotFound)
		if err != nil {
			return err
		}
		if !found {
			continue
		}
		if err := fwpCall(procFwpmFilterDeleteByKey0, engine, uintptr(unsafe.Pointer(&key))); err != nil {
			return fmt.Errorf("delete a filter: %w", err)
		}
	}
	return nil
}

func ensureProviderAndSublayer(engine uintptr) error {
	name := windows.StringToUTF16Ptr("Hiddify kill switch")
	description := windows.StringToUTF16Ptr("Blocks the traffic outside the Hiddify VPN while the kill switch is on")
	if found, err := objectExists(procFwpmProviderGetByKey0, engine, &wfpProviderKey, fwpErrProviderNotFound); err != nil {
		return err
	} else if !found {
		provider := fwpmProvider0{
			providerKey: wfpProviderKey,
			displayData: fwpmDisplayData0{name: name, description: description},
			flags:       fwpmProviderFlagPersistent,
		}
		err := fwpCall(procFwpmProviderAdd0, engine, uintptr(unsafe.Pointer(&provider)), 0)
		runtime.KeepAlive(provider)
		if err != nil {
			return fmt.Errorf("add the provider: %w", err)
		}
	}
	if found, err := objectExists(procFwpmSubLayerGetByKey0, engine, &wfpSublayerKey, fwpErrSublayerNotFound); err != nil || found {
		return err
	}
	sublayer := fwpmSublayer0{
		subLayerKey: wfpSublayerKey,
		displayData: fwpmDisplayData0{name: name, description: description},
		flags:       fwpmSublayerFlagPersistent,
		providerKey: &wfpProviderKey,
		// evaluated first (see the top of wfp.go)
		weight: 0xffff,
	}
	err := fwpCall(procFwpmSubLayerAdd0, engine, uintptr(unsafe.Pointer(&sublayer)), 0)
	runtime.KeepAlive(sublayer)
	if err != nil {
		return fmt.Errorf("add the sublayer: %w", err)
	}
	return nil
}

// addFilter adds filter. Its application condition matches any of appIDs: WFP ORs the conditions
// on the same field.
func addFilter(engine uintptr, index int, filter wfpFilter, appIDs []*fwpByteBlob) error {
	var conditions []fwpmFilterCondition0
	// the values the conditions point to, kept alive until the call returns
	var v4 []*fwpV4AddrAndMask
	var v6 []*fwpV6AddrAndMask
	condition := func(field guid, match uint32, kind uint32, value uintptr) {
		conditions = append(conditions, fwpmFilterCondition0{fieldKey: field, matchType: match, conditionValue: fwpValue0{kind: kind, value: value}})
	}
	address := func(field guid, prefix netip.Prefix) {
		if prefix.Addr().Is4() {
			bytes := prefix.Masked().Addr().As4()
			value := &fwpV4AddrAndMask{
				addr: uint32(bytes[0])<<24 | uint32(bytes[1])<<16 | uint32(bytes[2])<<8 | uint32(bytes[3]),
				mask: ^uint32(0) << (32 - prefix.Bits()),
			}
			if prefix.Bits() == 0 {
				value.mask = 0
			}
			v4 = append(v4, value)
			condition(field, fwpMatchEqual, fwpV4AddrMask, uintptr(unsafe.Pointer(value)))
			return
		}
		value := &fwpV6AddrAndMask{addr: prefix.Masked().Addr().As16(), prefixLength: uint8(prefix.Bits())}
		v6 = append(v6, value)
		condition(field, fwpMatchEqual, fwpV6AddrMask, uintptr(unsafe.Pointer(value)))
	}
	if filter.loopback {
		condition(conditionFlags, fwpMatchFlagsAllSet, fwpUint32, fwpConditionFlagIsLoopback)
	}
	if filter.app {
		for _, appID := range appIDs {
			condition(conditionAppID, fwpMatchEqual, fwpByteBlobTyp, uintptr(unsafe.Pointer(appID)))
		}
	}
	if filter.protocol != 0 {
		condition(conditionProtocol, fwpMatchEqual, fwpUint8, uintptr(filter.protocol))
	}
	if filter.localPort != 0 {
		condition(conditionLocalPort, fwpMatchEqual, fwpUint16, uintptr(filter.localPort))
	}
	if filter.remotePort != 0 {
		condition(conditionRemotePort, fwpMatchEqual, fwpUint16, uintptr(filter.remotePort))
	}
	for _, icmpType := range filter.icmpTypes {
		condition(conditionICMPType, fwpMatchEqual, fwpUint16, uintptr(icmpType))
	}
	for _, prefix := range filter.local {
		address(conditionLocalAddress, prefix)
	}
	for _, prefix := range filter.remote {
		address(conditionRemoteAddress, prefix)
	}
	action := uint32(fwpActionBlock)
	if filter.permit {
		action = fwpActionPermit
	}
	object := fwpmFilter0{
		filterKey: wfpFilterKey(index),
		displayData: fwpmDisplayData0{
			name:        windows.StringToUTF16Ptr("Hiddify kill switch: " + filter.name),
			description: windows.StringToUTF16Ptr(filter.String()),
		},
		flags:               fwpmFilterFlagPersistent,
		providerKey:         &wfpProviderKey,
		layerKey:            [...]guid{layerConnectV4, layerConnectV6, layerReceiveV4, layerReceiveV6}[filter.layer],
		subLayerKey:         wfpSublayerKey,
		weight:              fwpValue0{kind: fwpUint8, value: uintptr(filter.weight())},
		numFilterConditions: uint32(len(conditions)),
		action:              fwpmAction0{kind: action},
	}
	if len(conditions) > 0 {
		object.filterCondition = &conditions[0]
	}
	var id uint64
	err := fwpCall(procFwpmFilterAdd0, engine, uintptr(unsafe.Pointer(&object)), 0, uintptr(unsafe.Pointer(&id)))
	runtime.KeepAlive(object)
	runtime.KeepAlive(conditions)
	runtime.KeepAlive(v4)
	runtime.KeepAlive(v6)
	runtime.KeepAlive(appIDs)
	return err
}

// appIDOf is the WFP application ID of the program at path: the connections of the core, which runs
// in the service's process, pass by it. It names the file, so it holds for every later process of
// the same program.
func appIDOf(path string) (*fwpByteBlob, error) {
	pathPointer, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	var appID *fwpByteBlob
	if err := fwpCall(procFwpmGetAppIdFromFileName, uintptr(unsafe.Pointer(pathPointer)), uintptr(unsafe.Pointer(&appID))); err != nil {
		return nil, err
	}
	return appID, nil
}

// lowercaseAppID is a copy of appID lowercased with the system's own case table, or nil when that
// changes nothing. WFP can keep capitals (Cyrillic ones were seen) in FwpmGetAppIdFromFileName but
// lowercase them in ALE_APP_ID at connect time, and the condition compares the blobs byte for
// byte; as this may differ between Windows versions, the filters match both forms.
func lowercaseAppID(appID *fwpByteBlob) *fwpByteBlob {
	if appID == nil || appID.data == nil || appID.size < 2 || appID.size%2 != 0 || procRtlDowncaseUnicodeChar.Find() != nil {
		return nil
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(appID.data)), appID.size/2)
	lower := make([]uint16, len(units))
	changed := false
	for index, unit := range units {
		result, _, _ := procRtlDowncaseUnicodeChar.Call(uintptr(unit))
		lower[index] = uint16(result)
		changed = changed || lower[index] != unit
	}
	if !changed {
		return nil
	}
	return &fwpByteBlob{size: appID.size, data: (*uint8)(unsafe.Pointer(&lower[0]))}
}
