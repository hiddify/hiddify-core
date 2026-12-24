package config

import "testing"

// The WARP hop's disable-connection-id reaches the MASQUE tunnel; it is off by default.
func TestChainWarpMasqueConnectionID(t *testing.T) {
	if chainWarpMasque(nil, "").DisableConnectionID || chainWarpMasque(&ChainWarpMasqueOptions{}, "").DisableConnectionID {
		t.Fatal("the connection ID is off by default")
	}
	if !chainWarpMasque(&ChainWarpMasqueOptions{DisableConnectionID: true}, "").DisableConnectionID {
		t.Fatal("disable-connection-id did not reach the tunnel")
	}
}
