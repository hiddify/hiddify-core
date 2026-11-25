package killswitch

// guid is a Windows GUID, laid out as windows.GUID.
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// The WFP types and values below follow fwptypes.h and fwpmtypes.h, laid out for 64-bit Windows
// (as in wireguard-windows' tunnel/firewall, MIT). A 32-bit build has no rule (see unsupported.go).
// They build everywhere, so a test checks the layout on any 64-bit system.

type fwpmDisplayData0 struct {
	name        *uint16
	description *uint16
}

type fwpByteBlob struct {
	size uint32
	data *uint8
}

type fwpValue0 struct {
	kind  uint32
	value uintptr
}

type fwpmFilterCondition0 struct {
	fieldKey       guid
	matchType      uint32
	conditionValue fwpValue0
}

type fwpmAction0 struct {
	kind       uint32
	filterType guid
}

type fwpmFilter0 struct {
	filterKey           guid
	displayData         fwpmDisplayData0
	flags               uint32
	providerKey         *guid
	providerData        fwpByteBlob
	layerKey            guid
	subLayerKey         guid
	weight              fwpValue0
	numFilterConditions uint32
	filterCondition     *fwpmFilterCondition0
	action              fwpmAction0
	_                   [4]byte
	providerContextKey  guid
	reserved            *guid
	filterID            uint64
	effectiveWeight     fwpValue0
}

type fwpmProvider0 struct {
	providerKey  guid
	displayData  fwpmDisplayData0
	flags        uint32
	providerData fwpByteBlob
	serviceName  *uint16
}

type fwpmSublayer0 struct {
	subLayerKey  guid
	displayData  fwpmDisplayData0
	flags        uint32
	providerKey  *guid
	providerData fwpByteBlob
	weight       uint16
}

type fwpV4AddrAndMask struct {
	addr uint32
	mask uint32
}

type fwpV6AddrAndMask struct {
	addr         [16]byte
	prefixLength uint8
}

const (
	fwpUint8       = 1
	fwpUint16      = 2
	fwpUint32      = 3
	fwpByteBlobTyp = 12
	fwpV4AddrMask  = 0x100
	fwpV6AddrMask  = 0x101

	fwpMatchEqual       = 0
	fwpMatchFlagsAllSet = 6

	fwpActionBlock  = 0x1001
	fwpActionPermit = 0x1002

	fwpConditionFlagIsLoopback = 0x1

	fwpmProviderFlagPersistent = 0x1
	fwpmSublayerFlagPersistent = 0x1
	fwpmFilterFlagPersistent   = 0x1

	rpcCAuthnDefault = 0xFFFFFFFF

	fwpErrFilterNotFound   = 0x80320003
	fwpErrProviderNotFound = 0x80320005
	fwpErrSublayerNotFound = 0x80320007
)

var (
	layerConnectV4 = guid{Data1: 0xc38d57d1, Data2: 0x05a7, Data3: 0x4c33, Data4: [8]byte{0x90, 0x4f, 0x7f, 0xbc, 0xee, 0xe6, 0x0e, 0x82}}
	layerConnectV6 = guid{Data1: 0x4a72393b, Data2: 0x319f, Data3: 0x44bc, Data4: [8]byte{0x84, 0xc3, 0xba, 0x54, 0xdc, 0xb3, 0xb6, 0xb4}}
	layerReceiveV4 = guid{Data1: 0xe1cd9fe7, Data2: 0xf4b5, Data3: 0x4273, Data4: [8]byte{0x96, 0xc0, 0x59, 0x2e, 0x48, 0x7b, 0x86, 0x50}}
	layerReceiveV6 = guid{Data1: 0xa3b42c97, Data2: 0x9f04, Data3: 0x4672, Data4: [8]byte{0xb8, 0x7e, 0xce, 0xe9, 0xc4, 0x83, 0x25, 0x7f}}

	conditionFlags         = guid{Data1: 0x632ce23b, Data2: 0x5167, Data3: 0x435c, Data4: [8]byte{0x86, 0xd7, 0xe9, 0x03, 0x68, 0x4a, 0xa8, 0x0c}}
	conditionAppID         = guid{Data1: 0xd78e1e87, Data2: 0x8644, Data3: 0x4ea5, Data4: [8]byte{0x94, 0x37, 0xd8, 0x09, 0xec, 0xef, 0xc9, 0x71}}
	conditionProtocol      = guid{Data1: 0x3971ef2b, Data2: 0x623e, Data3: 0x4f9a, Data4: [8]byte{0x8c, 0xb1, 0x6e, 0x79, 0xb8, 0x06, 0xb9, 0xa7}}
	conditionLocalPort     = guid{Data1: 0x0c1ba1af, Data2: 0x5765, Data3: 0x453f, Data4: [8]byte{0xaf, 0x22, 0xa8, 0xf7, 0x91, 0xac, 0x77, 0x5b}}
	conditionRemotePort    = guid{Data1: 0xc35a604d, Data2: 0xd22b, Data3: 0x4e1a, Data4: [8]byte{0x91, 0xb4, 0x68, 0xf6, 0x74, 0xee, 0x67, 0x4b}}
	conditionLocalAddress  = guid{Data1: 0xd9ee00de, Data2: 0xc1ef, Data3: 0x4617, Data4: [8]byte{0xbf, 0xe3, 0xff, 0xd8, 0xf5, 0xa0, 0x89, 0x57}}
	conditionRemoteAddress = guid{Data1: 0xb235ae9a, Data2: 0x1d64, Data3: 0x49b8, Data4: [8]byte{0xa4, 0x4c, 0x5f, 0xf3, 0xd9, 0x09, 0x50, 0x45}}
	// the ICMP type is in the local port's field
	conditionICMPType = conditionLocalPort

	// the rule's own objects, the same in every version, so a release finds what any version set
	wfpProviderKey = guid{Data1: 0xda0d4148, Data2: 0x2c9b, Data3: 0x450f, Data4: [8]byte{0x93, 0xb4, 0x43, 0x26, 0xa2, 0xea, 0xb1, 0x4d}}
	wfpSublayerKey = guid{Data1: 0x50abd65a, Data2: 0xf40a, Data3: 0x4b4f, Data4: [8]byte{0x81, 0xed, 0x81, 0x05, 0x09, 0xbe, 0x0e, 0x43}}
	// filter n has this key with n in the last byte
	wfpFilterKeyBase = guid{Data1: 0x515db2ed, Data2: 0xbb42, Data3: 0x4d6e, Data4: [8]byte{0xb4, 0x7a, 0x56, 0x63, 0xe9, 0xcb, 0xa3, 0x00}}
)
