package config

import (
	"testing"

	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

func TestCertificateStoreDefaultsToChrome(t *testing.T) {
	for choice, want := range map[string]string{
		"":                        C.CertificateStoreChrome,
		"unknown":                 C.CertificateStoreChrome,
		C.CertificateStoreNone:    C.CertificateStoreChrome,
		C.CertificateStoreChrome:  C.CertificateStoreChrome,
		C.CertificateStoreMozilla: C.CertificateStoreMozilla,
		C.CertificateStoreSystem:  C.CertificateStoreSystem,
	} {
		options := &option.Options{}
		hopt := DefaultHiddifyOptions()
		hopt.CertificateStore = choice
		setCertificateStore(options, &option.Options{}, hopt)
		if options.Certificate == nil || options.Certificate.Store != want {
			t.Errorf("store for %q = %+v, want %q", choice, options.Certificate, want)
		}
	}
}

func TestCertificateStoreKeepsFullConfigs(t *testing.T) {
	own := &option.CertificateOptions{Store: C.CertificateStoreSystem, Certificate: []string{"pem"}}
	hopt := DefaultHiddifyOptions()
	hopt.CertificateStore = C.CertificateStoreChrome

	hopt.EnableFullConfig = true
	options := &option.Options{}
	setCertificateStore(options, &option.Options{Certificate: own}, hopt)
	if options.Certificate != own {
		t.Errorf("full config: certificate = %+v, want the config's own", options.Certificate)
	}

	hopt.EnableFullConfig = false
	options = &option.Options{}
	setCertificateStore(options, &option.Options{Certificate: own}, hopt)
	if options.Certificate == nil || options.Certificate.Store != C.CertificateStoreChrome {
		t.Errorf("profile config: certificate = %+v, want the app's chrome store", options.Certificate)
	}
}
