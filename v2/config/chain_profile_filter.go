package config

// ChainProfileFilter is which proxies of its profile a chain hop runs (ChainProfileOptions.Filter): the
// settings a main profile has for it, with their names and meaning (HiddifyOptions), for the hop alone.
// The tags are those of the hop's profile.
type ChainProfileFilter struct {
	KeepTop            int      `json:"keep-top,omitempty"`
	KeepTopMax         int      `json:"keep-top-max,omitempty"`
	KeepTopQuick       bool     `json:"keep-top-quick,omitempty"`
	KeepTopFirstFound  bool     `json:"keep-top-first-found,omitempty"`
	KeepTopCountries   []string `json:"keep-top-countries,omitempty"`
	KeepTopSameCountry bool     `json:"keep-top-same-country,omitempty"`
	KeepTopProtocols   []string `json:"keep-top-protocols,omitempty"`
	KeepTopTransports  []string `json:"keep-top-transports,omitempty"`
	KeepTopSecurity    []string `json:"keep-top-security,omitempty"`
	KeepTopPorts       []int    `json:"keep-top-ports,omitempty"`
	KeepTopMaxPing     int      `json:"keep-top-max-ping,omitempty"`
	KeepTopPinned      []string `json:"keep-top-pinned,omitempty"`
	KeepTags           []string `json:"keep-tags,omitempty"`
	KeepNames          []string `json:"keep-names,omitempty"`
	DropNames          []string `json:"drop-names,omitempty"`
	KeepProtocols      []string `json:"keep-protocols,omitempty"`
	DropProtocols      []string `json:"drop-protocols,omitempty"`
	KeepCountries      []string `json:"keep-countries,omitempty"`
	DropCountries      []string `json:"drop-countries,omitempty"`
	DropInsecure       bool     `json:"drop-insecure,omitempty"`
	DropDuplicates     bool     `json:"drop-duplicates,omitempty"`
}

// over is hopt with the filter in place of the main profile's.
func (f *ChainProfileFilter) over(hopt *HiddifyOptions) HiddifyOptions {
	options := *hopt
	options.KeepTop, options.KeepTopQuick, options.KeepTopFirstFound = f.KeepTop, f.KeepTopQuick, f.KeepTopFirstFound
	options.KeepTopMax = f.KeepTopMax
	options.KeepTopCountries, options.KeepTopSameCountry = f.KeepTopCountries, f.KeepTopSameCountry
	options.KeepTopProtocols, options.KeepTopTransports = f.KeepTopProtocols, f.KeepTopTransports
	options.KeepTopSecurity, options.KeepTopMaxPing = f.KeepTopSecurity, f.KeepTopMaxPing
	options.KeepTopPorts = f.KeepTopPorts
	options.KeepTopPinned, options.KeepTags = f.KeepTopPinned, f.KeepTags
	options.KeepNames, options.DropNames = f.KeepNames, f.DropNames
	options.KeepProtocols, options.DropProtocols = f.KeepProtocols, f.DropProtocols
	options.KeepCountries, options.DropCountries = f.KeepCountries, f.DropCountries
	options.DropInsecure, options.DropDuplicates = f.DropInsecure, f.DropDuplicates
	return options
}
