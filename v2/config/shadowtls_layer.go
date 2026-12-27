package config

import (
	"bytes"
	"encoding/json"

	C "github.com/sagernet/sing-box/constant"
)

// hideShadowTLSLayers marks as hidden (§hide§) every ShadowTLS outbound another outbound or
// endpoint of the profile dials through. A ShadowTLS server hands every connection to the one
// service behind it, whatever the destination, so such a layer is never a proxy of its own:
// listed as one it always failed its test, doubled the list of proxies, and the auto groups and
// keep top spent their tests and connections on it. References follow the renaming.
func hideShadowTLSLayers(content []byte) ([]byte, error) {
	var tree map[string]any
	decoder := json.NewDecoder(bytes.NewReader(content))
	decoder.UseNumber() // numbers go back as they came
	if err := decoder.Decode(&tree); err != nil {
		return nil, err
	}
	tags, shadowTLS, detours := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, key := range []string{"outbounds", "endpoints"} {
		list, _ := tree[key].([]any)
		for _, item := range list {
			object, _ := item.(map[string]any)
			tag, _ := object["tag"].(string)
			tags[tag] = true
			if object["type"] == C.TypeShadowTLS && isUserProxy(tag, C.TypeShadowTLS) {
				shadowTLS[tag] = true
			}
			if detour := referenceTag(object["detour"]); detour != "" {
				detours[detour] = true
			}
		}
	}
	rename := map[string]string{}
	for tag := range shadowTLS {
		if hidden := tag + " §hide§"; detours[tag] && !tags[hidden] {
			rename[tag] = hidden
		}
	}
	if len(rename) == 0 {
		return content, nil
	}
	renameReferences(tree, rename)
	return json.Marshal(tree)
}
