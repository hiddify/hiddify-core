//go:build !linux && !darwin && !(windows && (amd64 || arm64))

package killswitch

type unsupportedBackend struct{}

func platformBackend() backend { return unsupportedBackend{} }

func (unsupportedBackend) engage(Options, *State) error { return ErrUnsupported }
func (unsupportedBackend) release(*State) error         { return nil }
func (unsupportedBackend) active() (bool, error)        { return false, nil }
