package config

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/sagernet/sing-box/option"
)

// A profile's filter: rules the user sets on a profile that pick which of its proxies run. The
// core applies them each time it builds the config, so they hold through every subscription
// update. A proxy runs when its name matches one of keep-names (when set), matches none of
// drop-names, is of one of keep-protocols (when set) and of none of drop-protocols, has the flag
// of one of keep-countries in its name (when set) and none of drop-countries, is secure
// (with drop-insecure) and is not the same as one before it (with drop-duplicates). A proxy a
// running one goes through (its detour) runs too (KeepOnlyProxies), only for that: no group picks it
// (HelperProxies).

// HasProxyFilter reports whether hopt sets any rule of the filter.
func HasProxyFilter(hopt *HiddifyOptions) bool {
	return len(namePatterns(hopt.KeepNames)) > 0 || len(namePatterns(hopt.DropNames)) > 0 ||
		len(lowerSet(hopt.KeepProtocols)) > 0 || len(lowerSet(hopt.DropProtocols)) > 0 ||
		len(countrySet(hopt.KeepCountries)) > 0 || len(countrySet(hopt.DropCountries)) > 0 ||
		hopt.DropInsecure || hopt.DropDuplicates
}

// FilteredProxies are the profile's proxies (UserProxyTags) the filter of hopt lets run. It is
// nil when hopt sets no rule, and empty when the rules leave none: the caller then runs them all,
// as a profile whose proxies all changed must not run none.
func FilteredProxies(ctx context.Context, input *option.Options, hopt *HiddifyOptions) map[string]bool {
	if !HasProxyFilter(hopt) {
		return nil
	}
	keepNames, dropNames := namePatterns(hopt.KeepNames), namePatterns(hopt.DropNames)
	keepProtocols, dropProtocols := lowerSet(hopt.KeepProtocols), lowerSet(hopt.DropProtocols)
	keepCountries, dropCountries := countrySet(hopt.KeepCountries), countrySet(hopt.DropCountries)
	names := proxyNames(ctx)
	seen := make(map[[sha256.Size]byte]bool)
	keep := make(map[string]bool)
	consider := func(tag, typ string, options any, content func() ([]byte, error)) {
		if !isUserProxy(tag, typ) {
			return
		}
		name := ProxyDisplayName(names.Of(tag))
		if len(keepNames) > 0 && !matchesAny(keepNames, name) {
			return
		}
		if matchesAny(dropNames, name) || dropProtocols[strings.ToLower(typ)] {
			return
		}
		if len(keepProtocols) > 0 && !keepProtocols[strings.ToLower(typ)] {
			return
		}
		country := countryFromName(names.Of(tag))
		if len(keepCountries) > 0 && !keepCountries[country] || dropCountries[country] {
			return
		}
		if hopt.DropInsecure && option.InsecureReason(options) != "" {
			return
		}
		if hopt.DropDuplicates {
			if sum, ok := proxySum(content); ok {
				if seen[sum] {
					return
				}
				seen[sum] = true
			}
		}
		keep[tag] = true
	}
	for i := range input.Outbounds {
		out := &input.Outbounds[i]
		if !isDNSOutbound(*out) {
			consider(out.Tag, out.Type, out.Options, func() ([]byte, error) { return out.MarshalJSONContext(ctx) })
		}
	}
	for i := range input.Endpoints {
		end := &input.Endpoints[i]
		consider(end.Tag, end.Type, end.Options, func() ([]byte, error) { return end.MarshalJSONContext(ctx) })
	}
	return keep
}

// ProxyDisplayName is the name the app shows for a proxy's tag: the part before "§" (a numbered
// "name § 3", a hidden or default mark), without spaces around it.
func ProxyDisplayName(tag string) string {
	name, _, _ := strings.Cut(tag, "§")
	return strings.TrimSpace(name)
}

// namePattern matches a proxy's name, without case: as a regular expression, or, when the
// pattern is not a valid one ("[VIP"), as plain text it contains.
type namePattern struct {
	re   *regexp.Regexp
	text string
}

func namePatterns(patterns []string) []namePattern {
	var out []namePattern
	for _, pattern := range patterns {
		if pattern = strings.TrimSpace(pattern); pattern == "" {
			continue
		}
		if re, err := regexp.Compile("(?i)" + pattern); err == nil {
			out = append(out, namePattern{re: re})
		} else {
			out = append(out, namePattern{text: strings.ToLower(pattern)})
		}
	}
	return out
}

func matchesAny(patterns []namePattern, name string) bool {
	for _, pattern := range patterns {
		if pattern.re != nil && pattern.re.MatchString(name) ||
			pattern.re == nil && strings.Contains(strings.ToLower(name), pattern.text) {
			return true
		}
	}
	return false
}

// countrySet is the two-letter codes of values, in upper case.
func countrySet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		if value = strings.ToUpper(strings.TrimSpace(value)); len(value) == 2 {
			set[value] = true
		}
	}
	return set
}

// countryFromName is the country code of the first flag in name ("🇩🇪 Berlin" is DE), "" when it
// has none. A flag is two regional indicator symbols, one for each letter of the code. The
// filter runs before any proxy is tested, so the flag is all it knows of where a proxy is.
func countryFromName(name string) string {
	const a, z = 0x1F1E6, 0x1F1FF
	var first rune
	for _, r := range name {
		if r < a || r > z {
			first = 0
			continue
		}
		if first == 0 {
			first = r
			continue
		}
		return string([]rune{'A' + first - a, 'A' + r - a})
	}
	return ""
}

// proxySum is a hash of a proxy's options but its tag: two proxies with the same sum are the same
// server, protocol, credentials and detour under two names.
func proxySum(content func() ([]byte, error)) ([sha256.Size]byte, bool) {
	raw, err := content()
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	var object map[string]any
	if json.Unmarshal(raw, &object) != nil {
		return [sha256.Size]byte{}, false
	}
	delete(object, "tag")
	canonical, err := json.Marshal(object) // encoding/json sorts the keys
	if err != nil {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(canonical), true
}
