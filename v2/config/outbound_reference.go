package config

// A reference to an outbound in a config's JSON is its tag, or an object with the tag and parameters
// ({"tag": "wg", "peer": "home"}, sing-box 1.15.0-beta.6).

// referenceTag is the tag of a reference, "" for anything else.
func referenceTag(field any) string {
	switch reference := field.(type) {
	case string:
		return reference
	case map[string]any:
		if _, isOutbound := reference["type"]; !isOutbound { // the top-level outbounds are objects with a tag too
			tag, _ := reference["tag"].(string)
			return tag
		}
	}
	return ""
}

// withReferenceTag is the reference with another tag, its parameters kept.
func withReferenceTag(field any, tag string) any {
	if reference, isObject := field.(map[string]any); isObject {
		reference["tag"] = tag
		return reference
	}
	return tag
}
