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
  so searching the binary for text does not find it. That is no protection from someone who reads this
  code: the key is in every official build. Never print the scrambled form either.
- Optional decryption password: a wrap of the content key under argon2id (t=2, 19 MiB), 64 more
  bytes (a 97-byte header). Only this password turns the config back into plain text. Without it nothing can.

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

## In the app

- **Full**: the profile runs; there is no Edit, its config is never shown, shared or logged.
- **Fields**: the editor opens; encrypted values show as "Encrypted" with Replace.
- **Encrypted subscription link**: the link is never shown; sharing gives the encrypted text as it
  was pasted. With an encrypted body as well, the profile is fully protected.
- Profile menu → "Unlock with password" turns it into a normal profile with the decryption
  password.
- While an encrypted profile runs, the core writes no `current-config.json` (an old one is
  removed), no debug dump, no config in the last start request, no sing-box log file, and replaces
  its secrets with `***` in the log lines it sends and in proxy errors. `GenerateConfig` refuses
  it.

## Command line

```sh
HiddifyCli config encrypt --mode fields -p DECRYPTION_PASSWORD < config.json > enc.json
HiddifyCli config encrypt --mode full < config.json
HiddifyCli config encrypt --mode open -p OPENING_PASSWORD < config.json   # or < link.txt
HiddifyCli encodify decode -p OPENING_PASSWORD < text.txt                   # opens it too
HiddifyCli config decrypt -p DECRYPTION_PASSWORD < enc.json
HiddifyCli config pubkey
HiddifyCli config keygen          # a new key pair, for a fork or for tests
```
