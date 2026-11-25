package config

import (
	C "github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"
)

// setCertificateStore picks the root certificates the core's own TLS trusts: its outbounds, DoH and
// DoT, rule sets. A full config's own certificate block wins; else HiddifyOptions.CertificateStore.
func setCertificateStore(options *option.Options, input *option.Options, hopt *HiddifyOptions) {
	if hopt.EnableFullConfig && input.Certificate != nil {
		options.Certificate = input.Certificate
		return
	}
	options.Certificate = &option.CertificateOptions{Store: certificateStore(hopt.CertificateStore)}
}

// certificateStore is the sing-box store for the app's choice: Chrome's root list unless the user
// picked the system's store or Mozilla's. Chrome's list leaves out roots that vendors or states add
// to a device, which could otherwise issue a certificate for any server.
func certificateStore(choice string) string {
	switch choice {
	case C.CertificateStoreSystem, C.CertificateStoreMozilla:
		return choice
	default:
		return C.CertificateStoreChrome
	}
}
