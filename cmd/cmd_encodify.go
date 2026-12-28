package cmd

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"

	"github.com/hiddify/hiddify-core/v2/confenc"
	"github.com/hiddify/hiddify-core/v2/encodify"
	"github.com/spf13/cobra"
)

var (
	encodifyMethod   string
	encodifyLang     string
	encodifyPassword string
	encodifyHWID     string
	encodifyCarrier  string
	encodifyOutput   string
)

var commandEncodify = &cobra.Command{
	Use:   "encodify",
	Short: "Write any text as Persian, English, Russian or Chinese looking text for SMS and messengers, and back",
	Long: `encodify compacts JSON, compresses when it helps, optionally locks with a light
password or a recipient HWID, and writes the result with one method:

  letters   Persian letters and digits (fa), base64url (en),            densest, default
            Cyrillic letters (ru), Chinese characters, 12 bits each (zh)
  mini      a Base62 code inside a short sentence; --carrier sets your    short links
            own sentence, "{}" marking the place of the code
  compact   4096-word list, 12 bits a word                               typed or read aloud
  sentence  the same words inside sentence templates                     looks natural
  stealth   look-alike letters inside a cover text                       a few bytes only
  zwc       invisible characters inside a cover text                     messengers, not SMS
  compressed  gz:// or zstd:// + base64url, no lock                        apps that know it

--lang is fa (default), en, ru or zh (Simplified Chinese); decode finds the language by itself.
Chinese words are two characters each and are written without spaces.

Every method but compressed adds about 5 % Reed-Solomon parity, so a text with a few wrong or
mistyped words or letters still decodes.

Use "encodify compare" to see the output length of every method for a text.`,
}

var commandEncodifyEncode = &cobra.Command{
	Use:   "encode [file|stdin]",
	Short: "Encode a file (default: stdin)",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		in, err := readInput(args)
		exitOn(err)
		secret := encodifyPassword
		if secret == "" {
			secret = encodifyHWID
		}
		text, err := encodify.Encode(in, encodify.Options{
			Method: encodify.Method(encodifyMethod), Lang: encodify.Lang(encodifyLang),
			Secret: secret, Carrier: encodifyCarrier,
		})
		exitOn(err)
		exitOn(writeOutput([]byte(text + "\n")))
	},
}

var commandEncodifyDecode = &cobra.Command{
	Use:   "decode [file|stdin]",
	Short: "Decode a text of any method (detected), trying no secret, then --hwid, then --password",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		in, err := readInput(args)
		exitOn(err)
		content := in
		res, err := encodify.Decode(string(in), encodifyHWID, encodifyPassword)
		switch {
		case errors.Is(err, encodify.ErrNeedSecret):
			exitOn(errors.New("the text is locked: give the right --password (or --hwid)"))
		case err == nil:
			fmt.Fprintf(os.Stderr, "method %s, language %s, locked %v\n", res.Method, res.Lang, res.Locked)
			content = res.Content
		case !confenc.IsEnvelope(in):
			exitOn(err)
		}
		if confenc.IsEnvelope(content) {
			opened, _, err := confenc.OpenEnvelope(content, encodifyHWID, encodifyPassword)
			if errors.Is(err, confenc.ErrNeedOpeningPassword) {
				exitOn(errors.New("the text needs its opening password: give the right --password (or --hwid)"))
			}
			exitOn(err)
			fmt.Fprintln(os.Stderr, "opened with its opening password")
			content, err = confenc.HideLink(opened)
			exitOn(err)
		}
		exitOn(writeOutput(content))
	},
}

var commandEncodifyCompare = &cobra.Command{
	Use:   "compare [file|stdin]",
	Short: "Print the output length of every method and language",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		in, err := readInput(args)
		exitOn(err)
		fmt.Printf("input: %d bytes\n%-10s", len(in), "method")
		for _, l := range encodify.Langs {
			fmt.Printf(" %8s", l)
		}
		for _, l := range encodify.Langs {
			fmt.Printf(" %9s", "SMS ("+string(l)+")")
		}
		fmt.Println()
		for _, m := range encodify.Methods {
			var lens, sms []int
			for _, l := range encodify.Langs {
				secret := encodifyPassword
				if m == encodify.MethodCompressed {
					secret = "" // plain compression takes no lock
				}
				text, err := encodify.Encode(in, encodify.Options{Method: m, Lang: l, Secret: secret})
				exitOn(err)
				lens, sms = append(lens, len([]rune(text))), append(sms, smsSegments(text))
			}
			fmt.Printf("%-10s", m)
			for _, n := range lens {
				fmt.Printf(" %8d", n)
			}
			for _, n := range sms {
				fmt.Printf(" %9d", n)
			}
			fmt.Println()
		}
	},
}

// gsmBasic is the GSM 03.38 basic alphabet; gsmExtended characters take two places.
const (
	gsmBasic    = "@£$¥èéùìòÇ\nØø\rÅåΔ_ΦΓΛΩΠΨΣΘΞÆæßÉ !\"#¤%&'()*+,-./0123456789:;<=>?¡ABCDEFGHIJKLMNOPQRSTUVWXYZÄÖÑÜ§¿abcdefghijklmnopqrstuvwxyzäöñüà"
	gsmExtended = "^{}\\[~]|€\f"
)

// smsSegments counts SMS parts: in the GSM alphabet 160 characters alone and 153 in a long
// message; otherwise (Persian, Russian, Chinese, invisible characters) UCS-2, 70 alone and 67 in
// a long message.
func smsSegments(text string) int {
	gsm := 0
	for _, r := range text {
		switch {
		case strings.ContainsRune(gsmBasic, r):
			gsm++
		case strings.ContainsRune(gsmExtended, r):
			gsm += 2
		default:
			n := len(utf16.Encode([]rune(text)))
			if n <= 70 {
				return 1
			}
			return (n + 66) / 67
		}
	}
	if gsm <= 160 {
		return 1
	}
	return (gsm + 152) / 153
}

var (
	confencMode      string
	confencPassword  string
	confencPublicKey string
)

var commandConfigCrypt = &cobra.Command{
	Use:   "config",
	Short: "Encrypt configs for the official Hiddify app (encrypt, decrypt, pubkey, keygen)",
}

var commandConfigEncrypt = &cobra.Command{
	Use:   "encrypt [file|stdin]",
	Short: "Encrypt a config with the app public key; --mode fields (sensitive values only), full, or open (needs the app and the --password to open, or one device with --pubkey hdk_...)",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		in, err := readInput(args)
		exitOn(err)
		opt := confenc.Options{PublicKey: confencPublicKey, Password: confencPassword}
		var out []byte
		switch confencMode {
		case "fields":
			out, err = confenc.EncryptFields(encodify.CompactJSON(in), opt)
		case "full":
			var s string
			s, err = confenc.EncryptFull(in, opt)
			out = []byte(s)
		case "open":
			var s string
			s, err = confenc.EncryptEnvelope(in, confencPublicKey, confencPassword)
			out = []byte(s)
		default:
			err = errors.New("--mode must be fields, full or open")
		}
		exitOn(err)
		exitOn(writeOutput(append(out, '\n')))
	},
}

var commandConfigDecrypt = &cobra.Command{
	Use:   "decrypt [file|stdin]",
	Short: "Turn an encrypted config back into a plain one; needs its decryption --password",
	Args:  cobra.MaximumNArgs(1),
	Run: func(cmd *cobra.Command, args []string) {
		in, err := readInput(args)
		exitOn(err)
		if confencPassword == "" {
			exitOn(errors.New("--password is required: an encrypted config is only revealed with its decryption password"))
		}
		o, err := confenc.Reveal(in, confencPassword)
		exitOn(err)
		if o.Protection == confenc.None {
			exitOn(errors.New("the config is not encrypted"))
		}
		exitOn(writeOutput(o.Content))
	},
}

var commandConfigPubkey = &cobra.Command{
	Use:   "pubkey",
	Short: "Print the app public key used to encrypt configs",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println(confenc.PublicKey())
		if !confenc.CanOpen() {
			fmt.Fprintln(os.Stderr, "note: this build has no private key and cannot run encrypted configs")
		}
	},
}

var commandConfigKeygen = &cobra.Command{
	Use:   "keygen",
	Short: "Generate a new app key pair (the private key goes into the HIDDIFY_PRIVATE_KEY secret)",
	Run: func(cmd *cobra.Command, args []string) {
		priv, pub, err := confenc.GenerateKeyPair()
		exitOn(err)
		fmt.Printf("private: %s\npublic:  %s\n", priv, pub)
	},
}

func init() {
	for _, c := range []*cobra.Command{commandEncodifyEncode, commandEncodifyDecode, commandEncodifyCompare} {
		c.Flags().StringVarP(&encodifyPassword, "password", "p", "", "light password lock")
		c.Flags().StringVarP(&encodifyOutput, "output", "o", "", "write to a file instead of stdout")
	}
	commandEncodifyEncode.Flags().StringVarP(&encodifyMethod, "method", "m", string(encodify.DefaultMethod), "letters, mini, compact, sentence, stealth or zwc")
	commandEncodifyEncode.Flags().StringVarP(&encodifyLang, "lang", "l", string(encodify.LangFa), "fa, en, ru or zh")
	commandEncodifyEncode.Flags().StringVar(&encodifyCarrier, "carrier", "", "cover text for stealth and zwc; for mini the sentence around the code, {} marking its place")
	commandEncodifyEncode.Flags().StringVar(&encodifyHWID, "hwid", "", "lock for one device by its HWID (instead of a password)")
	commandEncodifyDecode.Flags().StringVar(&encodifyHWID, "hwid", "", "this device's HWID")
	commandEncodify.AddCommand(commandEncodifyEncode, commandEncodifyDecode, commandEncodifyCompare)
	mainCommand.AddCommand(commandEncodify)

	for _, c := range []*cobra.Command{commandConfigEncrypt, commandConfigDecrypt} {
		c.Flags().StringVarP(&confencPassword, "password", "p", "", "decryption password")
		c.Flags().StringVarP(&encodifyOutput, "output", "o", "", "write to a file instead of stdout")
	}
	commandConfigEncrypt.Flags().StringVarP(&confencMode, "mode", "m", "fields", "fields, full or open (the --password is then the opening password)")
	commandConfigEncrypt.Flags().StringVar(&confencPublicKey, "pubkey", "", "public key to encrypt for (default: this build's app key); with --mode open also a device key, hdk_..., from the app's Settings, Device info")
	commandConfigCrypt.AddCommand(commandConfigEncrypt, commandConfigDecrypt, commandConfigPubkey, commandConfigKeygen)
	mainCommand.AddCommand(commandConfigCrypt)
}

func readInput(args []string) ([]byte, error) {
	if len(args) == 0 || args[0] == "stdin" || args[0] == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(args[0])
}

func writeOutput(b []byte) error {
	if encodifyOutput == "" {
		_, err := os.Stdout.Write(b)
		return err
	}
	return os.WriteFile(encodifyOutput, b, 0o600)
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, strings.TrimSpace(err.Error()))
		os.Exit(1)
	}
}
