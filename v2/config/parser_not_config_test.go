package config

import (
	"context"
	"errors"
	"testing"

	"github.com/hiddify/ray2sing/ray2sing"
	"github.com/stretchr/testify/require"
)

// Content that is not a config says what it is instead: empty, a web page, or links none of which
// could be read, and why; before, all of them failed with "unable to determine config format"
// alone. The error carries no part of a link.
func TestParseTellsWhyContentIsNotAConfig(t *testing.T) {
	parse := func(content string) error {
		_, err := parseConfigContent(context.Background(), []byte(content), false, nil, false)
		require.Error(t, err)
		require.Contains(t, err.Error(), "unable to determine config format")
		return err
	}

	require.ErrorIs(t, parse("  \n\t"), ErrEmptyContent)
	require.ErrorIs(t, parse("<!DOCTYPE html>\n<html><body>Sign in</body></html>"), ErrHTMLContent)
	require.ErrorIs(t, parse("\xef\xbb\xbf  <html lang=\"ru\"><head></head></html>"), ErrHTMLContent)

	err := parse("happ://crypt4/c2VjcmV0LWhvc3QtYW5kLXBhc3N3b3Jk\nvless://secret-uuid@secret.example.com:bad?type=tcp#me")
	var why *ray2sing.NoOutboundsError
	require.True(t, errors.As(err, &why), "%v", err)
	require.Equal(t, map[string]int{"happ://": 1}, why.Unsupported)
	require.Equal(t, 1, why.Failed)
	for _, secret := range []string{"secret", "c2VjcmV0"} {
		require.NotContains(t, err.Error(), secret)
	}
}
