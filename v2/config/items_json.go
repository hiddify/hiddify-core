package config

import (
	"context"
	"crypto/sha256"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/sagernet/sing-box/option"
)

// A profile of ten thousand proxies takes seconds to write as JSON, and each build of a config needs it
// more than once: most of the time of a hot reload went there, with one core of the device busy and nothing
// that could stop it (hiddify-app#3231). The proxies are written on their own here, a few at a time.

// maxItemWorkers leaves cores of a phone for the rest of it.
const maxItemWorkers = 4

// eachItemJSON calls use with the JSON of every outbound and endpoint of options, from several goroutines at
// once, and returns what it made of them, in their order, and the JSON of options without them. It gives up
// once ctx is done.
func eachItemJSON[T any](ctx context.Context, options *option.Options, use func(content []byte) (T, error)) (rest []byte, outbounds, endpoints []T, err error) {
	others := *options
	others.Outbounds, others.Endpoints = nil, nil
	if rest, err = others.MarshalJSONContext(ctx); err != nil {
		return nil, nil, nil, err
	}
	outbounds = make([]T, len(options.Outbounds))
	endpoints = make([]T, len(options.Endpoints))
	total := len(outbounds) + len(endpoints)
	one := func(i int) (err error) {
		// a panic in a goroutine of its own would end the process
		defer DeferPanicToError("writing a proxy", func(recovered error) { err = recovered })
		var content []byte
		to := outbounds
		if i < len(outbounds) {
			content, err = options.Outbounds[i].MarshalJSONContext(ctx)
		} else {
			i -= len(outbounds)
			to = endpoints
			content, err = options.Endpoints[i].MarshalJSONContext(ctx)
		}
		if err != nil {
			return err
		}
		to[i], err = use(content)
		return err
	}
	var (
		next    atomic.Int64
		workers sync.WaitGroup
		failed  sync.Once
		failure error
		stop    atomic.Bool
	)
	for range min(maxItemWorkers, runtime.GOMAXPROCS(0), total) {
		workers.Go(func() {
			for !stop.Load() {
				i := int(next.Add(1)) - 1
				if i >= total {
					return
				}
				err := context.Cause(ctx)
				if err == nil {
					err = one(i)
				}
				if err != nil {
					failed.Do(func() { failure = err })
					stop.Store(true)
				}
			}
		})
	}
	workers.Wait()
	if failure != nil {
		return nil, nil, nil, failure
	}
	return rest, outbounds, endpoints, nil
}

// HashOptions tells a config from another one. It is a hash of the hashes of its parts, so the text of the
// whole config is never in memory.
func HashOptions(ctx context.Context, options *option.Options) ([]byte, error) {
	rest, outbounds, endpoints, err := eachItemJSON(ctx, options, func(content []byte) ([sha256.Size]byte, error) {
		return sha256.Sum256(content), nil
	})
	if err != nil {
		return nil, err
	}
	hash := sha256.New()
	for _, items := range [][][sha256.Size]byte{outbounds, endpoints} {
		for _, item := range items {
			hash.Write(item[:])
		}
		hash.Write([]byte{0}) // the last outbound is not the first endpoint
	}
	hash.Write(rest)
	return hash.Sum(nil), nil
}
