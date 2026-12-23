package hcore

import (
	"net"
	"testing"

	"github.com/sagernet/sing-box/option"
)

func TestFreeClashAPIPort(t *testing.T) {
	build := func(address string) *option.Options {
		return &option.Options{Experimental: &option.ExperimentalOptions{ClashAPI: &option.ClashAPIOptions{ExternalController: address}}}
	}
	other, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	taken := other.Addr().String()

	started := build(taken)
	freeClashAPIPort(started, false)
	used := started.Experimental.ClashAPI.ExternalController
	if used == taken {
		t.Fatal("kept a taken port")
	}
	own, err := net.Listen("tcp", used)
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()

	// a hot reload keeps the running core's address, also once the asked one is free again
	other.Close()
	reloaded := build(taken)
	freeClashAPIPort(reloaded, true)
	if got := reloaded.Experimental.ClashAPI.ExternalController; got != used {
		t.Fatalf("hot reload moved the API from %s to %s", used, got)
	}
	// a port changed in the settings is passed on
	changed := build("127.0.0.1:1")
	freeClashAPIPort(changed, true)
	if got := changed.Experimental.ClashAPI.ExternalController; got != "127.0.0.1:1" {
		t.Fatal(got)
	}
	// the next start goes back to the settings' port
	again := build(taken)
	freeClashAPIPort(again, false)
	if got := again.Experimental.ClashAPI.ExternalController; got != taken {
		t.Fatalf("a free port was not kept: %s", got)
	}
	freeClashAPIPort(&option.Options{}, false)
	freeClashAPIPort(build(""), false)
}
