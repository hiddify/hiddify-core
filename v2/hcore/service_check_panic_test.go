package hcore

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// A probe that panics is a bug of the check: it showed only as UNKNOWN "check failed: …", its
// stack dropped and nothing logged. It is logged as an error with its stack now, and the result
// says it is a bug.
func TestServiceCheckPanicIsLoggedWithItsStack(t *testing.T) {
	transport, _ := serviceTestTransport(t, nil)
	logs := static.logObserver.Subscribe(64)
	defer static.logObserver.Unsubscribe(logs)
	probe := serviceProbe{"broken", ServiceCategory_SERVICE_CATEGORY_AI, "", func(context.Context, *serviceClient) serviceVerdict {
		var page *servicePage
		_ = page.body // a page the probe did not expect
		return serviceVerdict{}
	}}
	verdict := checkService(context.Background(), probe, transport, &serviceRun{})
	require.Equal(t, ServiceStatus_SERVICE_STATUS_UNKNOWN, verdict.status)
	require.Contains(t, verdict.detail, "bug")
	for {
		select {
		case message := <-logs:
			if message.Level == LogLevel_ERROR && strings.Contains(message.Message, "service check broken panicked") {
				require.Contains(t, message.Message, "nil pointer dereference")
				require.Contains(t, message.Message, "service_check_panic_test.go", "the stack of the panic")
				return
			}
		default:
			t.Fatal("the panic was not logged as an error")
		}
	}
}
