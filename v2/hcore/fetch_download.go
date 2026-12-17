package hcore

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// downloadIdleTimeout is how long one way of DownloadFile waits for data before it gives up; the
// download as a whole has no limit, a large file on a slow network takes long.
var downloadIdleTimeout = 30 * time.Second

// downloadProgressEvery is how often the progress of a download is sent at most.
const downloadProgressEvery = 200 * time.Millisecond

var errDownloadStalled = errors.New("no data")

// DownloadFile downloads a URL to a file the ways FetchUrl tries, for files over FetchUrl's limit,
// and sends its progress.
func (s *CoreService) DownloadFile(req *DownloadFileRequest, stream grpc.ServerStreamingServer[DownloadFileProgress]) error {
	if req.Path == "" {
		return status.Error(codes.InvalidArgument, "no path")
	}
	ctx := stream.Context()
	request, err := newFetchURLRequest(ctx, req.Url, req.UserAgent, nil)
	if err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	if err := os.MkdirAll(filepath.Dir(req.Path), 0o755); err != nil {
		return status.Error(codes.InvalidArgument, err.Error())
	}
	var lastSent time.Time
	progress := func(received, total int64) error {
		if time.Since(lastSent) < downloadProgressEvery {
			return nil
		}
		lastSent = time.Now()
		return stream.Send(&DownloadFileProgress{Received: received, Total: total})
	}
	var received, total int64
	attempt := func(ctx context.Context, request *http.Request, transport http.RoundTripper) (*FetchUrlResponse, error) {
		response, n, size, err := downloadToFile(ctx, request, transport, req.Path, progress)
		received, total = n, size
		return response, err
	}
	response, err := runFetchWays(ctx, request, false, req.GithubProxy, connectionRoute{proxy: req.Proxy, vpn: req.Vpn}, false, attempt)
	if err != nil {
		os.Remove(req.Path)
		return err
	}
	if response.Error != FetchUrlError_FETCH_URL_ERROR_NONE || response.StatusCode < 200 || response.StatusCode > 299 {
		os.Remove(req.Path)
	}
	return stream.Send(&DownloadFileProgress{
		Received:    received,
		Total:       total,
		Done:        true,
		Error:       response.Error,
		ErrorDetail: response.ErrorDetail,
		StatusCode:  response.StatusCode,
		Via:         response.Via,
	})
}

// downloadToFile writes the body of a 2xx answer to path and tells how far it got. Any other answer
// is returned without its body. The way gives up after downloadIdleTimeout without data; an error
// is returned only when the app cancelled.
func downloadToFile(ctx context.Context, request *http.Request, transport http.RoundTripper, path string,
	progress func(received, total int64) error,
) (*FetchUrlResponse, int64, int64, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(downloadIdleTimeout, func() { cancel(errDownloadStalled) })
	defer idle.Stop()
	failure := func(err error) (*FetchUrlResponse, int64, int64, error) {
		if errors.Is(context.Cause(ctx), errDownloadStalled) {
			return &FetchUrlResponse{Error: FetchUrlError_FETCH_URL_ERROR_TIMEOUT, ErrorDetail: "no data for " + downloadIdleTimeout.String()}, 0, -1, nil
		}
		response, err := fetchURLFailure(ctx, err)
		return response, 0, -1, err
	}

	response, err := (&http.Client{Transport: transport}).Do(request.WithContext(ctx))
	if err != nil {
		return failure(err)
	}
	defer response.Body.Close()
	result := &FetchUrlResponse{StatusCode: int32(response.StatusCode)}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return result, 0, response.ContentLength, nil
	}

	file, err := os.Create(path)
	if err != nil {
		return nil, 0, -1, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
	}
	defer file.Close()
	total := response.ContentLength
	var received int64
	buffer := make([]byte, 64<<10)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			idle.Reset(downloadIdleTimeout)
			if _, err := file.Write(buffer[:n]); err != nil {
				return nil, received, total, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
			}
			received += int64(n)
			if err := progress(received, total); err != nil {
				// the app no longer listens
				return nil, received, total, &fetchStop{err}
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			response, _, _, err := failure(readErr)
			return response, received, total, err
		}
	}
	if total >= 0 && received != total {
		return &FetchUrlResponse{Error: FetchUrlError_FETCH_URL_ERROR_OTHER, ErrorDetail: "the connection closed before the whole file came"}, received, total, nil
	}
	if err := file.Close(); err != nil {
		return nil, received, total, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
	}
	return result, received, total, nil
}
