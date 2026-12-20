package hcore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

// downloadPartSuffix names the file a download is written to until it is whole. A download that
// breaks (no data, the connection closed, the app cancelled or was killed) keeps what came there,
// and the next one asks the server only for the rest: on a slow or metered network the bytes
// already paid for are not fetched again (hiddify-app#2956).
const downloadPartSuffix = ".part"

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
	// path is written only once the whole file came; what came of a download that broke stays in
	// path+downloadPartSuffix for the next one, or the next way, to continue
	response, err := runFetchWays(ctx, request, false, req.GithubProxy, connectionRoute{proxy: req.Proxy, vpn: req.Vpn}, false, attempt)
	if err != nil {
		return err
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

// downloadToFile writes the body of a 2xx answer to path and tells how far it got. The bytes go to
// path+downloadPartSuffix first, which takes path's place once the whole file came. A part left by
// an earlier download is continued with a Range request; a server that answers with the whole
// file instead writes it from the start, and one that cannot continue the part (it answers 416 or
// another range) is asked for the whole file. Any other answer is returned without its body. The
// way gives up after downloadIdleTimeout without data; an error is returned only when the app
// cancelled or the file cannot be written.
func downloadToFile(ctx context.Context, request *http.Request, transport http.RoundTripper, path string,
	progress func(received, total int64) error,
) (*FetchUrlResponse, int64, int64, error) {
	part := path + downloadPartSuffix
	var offset int64
	if info, err := os.Stat(part); err == nil && info.Mode().IsRegular() {
		offset = info.Size()
	}
	response, received, total, restart, err := downloadPart(ctx, request, transport, part, offset, progress)
	if restart {
		os.Remove(part)
		response, received, total, _, err = downloadPart(ctx, request, transport, part, 0, progress)
	}
	if err != nil || response.Error != FetchUrlError_FETCH_URL_ERROR_NONE ||
		response.StatusCode < 200 || response.StatusCode > 299 {
		return response, received, total, err
	}
	if err := os.Rename(part, path); err != nil {
		return nil, received, total, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
	}
	return response, received, total, nil
}

// downloadPart is one request of downloadToFile: the file from offset on, into part. restart tells
// that the server will not continue the part, which is of no use then.
func downloadPart(ctx context.Context, request *http.Request, transport http.RoundTripper, part string, offset int64,
	progress func(received, total int64) error,
) (_ *FetchUrlResponse, received int64, total int64, restart bool, _ error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(downloadIdleTimeout, func() { cancel(errDownloadStalled) })
	defer idle.Stop()
	failure := func(err error) (*FetchUrlResponse, int64, int64, bool, error) {
		if errors.Is(context.Cause(ctx), errDownloadStalled) {
			return &FetchUrlResponse{Error: FetchUrlError_FETCH_URL_ERROR_TIMEOUT, ErrorDetail: "no data for " + downloadIdleTimeout.String()}, received, -1, false, nil
		}
		response, err := fetchURLFailure(ctx, err)
		return response, received, -1, false, err
	}

	request = request.Clone(ctx)
	if offset > 0 {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	response, err := (&http.Client{Transport: transport}).Do(request)
	if err != nil {
		return failure(err)
	}
	defer response.Body.Close()
	result := &FetchUrlResponse{StatusCode: int32(response.StatusCode)}
	flags := os.O_WRONLY | os.O_CREATE | os.O_TRUNC
	total = response.ContentLength
	switch {
	case offset > 0 && response.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return result, 0, -1, true, nil
	case offset > 0 && response.StatusCode == http.StatusPartialContent:
		start, size, ok := parseContentRange(response.Header.Get("Content-Range"))
		if !ok || start != offset {
			return result, 0, -1, true, nil
		}
		flags = os.O_WRONLY | os.O_APPEND
		received = offset
		total = size
		if total < 0 && response.ContentLength >= 0 {
			total = offset + response.ContentLength
		}
		// the caller gets the whole file, as from a 200
		result.StatusCode = http.StatusOK
	case response.StatusCode < 200 || response.StatusCode > 299:
		return result, 0, response.ContentLength, false, nil
	}

	file, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return nil, received, -1, false, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
	}
	defer file.Close()
	buffer := make([]byte, 64<<10)
	for {
		n, readErr := response.Body.Read(buffer)
		if n > 0 {
			idle.Reset(downloadIdleTimeout)
			if _, err := file.Write(buffer[:n]); err != nil {
				return nil, received, total, false, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
			}
			received += int64(n)
			if err := progress(received, total); err != nil {
				// the app no longer listens
				return nil, received, total, false, &fetchStop{err}
			}
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			response, _, _, _, err := failure(readErr)
			return response, received, total, false, err
		}
	}
	if total >= 0 && received != total {
		return &FetchUrlResponse{Error: FetchUrlError_FETCH_URL_ERROR_OTHER, ErrorDetail: "the connection closed before the whole file came"}, received, total, false, nil
	}
	if err := file.Close(); err != nil {
		return nil, received, total, false, &fetchStop{status.Error(codes.FailedPrecondition, err.Error())}
	}
	return result, received, total, false, nil
}

// parseContentRange reads the "bytes start-end/size" of a 206 answer; size is -1 for "*".
func parseContentRange(value string) (start int64, size int64, ok bool) {
	rest, found := strings.CutPrefix(strings.TrimSpace(value), "bytes ")
	if !found {
		return 0, 0, false
	}
	span, sizeText, found := strings.Cut(rest, "/")
	if !found {
		return 0, 0, false
	}
	startText, _, found := strings.Cut(span, "-")
	if !found {
		return 0, 0, false
	}
	start, err := strconv.ParseInt(strings.TrimSpace(startText), 10, 64)
	if err != nil || start < 0 {
		return 0, 0, false
	}
	if strings.TrimSpace(sizeText) == "*" {
		return start, -1, true
	}
	size, err = strconv.ParseInt(strings.TrimSpace(sizeText), 10, 64)
	if err != nil || size <= start {
		return 0, 0, false
	}
	return start, size, true
}
