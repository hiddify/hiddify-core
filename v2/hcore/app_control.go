package hcore

import (
	"context"
	"strconv"
	"sync"
	"time"

	hcommon "github.com/hiddify/hiddify-core/v2/hcommon"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// appControlTimeout is how long a command line request waits for the app's answer. A connect
// answers once the connection is up or failed, which can take most of a minute (a slow profile,
// the admin prompt on desktop).
const appControlTimeout = 2 * time.Minute

// appControlQueue is how many requests may wait for the app to read them.
const appControlQueue = 8

// appControl relays the command line's requests to the running app and the app's answers back
// (HiddifyCli app ...). The core decides nothing here: the app does what its own buttons do.
type appControl struct {
	access   sync.Mutex
	listener *appControlListener
	pending  map[string]chan *AppControlResponse
	nextID   uint64
}

// appControlListener is the app's subscription; a newer one (the app set its core up again)
// replaces it.
type appControlListener struct {
	requests chan *AppControlRequest
	replaced chan struct{}
}

var appControls = &appControl{pending: map[string]chan *AppControlResponse{}}

func (s *CoreService) AppControlListener(_ *hcommon.Empty, stream grpc.ServerStreamingServer[AppControlRequest]) error {
	return appControls.listen(stream.Context(), stream.Send)
}

func (s *CoreService) AppControlReply(_ context.Context, in *AppControlResponse) (*hcommon.Empty, error) {
	appControls.reply(in)
	return &hcommon.Empty{}, nil
}

func (s *CoreService) AppControl(ctx context.Context, in *AppControlRequest) (*AppControlResponse, error) {
	return appControls.request(ctx, in, appControlTimeout)
}

// listen hands every request to send until ctx ends, send fails, or a newer listener comes.
func (c *appControl) listen(ctx context.Context, send func(*AppControlRequest) error) error {
	listener := &appControlListener{
		requests: make(chan *AppControlRequest, appControlQueue),
		replaced: make(chan struct{}),
	}
	c.access.Lock()
	if c.listener != nil {
		close(c.listener.replaced)
	}
	c.listener = listener
	c.access.Unlock()
	defer func() {
		c.access.Lock()
		if c.listener == listener {
			c.listener = nil
		}
		c.access.Unlock()
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-listener.replaced:
			return nil
		case request := <-listener.requests:
			if err := send(request); err != nil {
				return err
			}
		}
	}
}

// request hands in to the app and waits for its answer.
func (c *appControl) request(ctx context.Context, in *AppControlRequest, timeout time.Duration) (*AppControlResponse, error) {
	if in.GetCommand() == "" {
		return nil, status.Error(codes.InvalidArgument, "no command")
	}
	c.access.Lock()
	listener := c.listener
	if listener == nil {
		c.access.Unlock()
		return nil, status.Error(codes.Unavailable, "the app does not listen: is it running?")
	}
	c.nextID++
	id := strconv.FormatUint(c.nextID, 10)
	answer := make(chan *AppControlResponse, 1)
	c.pending[id] = answer
	request := &AppControlRequest{Id: id, Command: in.GetCommand(), Args: in.GetArgs()}
	select {
	case listener.requests <- request:
	default:
		delete(c.pending, id)
		c.access.Unlock()
		return nil, status.Error(codes.ResourceExhausted, "the app has too many requests waiting")
	}
	c.access.Unlock()
	defer func() {
		c.access.Lock()
		delete(c.pending, id)
		c.access.Unlock()
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case response := <-answer:
		return response, nil
	case <-ctx.Done():
		return nil, status.FromContextError(ctx.Err()).Err()
	case <-timer.C:
		return nil, status.Error(codes.DeadlineExceeded, "the app did not answer")
	}
}

// reply gives the app's answer to the request waiting for it; an answer nobody waits for any more
// (it timed out, or the command line left) is dropped.
func (c *appControl) reply(in *AppControlResponse) {
	if in == nil {
		return
	}
	c.access.Lock()
	answer, ok := c.pending[in.GetId()]
	delete(c.pending, in.GetId())
	c.access.Unlock()
	if ok {
		answer <- in // buffered for one, and only the first answer finds it
	}
}
