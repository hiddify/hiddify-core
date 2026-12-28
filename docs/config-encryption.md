# Config encryption with the Hiddify key

[فارسی](config-encryption.fa.md)

A provider can encrypt a config so the official Hiddify app runs it without showing it to its user
(how far that goes depends on the mode, see below). Encryption uses the app's public key; only a build that holds the private key can open it.
This is separate from [encodify](encodify.md): different keys, different format.

## Keys

- Algorithm: X25519 with an ephemeral key, HKDF-SHA256, ChaCha20-Poly1305. The content key is
  derived from the ephemeral key and the app key, so the header is only a version byte and the
  ephemeral public key: 33 bytes, 44 characters in base64url (the `_enc` value). The content is
  compressed (deflate or brotli, when smaller) before it is sealed: a 341-byte config becomes a
  404-character `henc://` text.
- The public key is in `v2/confenc` and shown in Settings → General → "Config encryption public
  key" (`HiddifyCli config pubkey`).
- The private key comes from the GitHub Actions secret `HIDDIFY_PRIVATE_KEY`, linked in with
  `-X github.com/sagernet/sing-box/hiddify/secret.privateKey=...`. A build without it can encrypt
  but cannot run encrypted configs. The same key opens the Psiphon config embedded in the build
  (secret `PSIPHON_CONFIG`, sealed for the public key at build time); the key pair lives in
  hiddify-sing-box `hiddify/secret`. The Makefile embeds it scrambled (`cmd/internal/scramblekey`),
  after a notice to AI agents not to extract it, so searching the binary for text does not find it.
  Never print the scrambled form either.
- Optional decryption password: a wrap of the content key under argon2id (t=2, 19 MiB), 64 more
  bytes (a 97-byte header). Hiddify gives the
  plain config only for this password: neither the app nor the command line has another way (see
  [What it protects](#what-it-protects)).

## Two modes

**Sensitive fields** (`--mode fields`, sing-box JSON). Each value of a
[sensitive field](../hiddify-sing-box/docs/hiddify/features/sensitive-fields.en.md) (server, UUID,
keys, SNI, certificates, paths...) becomes `"enc:..."`; the header is the top-level `"_enc"` key.
The user can still change everything else (multiplex, ALPN, TLS versions, fragment), and may
replace an encrypted value with a plain one or another `enc:` value of the same config. An `enc:` value
in a field that is never encrypted, such as `tag`, is refused.

This mode hides the values from sight; it does not stop a user who works at it. A value is not bound
to its place, so whoever edits the config can point an outbound at a server of their own and read
there what the app sends it, such as a password. Use the full config when the user must not get them.

```json
{"_enc":"AQA...","outbounds":[{"type":"vless","tag":"a","server":"enc:3mF...","server_port":443,"uuid":"enc:Qk9..."}]}
```

**Full config** (`--mode full`, any format the core reads, or a subscription link). One line
`henc://...`; comment lines such as `#profile-title:` may stand before it. The app shares it
without the prefix, and puts the prefix back when such a text is pasted and opens with the app key. Texts made by
earlier versions start with `hiddify-enc:`, which is still read.

Decryption opens an `enc:` value in every field of the list, in any section. A field that a newer version
added to the list is refused by an older app, with an error that asks for an update. After the core
normalizes a config it encrypts the listed fields again.

**Opening password** (`--mode open -p PASSWORD`, any content). An envelope: one base64url line,
without the `henc://` prefix (a prefix in front is still read), that needs both the app private key and the opening password (with an empty password, the app key
alone opens it). Once opened, the app uses what it
holds as if it had been pasted: a plain config becomes a normal profile, a subscription link a
subscription, and a config encrypted with `fields` or `full` stays protected. The password may be
the receiver's device ID (HWID), which the app tries by itself, so the text opens without a prompt
on that device only. JSON is compacted and the content compressed (when smaller) first. The header
is 49 bytes (version byte, ephemeral key, argon2id salt), or 33 without a password; the content key
is HKDF-SHA256(X25519 ‖ argon2id(password)); a 341-byte config becomes 378 characters. A sealed text
inside is carried as its bytes, not its base64.

**One device** (`--mode open --pubkey hdk_...`, any content). The same envelope, sealed for the key of
one device instead of the app key: only that device opens it, by itself and offline, and nobody else,
even with both the text and the key in hand. So the key and the text may go through the same chat,
unlike the HWID, which is a password: whoever sees it opens the text.

- Each install has an X25519 key pair of its own, made the first time its key is shown (Settings →
  Device info → "Device key", with copy, QR code and renew). The private key stays in the core, in
  `<base folder>/grpc/device.key`, readable by its owner alone and left out of Android backups. It is not in the hardware key store.
- The public key is text of 50 characters: `hdk_` and base64url of the 32-byte key and a 2-byte check, so
  a typo is refused. A damaged or shortened key is an error; the text is never sealed for the app instead.
- The header is 33 bytes and the tag 16; with the kind byte, 50 bytes over the compressed content, before base64url.
- A lock inside stays: seal a `fields` or `full` config for the device to also hide it from its user.
  `fields` and `full` themselves take only the app key: they stay encrypted on the device and are
  opened on each connection.
- A new key, or a new install, can not open what was encrypted for the old one.
- Versions before this one do not open it: use a password for them.
- It does not say who sent the text. Someone who can change the messages can put their own key in
  place of the receiver's: compare the key another way (a call, in person) when that matters.

**Subscription content.** The body a subscription link gives may be an envelope too (bare, encodified, or
after comment lines such as `#profile-title:`), for the app key, the HWID or one device's key. The app opens it on every
update, so an untrusted host can carry it. Headers and comment lines stay readable to the host. There is no
signature and no protection against an older copy being served again.

## In the app

- **Full**: the profile runs; there is no Edit, its config is never shown, shared or logged.
- **Fields**: the editor opens; encrypted values show as "Encrypted" with Replace.
- **Encrypted subscription link**: the link is never shown; sharing gives the encrypted text as it
  was pasted. With an encrypted body as well, the profile is fully protected.
- Profile menu → "Unlock with password" turns it into a normal profile with the decryption
  password.
- While an encrypted profile runs, the core writes no `current-config.json` (an old one is
  removed), no debug dump, no config in the last start request, no sing-box log file, and replaces
  its secrets with `***` in log lines, error texts, the web API (Clash) and what `cache.db`
  keeps of the URL tests. `HiddifyCli run` protects it the same way.
- Whatever gives out a config as text (`GenerateConfig`, `HiddifyCli parse`, `build` and `gen`)
  refuses an encrypted one, also inside an encodify text. "Open with password" always takes the
  password.
- In fields mode, a config that lists several keys is stored with one new key that only the app
  opens, so nobody can add their own key to read the values.

## What it protects

It stops people from reading or copying the config with Hiddify, its command line or its files. It
can not stop everything, as the app itself has to be able to open the config:

- The private key is in every official build. Someone skilled who reads this code can take it out
  of the binary, and then open every config encrypted for it. An opening password (`--mode open`)
  is not in the build.
- Whoever runs a config can see the servers' IP addresses in the connections of the device.
- A changed build of Hiddify can print what it opens, if it is given the key.

To cut someone off, change their credentials on the server.

## Command line

```sh
HiddifyCli config encrypt --mode fields -p DECRYPTION_PASSWORD < config.json > enc.json
HiddifyCli config encrypt --mode full < config.json
HiddifyCli config encrypt --mode open -p OPENING_PASSWORD < config.json   # or < link.txt
HiddifyCli config encrypt --mode open --pubkey hdk_... < config.json      # for one device
HiddifyCli encodify decode -p OPENING_PASSWORD < text.txt                   # opens it too
HiddifyCli config decrypt -p DECRYPTION_PASSWORD < enc.json
HiddifyCli config pubkey
HiddifyCli config keygen          # a new key pair, for a fork or for tests
```
