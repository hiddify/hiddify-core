# Encodify: configs as text

[فارسی](encodify.fa.md)

Encodify writes a config, a proxy link or a subscription link as text that passes through SMS and
messengers: letters, words, sentences or invisible characters, in Persian, English, Russian or
Chinese. The app reads such text when
it is pasted and finds the method by itself. The idea comes from
[SudoLite/encodify](https://github.com/SudoLite/encodify); the format here is Hiddify's own, works
in Persian and English, and has no size limit but for `mini` (40 KB after compression).

Encodify hides text; it does not protect it. To keep a config from its user, use
[config encryption](config-encryption.md).

## How a text is made

1. Content that parses as JSON5 (comments, trailing commas) is written again as compact JSON.
2. It is compressed (deflate or brotli); the compressed bytes are kept only when they are smaller.
3. Optional light lock: a password, or the receiver's HWID, seeds a key that is XORed with the
   bytes (ChaCha20 keystream, key = SHA-256 of a 2-byte salt and the secret). It stops a casual
   reader, nothing more, and adds 2 bytes.
4. A frame: `flags(1) | salt(2, locked only) | body | check(3)`. The check is a hash of the content
   and the key, so a wrong method or a wrong password is never accepted. A `henc://` text
   (see [config encryption](config-encryption.md)) is carried as its raw bytes, not its base64.
5. Recovery: Reed-Solomon parity of about 5 % follows the frame (2 bytes per 40, in interleaved
   blocks of at most 230 bytes). A text with a wrong or mistyped word, a word that is not in the
   list, a changed letter, Arabic ي/ك, extra spaces or a letter whose case autocorrect changed
   still decodes. A missing word, or an added word that is in the list, shifts everything after it
   and cannot be repaired.
6. The bytes are written with one of the methods below.

## Methods

Sizes for a 341-byte VLESS config, in characters, recovery included. An SMS in the GSM alphabet
(plain English) holds 160 characters, or 153 per part of a long message; any other character
(Persian, invisible characters, look-alike letters) makes it a Unicode SMS of 70 characters, or 67
per part.

| Method | fa | en | ru | zh | SMS parts (fa / en / ru / zh) | What it looks like | Best for |
|---|---|---|---|---|---|---|---|
| `letters` (default) | 335 | 298 | 298 | 149 | 5 / 2 / 5 / 3 | Persian letters and digits (3 per 2 bytes); base64url; 64 Cyrillic letters (6 bits); 4096 Chinese characters (12 bits) | configs; the densest |
| `mini` | 316 | 321 | 325 | 307 | 5 / 3 / 5 / 5 | a Base62 code inside a short sentence, the user's own if given | short links |
| `compact` | 778 | 874 | 967 | 298 | 12 / 6 / 15 / 5 | a list of words, 12 bits each, from 4096 (two-character words in Chinese) | text read aloud or typed |
| `sentence` | 1139 | 1321 | 1311 | 447 | 17 / 9 / 20 / 7 | the same 4096 words inside sentence templates | text that should look natural |
| `stealth` | 7473 | 5109 | 5263 | 9974 | 112 / 77 / 79 / 149 | look-alike letters (in Chinese: full- or half-width punctuation and digits) inside a cover text | a few bytes only |
| `zwc` | 924 | 937 | 945 | 907 | 14 / 14 / 15 / 14 | invisible characters inside a cover text | messengers; SMS strips them |
| `compressed` | 331 | 331 | 331 | 331 | 3 / 3 / 3 / 3 | `gz://` or `zstd://` and base64url, whichever is shorter | apps and scripts that know the format; no lock, no recovery |

`stealth`, `zwc` and `mini` take a cover text (`--carrier`): for `mini` a `{}` marks the place of
the code, which otherwise goes at the end. The language of a text is found from its script.
The word lists leave out religious, political, military, violent, crude and similar words, so a
text does not catch a filter's or a reader's eye. English letters text has no prefix: the frame
check alone tells it apart (earlier `enc1:` text is still read).

`zwc` carries 2 bits per invisible character, so 70 characters hold about 15 bytes. In a messenger
the visible text does not grow.

## Reading a text

The app (and `HiddifyCli encodify decode`) tries every method whose signature fits the text, and
for each one the secrets in order: none, then the HWID of this device, then a password it asks
for. Text that is none of these and is not JSON, YAML or plain text gets the message "I do not
understand your link. If it is encrypted, enter its password."

A text that decodes to a subscription link adds a subscription. A subscription body may be
encodified with no secret or with the HWID, and may hold a text encrypted for this device's key; a password-locked body cannot be updated unattended.

## Command line

```sh
HiddifyCli encodify encode -m letters -l fa -p PASSWORD < config.json
HiddifyCli encodify encode -m zwc -l en --carrier "see you tomorrow" < link.txt
HiddifyCli encodify decode -p PASSWORD --hwid HWID < text.txt
HiddifyCli encodify compare < config.json
```

| Flag | Meaning |
|---|---|
| `-m` | method: `letters`, `mini`, `compact`, `sentence`, `stealth`, `zwc`, `compressed` |
| `-l` | language: `fa`, `en`, `ru` or `zh` |
| `-p` | lock or unlock password |
| `--hwid` | lock for, or unlock with, a device HWID |
| `--carrier` | cover text for `stealth` and `zwc`; for `mini` the sentence, `{}` for the code |
| `-o` | output file (default stdout) |

## In the app

Profile menu → Share. The dialog has three steps: **Lock** (none, important parts or all, with the
Hiddify key, and an optional decryption password; not offered for a subscription link), **Opening
password** (none, a device or a password. A device key, `hdk_...`: the text is encrypted for that device
alone. A device ID or a password: it is encrypted with it and the Hiddify key, see
[config encryption](config-encryption.md); left empty, or None with any disguise but Normal, the
Hiddify key alone; None with Normal, no encryption) and **Disguise** (one of the methods above, in
English, the app's language or the region's, with the user's own cover text for Mini, Hidden and
Invisible). The app no longer uses the light lock of step 3 above; the command line still has it. It shows the text with its QR code when it fits, the length and the SMS parts, and
copies, shares (as a message or as a file) or saves it.
