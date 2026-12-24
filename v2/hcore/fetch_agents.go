package hcore

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/hiddify/hiddify-core/v2/config"
	"github.com/sagernet/sing-box/experimental/libbox"
)

const (
	// a subscription with fewer usable proxies than this is asked for as other clients too
	enoughProxies = 3
	// for all the other clients together, asked at once: the first answer is there already
	otherAgentsTimeout = 10 * time.Second
	// when the first answer has proxies the others only may be better: they get as long as it took,
	// twice, and no less than this. One the panel never answers held a good subscription for 10 s.
	otherAgentsGrace = 2 * time.Second
	otherAgentsMax     = 5
)

// Panels pick what a subscription holds by the client that asks: one they do not know may get an
// error, a web page, an entry that only says "app not supported", or fewer servers.

// fetchAsOtherAgents returns the answer with the most usable proxies among first, the answer to the
// request's own user agent, and those to agents. The others are asked only when first has few
// proxies or none; on a tie first stays. took is how long first took. fetch downloads the subscription as the agent given.
func fetchAsOtherAgents(ctx context.Context, first *FetchUrlResponse, took time.Duration, agents []string, fetch func(ctx context.Context, agent string) (*FetchUrlResponse, error)) *FetchUrlResponse {
	if len(agents) == 0 || !mayDifferByAgent(first) {
		return first
	}
	parseCtx := libbox.FromContext(ctx, nil)
	best, most := first, 0
	if isSuccess(first) {
		count, known := config.CountUsableProxies(parseCtx, first.Body)
		if !known || count >= enoughProxies {
			return first
		}
		most = count
	}

	answers := make([]*FetchUrlResponse, min(len(agents), otherAgentsMax))
	timeout := otherAgentsTimeout
	if most > 0 {
		timeout = min(timeout, max(otherAgentsGrace, 2*took))
	}
	fetchCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var wait sync.WaitGroup
	for i := range answers {
		wait.Go(func() {
			// one that fails is no better than first
			if answer, err := fetch(fetchCtx, agents[i]); err == nil && isSuccess(answer) {
				answers[i] = answer
			}
		})
	}
	wait.Wait()

	agent := ""
	for i, answer := range answers {
		if answer == nil {
			continue
		}
		if count, _ := config.CountUsableProxies(parseCtx, answer.Body); count > most {
			best, most, agent = answer, count, agents[i]
		}
	}
	if best != first {
		Log(LogLevel_INFO, LogType_CORE, "the subscription has more proxies as ", agent, ": ", most)
		if isSuccess(first) {
			addMissingHeaders(best, first)
		}
	}
	return best
}

func isSuccess(response *FetchUrlResponse) bool {
	return response.Error == FetchUrlError_FETCH_URL_ERROR_NONE && response.StatusCode >= 200 && response.StatusCode <= 299
}

// mayDifferByAgent tells an answer another client may get a better one than: not a server that did
// not answer or is broken, asks for a password, or already gets too many requests.
func mayDifferByAgent(response *FetchUrlResponse) bool {
	if isSuccess(response) {
		return true
	}
	return response.Error == FetchUrlError_FETCH_URL_ERROR_NONE && response.StatusCode >= 400 && response.StatusCode < 500 &&
		!slices.Contains([]int32{http.StatusUnauthorized, http.StatusProxyAuthRequired, http.StatusTooManyRequests}, response.StatusCode)
}

// addMissingHeaders gives to the headers of from it does not have: a panel may tell the profile's
// name and traffic only to the clients it knows to read them.
func addMissingHeaders(to, from *FetchUrlResponse) {
	has := map[string]bool{}
	for _, header := range to.Headers {
		has[header.Name] = true
	}
	for _, header := range from.Headers {
		if !has[header.Name] {
			to.Headers = append(to.Headers, header)
		}
	}
}
