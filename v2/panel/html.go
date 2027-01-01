package panel

import (
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
)

// The page is made of plain strings: html/template would keep the exported methods of the whole
// core in the library (docs/small-core.md).

const pageStyle = `
:root{--bg:#f4f5fb;--card:#fff;--ink:#171a2b;--soft:#646a83;--line:#e6e8f2;--brand:#455fe9;--brand2:#7b5cf0;--tint:#eef0ff;--shadow:0 1px 2px #1a1f3d0d,0 12px 32px #1a1f3d14}
@media(prefers-color-scheme:dark){:root{--bg:#0e1017;--card:#181b26;--ink:#eef0fa;--soft:#9da3bd;--line:#282c3b;--brand:#8c9eff;--brand2:#b39dff;--tint:#232842;--shadow:none}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.55 system-ui,-apple-system,"Segoe UI",Roboto,Vazirmatn,Tahoma,sans-serif}
main{max-width:30rem;margin:0 auto;padding:2.2rem 1.1rem 3rem}
header{text-align:center;margin-bottom:1.5rem}
.face{width:4.4rem;height:4.4rem;border-radius:1.5rem;margin:0 auto 1rem;display:grid;place-items:center;color:#fff;font-size:1.9rem;font-weight:700;background:linear-gradient(135deg,#455fe9,#8a5cf0);box-shadow:0 10px 26px #455fe94d}
h1{font-size:1.55rem;line-height:1.25;margin:0 0 .3rem;letter-spacing:-.01em}h2{font-size:1.02rem;margin:0}p{margin:0;color:var(--soft)}
.card{background:var(--card);border:1px solid var(--line);border-radius:1.5rem;box-shadow:var(--shadow);margin-bottom:1rem;overflow:hidden}
.pad{padding:1.25rem}
.go{display:block;text-align:center;text-decoration:none;color:#fff;font-weight:650;font-size:1.06rem;padding:1rem;border-radius:1.05rem;background:linear-gradient(135deg,#455fe9,#7257ee);margin:1.1rem 0 .7rem}
.alt{width:100%;font:inherit;font-weight:600;color:var(--brand);background:var(--tint);border:0;border-radius:1.05rem;padding:.85rem;cursor:pointer}
.chips{display:flex;flex-wrap:wrap;gap:.4rem;margin-top:1rem}.chips span{font-size:.8rem;color:var(--soft);border:1px solid var(--line);border-radius:9rem;padding:.12rem .65rem}
.or{margin:1.7rem .3rem .7rem;font-size:.86rem;font-weight:600;color:var(--soft)}
summary{list-style:none;cursor:pointer;display:flex;align-items:center;gap:.9rem;padding:1.05rem 1.25rem}summary::-webkit-details-marker{display:none}
summary>i{flex:none;width:2.6rem;height:2.6rem;border-radius:.9rem;background:var(--tint);color:var(--brand);display:grid;place-items:center}
summary div{flex:1}summary p{font-size:.86rem;line-height:1.35}summary::after{content:"";width:.5rem;height:.5rem;border:solid var(--soft);border-width:0 2px 2px 0;transform:rotate(45deg);transition:transform .2s}details[open] summary::after{transform:rotate(225deg)}
.in{padding:0 1.25rem 1.25rem}
.row{display:flex;align-items:center;gap:.7rem;padding:.6rem 0;border-top:1px solid var(--line)}.row div{flex:1;min-width:0}
.row small{display:block;color:var(--soft);font-size:.78rem}.row code{font:600 .95rem ui-monospace,Menlo,Consolas,monospace;direction:ltr;unicode-bidi:isolate;word-break:break-all}
.copy{flex:none;font:inherit;font-size:.85rem;font-weight:600;color:var(--brand);background:var(--tint);border:0;border-radius:.75rem;padding:.42rem .8rem;cursor:pointer}
.tabs{display:flex;background:var(--bg);border-radius:.95rem;padding:.25rem;margin:1rem 0 .8rem}.tabs label{flex:1;text-align:center;font-size:.84rem;font-weight:600;color:var(--soft);padding:.42rem .2rem;border-radius:.75rem;cursor:pointer}
.in>input{position:absolute;opacity:0;pointer-events:none}.in>ol{display:none;margin:0;padding-inline-start:1.3rem;color:var(--ink)}ol li{margin:.4rem 0;padding-inline-start:.2rem}ol li::marker{color:var(--brand);font-weight:700}
.note{font-size:.84rem;background:var(--tint);border-radius:.95rem;padding:.7rem .9rem;margin-top:.9rem;color:var(--ink)}
.file{display:block;text-align:center;text-decoration:none;margin-top:.9rem}
footer{text-align:center;font-size:.82rem;padding:.6rem 1rem;color:var(--soft)}a:focus-visible,button:focus-visible,summary:focus-visible,input:focus-visible~.tabs{outline:3px solid #455fe966;outline-offset:2px}
`

// device is one of the systems the help is for.
type device struct{ id, name string }

var devices = []device{{"ios", "iPhone"}, {"android", "Android"}, {"windows", "Windows"}, {"mac", "Mac"}}

// thisDevice is the system of the browser, whose help is open first.
func (v *visit) thisDevice() string {
	for _, known := range []device{{"ios", "iPhone"}, {"ios", "iPad"}, {"android", "Android"}, {"windows", "Windows"}, {"mac", "Macintosh"}} {
		if strings.Contains(v.agent, known.name) {
			return known.id
		}
	}
	return "android"
}

func (v *visit) html() string {
	var b strings.Builder
	tr := func(english, farsi string) string {
		if v.persian {
			return farsi
		}
		return english
	}
	dir, lang := "ltr", "en"
	if v.persian {
		dir, lang = "rtl", "fa"
	}
	name := html.EscapeString(v.user.Name)
	initial := "•"
	for _, r := range v.user.Name {
		initial = html.EscapeString(strings.ToUpper(string(r)))
		break
	}
	address := v.page.link(v.host, v.user)
	attribute := html.EscapeString

	fmt.Fprintf(&b, `<!doctype html><html lang="%s" dir="%s"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>%s</title><style>%s`, lang, dir, name, pageStyle)
	for _, device := range devices { // the chosen tab and its steps, without a script
		for _, group := range []string{"k", "s"} {
			id := group + device.id
			fmt.Fprintf(&b, `#%s:checked~.tabs [for=%s]{background:var(--card);color:var(--ink);box-shadow:0 1px 4px #0002}#%s:checked~.%s{display:block}`, id, id, id, id)
		}
	}
	b.WriteString(`</style></head><body><main>`)

	fmt.Fprintf(&b, `<header><div class="face">%s</div><h1>%s</h1><p>%s</p></header>`, initial,
		fmt.Sprintf(tr("Hi %s, you’re invited", "سلام %s، دعوت شده‌اید"), name),
		tr("Connect in two taps with the Hiddify app.", "با اپ هیدیفای با دو لمس وصل شوید."))

	// one link with every server
	fmt.Fprintf(&b, `<section class="card pad"><h2>%s</h2><p>%s</p><a class="go" href="%s">%s</a><button class="alt" data-copy="%s">%s</button>`,
		tr("Hiddify app", "اپ هیدیفای"),
		tr("Adds everything at once and always picks what works best. It asks once to trust this server: accept.",
			"همه‌چیز را یک‌جا اضافه می‌کند و همیشه بهترین راه را انتخاب می‌کند. یک بار می‌پرسد که به این سرور اعتماد کنید؛ قبول کنید."),
		attribute("hiddify://import/"+address+"#"+url.PathEscape(v.user.Name)), tr("Open in Hiddify", "باز کردن در هیدیفای"),
		attribute(address), tr("Copy link", "کپی لینک"))
	b.WriteString(`<div class="chips">`)
	for _, server := range []struct {
		name string
		on   bool
	}{
		{"Hysteria2", v.page.Hysteria2Port > 0}, {"VLESS", v.page.VLESSPort > 0}, {"Shadowsocks", v.page.ShadowsocksPort > 0},
		{"IKEv2", v.page.IKEv2}, {"SOCKS", v.page.ProxyPort > 0 && v.local},
	} {
		if server.on {
			fmt.Fprintf(&b, `<span>%s</span>`, server.name)
		}
	}
	b.WriteString(`</div></section>`)

	row := func(label, value string) {
		fmt.Fprintf(&b, `<div class="row"><div><small>%s</small><code>%s</code></div><button class="copy" data-copy="%s">%s</button></div>`,
			label, html.EscapeString(value), attribute(value), tr("Copy", "کپی"))
	}
	open := func(icon, title, about string) {
		fmt.Fprintf(&b, `<details class="card"><summary><i>%s</i><div><h2>%s</h2><p>%s</p></div></summary><div class="in">`, icon, title, about)
	}
	// help shows the steps of one system at a time
	help := func(group string, steps map[string][]string) {
		for _, device := range devices {
			checked := ""
			if device.id == v.thisDevice() {
				checked = " checked"
			}
			fmt.Fprintf(&b, `<input type="radio" name="%s" id="%s%s"%s>`, group, group, device.id, checked)
		}
		b.WriteString(`<div class="tabs">`)
		for _, device := range devices {
			fmt.Fprintf(&b, `<label for="%s%s">%s</label>`, group, device.id, device.name)
		}
		b.WriteString(`</div>`)
		for _, device := range devices {
			fmt.Fprintf(&b, `<ol class="%s%s">`, group, device.id)
			for _, step := range steps[device.id] {
				fmt.Fprintf(&b, `<li>%s</li>`, step)
			}
			b.WriteString(`</ol>`)
		}
	}
	socks := v.page.ProxyPort > 0 && v.local
	if v.page.IKEv2 || socks {
		fmt.Fprintf(&b, `<p class="or">%s</p>`, tr("Without installing an app", "بدون نصب برنامه"))
	}
	if v.page.IKEv2 {
		open(`<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round"><path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="M9 12l2 2 4-4" stroke-linecap="round"/></svg>`,
			"IKEv2", tr("The VPN built into your device", "VPN داخلی خود دستگاه"))
		row(tr("Server and remote ID", "سرور و Remote ID"), v.host)
		row(tr("User name", "نام کاربری"), v.user.Name)
		row(tr("Password", "رمز عبور"), v.user.Password)
		fmt.Fprintf(&b, `<a class="alt file" href="%s/ca.crt">%s</a>`, attribute(v.path), tr("Download certificate", "دانلود گواهی"))
		help("k", map[string][]string{
			"ios": {
				tr("Download the certificate, then install it in Settings → General → VPN & Device Management.", "گواهی را دانلود و در <bdi>Settings → General → VPN & Device Management</bdi> نصب کنید."),
				tr("Turn it on in General → About → Certificate Trust Settings.", "در <bdi>General → About → Certificate Trust Settings</bdi> روشنش کنید."),
				tr("In General → VPN, add an IKEv2 VPN with the values above.", "در <bdi>General → VPN</bdi> یک VPN از نوع IKEv2 با مقدارهای بالا بسازید."),
			},
			"android": {
				tr("Download the certificate, then install it in Settings → Security → Install a certificate → CA certificate.", "گواهی را دانلود و در <bdi>Settings → Security → Install a certificate → CA certificate</bdi> نصب کنید."),
				tr("In Settings → VPN, add a VPN of type IKEv2/IPSec MSCHAPv2 and choose that certificate.", "در <bdi>Settings → VPN</bdi> یک VPN از نوع <bdi>IKEv2/IPSec MSCHAPv2</bdi> بسازید و همان گواهی را انتخاب کنید."),
				tr("Enter the values above and connect.", "مقدارهای بالا را وارد کنید و وصل شوید."),
			},
			"windows": {
				tr("Open the certificate → Install → Local Machine → Trusted Root Certification Authorities.", "گواهی را باز کنید: <bdi>Install → Local Machine → Trusted Root Certification Authorities</bdi>."),
				tr("In Settings → Network → VPN, add a VPN of type IKEv2, sign-in with user name and password.", "در <bdi>Settings → Network → VPN</bdi> یک VPN از نوع IKEv2 با نام کاربری و رمز بسازید."),
				tr("Enter the values above and connect.", "مقدارهای بالا را وارد کنید و وصل شوید."),
			},
			"mac": {
				tr("Open the certificate in Keychain Access and set it to Always Trust.", "گواهی را در <bdi>Keychain Access</bdi> باز کنید و روی <bdi>Always Trust</bdi> بگذارید."),
				tr("In System Settings → VPN, add an IKEv2 VPN.", "در <bdi>System Settings → VPN</bdi> یک VPN از نوع IKEv2 بسازید."),
				tr("Enter the values above and connect.", "مقدارهای بالا را وارد کنید و وصل شوید."),
			},
		})
		b.WriteString(`</div></details>`)
	}
	if socks {
		open(`<svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linejoin="round" stroke-linecap="round"><path d="M4 11l8-7 8 7v8a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1z"/><path d="M9 20v-6h6v6"/></svg>`,
			"SOCKS / HTTP", tr("A proxy for this network only", "پروکسی، فقط برای همین شبکه"))
		row(tr("Server", "سرور"), v.host)
		row(tr("Port", "پورت"), strconv.Itoa(int(v.page.ProxyPort)))
		row(tr("User name", "نام کاربری"), v.user.Name)
		row(tr("Password", "رمز عبور"), v.page.Certificates.SOCKSPassword(v.user))
		help("s", map[string][]string{
			"ios": {
				tr("In Settings → Wi-Fi, tap (i) beside this network.", "در <bdi>Settings → Wi-Fi</bdi> روی (i) کنار همین شبکه بزنید."),
				tr("Configure Proxy → Manual, turn on Authentication and enter the values above.", "<bdi>Configure Proxy → Manual</bdi> را بزنید، Authentication را روشن و مقدارهای بالا را وارد کنید."),
			},
			"android": {
				tr("Android’s Wi-Fi proxy takes no password. Use an app that has a SOCKS5 setting, such as Telegram.", "پروکسی وای‌فای اندروید رمز نمی‌گیرد. از برنامه‌ای که تنظیم SOCKS5 دارد، مثل تلگرام، استفاده کنید."),
			},
			"windows": {
				tr("In Settings → Network → Proxy, set up a manual proxy with the server and port.", "در <bdi>Settings → Network → Proxy</bdi> پروکسی دستی را با سرور و پورت بالا تنظیم کنید."),
				tr("Your browser asks for the user name and password.", "مرورگر نام کاربری و رمز را می‌پرسد."),
			},
			"mac": {
				tr("In System Settings → Network, open this network’s Details → Proxies.", "در <bdi>System Settings → Network</bdi> بخش <bdi>Details → Proxies</bdi> همین شبکه را باز کنید."),
				tr("Turn on SOCKS proxy and enter the values above.", "<bdi>SOCKS proxy</bdi> را روشن و مقدارهای بالا را وارد کنید."),
			},
		})
		fmt.Fprintf(&b, `<div class="note">%s</div></div></details>`,
			tr("This one is not encrypted: others on the same network may see what it carries.", "این یکی رمزنگاری ندارد: دیگران در همین شبکه شاید محتوایش را ببینند."))
	}
	fmt.Fprintf(&b, `<footer>%s</footer></main>`, tr("This page is only for you. It holds your password: do not forward it.", "این صفحه فقط برای شماست و رمزتان را دارد؛ آن را برای کسی نفرستید."))
	fmt.Fprintf(&b, `<script>document.addEventListener('click',function(e){var b=e.target.closest('[data-copy]');if(!b)return;var t=b.dataset.copy,d=function(){var o=b.textContent;if(o==='%s')return;b.textContent='%s';setTimeout(function(){b.textContent=o},1400)},f=function(){var a=document.createElement('textarea');a.value=t;a.style.position='fixed';a.style.opacity=0;document.body.appendChild(a);a.select();document.execCommand('copy');a.remove();d()};navigator.clipboard?navigator.clipboard.writeText(t).then(d,f):f()})</script></body></html>`,
		tr("Copied ✓", "کپی شد ✓"), tr("Copied ✓", "کپی شد ✓"))
	return b.String()
}
