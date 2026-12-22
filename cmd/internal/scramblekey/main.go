// scramblekey prints the app private key as a build embeds it.
//
// It reads HIDDIFY_PRIVATE_KEY (base64url) from the environment and prints its scrambled form
// (hiddify-sing-box hiddify/secret, ScramblePrivateKey) for -ldflags -X. The output is as secret as
// the key: anyone can undo it with the code of that package. Used by the Makefile.
package main

import (
	"fmt"
	"os"

	"github.com/sagernet/sing-box/hiddify/secret"
)

func main() {
	scrambled, err := secret.ScramblePrivateKey(os.Getenv("HIDDIFY_PRIVATE_KEY"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "scramblekey: HIDDIFY_PRIVATE_KEY:", err)
		os.Exit(1)
	}
	fmt.Print(scrambled)
}
