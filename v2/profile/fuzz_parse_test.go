package profile

import (
	"net/http"
	"testing"
)

// FuzzProfileParse feeds what a subscription server controls besides the body: the profile URL,
// the profile-* and subscription-userinfo headers, and the "#key: value" lines at the top of the
// body that stand in for headers. Parsing them must never panic.
//
//	go test -run '^$' -fuzz FuzzProfileParse -fuzztime 5m ./v2/profile
func FuzzProfileParse(f *testing.F) {
	f.Add("https://example.com/sub/user.yaml#name", "base64:bXkgcHJvZmlsZQ==", `attachment; filename="sub.txt"`,
		"12", "upload=1; download=2; total=1073741824; expire=1767225600", "https://example.com/support",
		"#profile-title: name\n#subscription-userinfo: upload=1; download=2\n//profile-update-interval: 6\nvless://x\n")
	f.Add("", "", "", "", "", "", "")
	f.Add("://%zz", "base64:!!", `filename="`, "-9223372036854775808", "total=1e400;expire=-1", "javascript:", "Iw==")
	f.Fuzz(func(t *testing.T, rawURL, title, disposition, interval, userinfo, webPage, content string) {
		headers := http.Header{}
		for key, value := range map[string]string{
			"Profile-Title":           title,
			"Content-Disposition":     disposition,
			"Profile-Update-Interval": interval,
			"Subscription-Userinfo":   userinfo,
			"Profile-Web-Page-Url":    webPage,
			"Support-Url":             webPage,
		} {
			if value != "" {
				headers.Set(key, value)
			}
		}
		(&ProfileEntity{Url: rawURL}).Parse(headers)

		// the headers a body carries go through the same Parse
		(&ProfileEntity{Url: rawURL}).Parse(parseHeadersFromContent(content))
	})
}
