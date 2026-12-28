//go:build darwin

package killswitch

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
)

const pfctlPath = "/sbin/pfctl"

type pfBackend struct{}

func platformBackend() backend { return pfBackend{} }

// engage loads the anchor, then makes sure pf runs. pf is enabled with a reference (pfctl -E),
// which outlives the process that took it, and is given back on release: pf then stops again
// only if nothing else enabled it meanwhile. pf that ran before keeps running, untouched.
func (backend pfBackend) engage(options Options, state *State) error {
	if err := pfEvaluatesAppleAnchors(); err != nil {
		return err
	}
	engaged, _ := backend.active()
	if _, err := pfctl(pfRules(options), "-a", pfAnchor, "-f", "-"); err != nil {
		return fmt.Errorf("load the pf rule: %w", err)
	}
	enabled, err := pfEnabled()
	if err != nil {
		return err
	}
	if enabled {
		if engaged {
			return nil
		}
		// a connection pf knows passes without a look at the rules, so one that the user's own rules let
		// out before would go on outside the tunnel
		if _, err := pfctl("", "-F", "states"); err != nil {
			return fmt.Errorf("forget the connections before the pf rule: %w", err)
		}
		return nil
	}
	output, err := pfctl("", "-E")
	if err != nil {
		return fmt.Errorf("enable pf: %w", err)
	}
	// a token of an earlier boot is void: pf starts disabled, so it was not running
	state.PfToken = pfToken(output)
	return nil
}

func (pfBackend) release(state *State) error {
	if _, err := pfctl("", "-a", pfAnchor, "-F", "rules"); err != nil {
		return fmt.Errorf("remove the pf rule: %w", err)
	}
	if state.PfToken != "" {
		// a token of an earlier boot no longer exists, and gives nothing back
		_, _ = pfctl("", "-X", state.PfToken)
		state.PfToken = ""
	}
	return nil
}

func (pfBackend) active() (bool, error) {
	enabled, err := pfEnabled()
	if err != nil || !enabled {
		return false, err
	}
	rules, err := pfctl("", "-a", pfAnchor, "-s", "rules")
	if err != nil {
		return false, err
	}
	return strings.Contains(rules, "block drop out quick all"), nil
}

// pfEvaluatesAppleAnchors checks that the main ruleset evaluates the com.apple anchors, as the
// system's /etc/pf.conf does: a rule in an anchor nothing evaluates blocks nothing. A main ruleset
// that is empty (pf.conf never loaded) gets the system's pf.conf.
func pfEvaluatesAppleAnchors() error {
	rules, err := pfctl("", "-s", "rules")
	if err != nil {
		return fmt.Errorf("read the pf rules: %w", err)
	}
	if strings.TrimSpace(rules) == "" {
		if _, err := pfctl("", "-f", "/etc/pf.conf"); err != nil {
			return fmt.Errorf("load /etc/pf.conf: %w", err)
		}
		if rules, err = pfctl("", "-s", "rules"); err != nil {
			return fmt.Errorf("read the pf rules: %w", err)
		}
	}
	if !strings.Contains(rules, `anchor "com.apple/*"`) {
		return fmt.Errorf(`the pf rules do not evaluate anchor "com.apple/*" (see /etc/pf.conf)`)
	}
	return nil
}

func pfEnabled() (bool, error) {
	output, err := pfctl("", "-s", "info")
	if err != nil {
		return false, fmt.Errorf("read the pf status: %w", err)
	}
	return pfStatusEnabled(output), nil
}

// pfctl runs pfctl with input on its standard input. It returns what pfctl writes on stdout, the
// rules or the status it shows, and then its messages from stderr, where `pfctl -E` writes its
// token and where its warnings ("ALTQ") would otherwise read as rules.
func pfctl(input string, arguments ...string) (string, error) {
	output, messages, err := pfctlOutput(input, arguments...)
	if err != nil {
		return "", err
	}
	if arguments[0] == "-E" {
		return output + messages, nil
	}
	return output, nil
}

func pfctlOutput(input string, arguments ...string) (string, string, error) {
	command := exec.Command(pfctlPath, arguments...)
	command.Stdin = strings.NewReader(input)
	var output, messages bytes.Buffer
	command.Stdout = &output
	command.Stderr = &messages
	if err := command.Run(); err != nil {
		return "", "", fmt.Errorf("pfctl %s: %w: %s", strings.Join(arguments, " "), err, strings.TrimSpace(messages.String()))
	}
	return output.String(), messages.String(), nil
}
