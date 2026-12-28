package hcore

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/v7lthronyx1/filternet/pkg/filternet"
	"google.golang.org/grpc"
)

// filternetCacheDir is where the fetched region configs are kept: data/filternet in the core's
// working folder.
func filternetCacheDir() string {
	return filepath.Join(sWorkingPath, "data", "filternet")
}

// filternetReportTimeout bounds a whole run: on an open network it takes some seconds, but one that
// drops packets makes every probe wait its timeout, about four minutes in all.
const filternetReportTimeout = 5 * time.Minute

// FilternetReport runs FilterNet (github.com/v7lthronyx1/filternet, by Aiden Azad) with no proxy,
// sends its progress, then the HTML report with done. The report goes back over gRPC, not as a
// file: the front core is another process than the app on desktop and macOS.
func (s *CoreService) FilternetReport(in *FilternetReportRequest, stream grpc.ServerStreamingServer[FilternetReportEvent]) error {
	return runFilternetReport(stream.Context(), in, filternetCacheDir(), filternetRunner, stream.Send)
}

// filternetRunner is filternet.Run; tests replace it.
var filternetRunner = filternet.Run

func runFilternetReport(
	ctx context.Context,
	in *FilternetReportRequest,
	cacheDir string,
	run func(context.Context, filternet.Options) (*filternet.Report, error),
	send func(*FilternetReportEvent) error,
) error {
	ctx, cancel := context.WithTimeout(ctx, filternetReportTimeout)
	defer cancel()

	region := filternetRegion(in.GetRegion())
	lang := "en"
	if in.GetLang() == "fa" {
		lang = "fa"
	}

	// FilterNet calls OnProgress from the goroutine that runs it, one call at a time. A failed send
	// means the app went away: the run is cancelled through ctx, and its error is returned.
	var sendErr error
	rep, err := run(ctx, filternet.Options{
		Lang:   lang,
		Region: region,
		// FilterNet takes the region config from cacheDir while it is a day old, else from its
		// repository (GitHub, then jsDelivr, with no proxy), else a stale cached one, else its
		// built-in global servers.
		CacheDir: cacheDir,
		RedactIP: true,
		Quick:    in.GetQuick(),
		OnProgress: func(p filternet.Progress) {
			if sendErr != nil || p.Stage == "done" {
				return
			}
			if err := send(&FilternetReportEvent{Stage: filternetStage(p.Stage), Percent: int32(p.Percent), Detail: p.Detail}); err != nil {
				sendErr = err
				cancel()
			}
		},
	})
	if sendErr != nil {
		return sendErr
	}
	if err != nil {
		return err
	}
	if ctxErr := ctx.Err(); ctxErr != nil {
		// FilterNet ends its probes when ctx ends and still writes what it has: a report of a run cut
		// short would blame the network for the timeout
		return ctxErr
	}
	if rep == nil {
		return errors.New("filternet returned no report")
	}
	dropUnknownGateway(rep)
	html, err := filternet.RenderHTMLBytes(rep)
	if err != nil {
		return err
	}
	Log(LogLevel_INFO, LogType_CORE, "filternet report done: ", rep.Summary.RootCauseVerdict, ", health ", rep.Summary.HealthScore, ", region config ", rep.RegionConfigSource)
	return send(&FilternetReportEvent{Stage: "done", Percent: 100, Done: true, Html: html})
}

// dropUnknownGateway takes the local gateway's result out of rep when FilterNet did not find the
// gateway. It reads it from /proc/net/route, so on Windows, macOS, iOS and Android it finds none and
// measures 127.0.0.1:80, this device, instead: connections refused there count as loss, and the report
// blamed the user's Wi-Fi. A gateway is never a loopback address, so that target always means
// "not found". The verdict is made again without it.
func dropUnknownGateway(rep *filternet.Report) {
	host, _, err := net.SplitHostPort(rep.Speedtest.LocalGateway.Target)
	if err != nil {
		return
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return
	}
	// OK, as the report shows a tier that is not as a fault of the user's network
	rep.Speedtest.LocalGateway = filternet.LatencyTier{
		Label:  rep.Speedtest.LocalGateway.Label,
		Target: "not measured (gateway unknown)",
		OK:     true,
	}
	rep.Summary = filternet.BuildDiagnosisSummary(rep)
	// The finding on the operator's access network compares the gateway with the domestic servers: it would
	// tell of 0% loss at a gateway nothing measured.
	for i, finding := range rep.Summary.FindingsEN {
		rep.Summary.FindingsEN[i] = strings.Replace(finding, "Local GW 0.0% loss (0.0 ms)", "Local GW not measured (a weak Wi-Fi is possible too)", 1)
	}
	for i, finding := range rep.Summary.FindingsFA {
		rep.Summary.FindingsFA[i] = strings.Replace(finding, "گیت‌وی محلی 0.0% افت (0.0 ms)", "گیت‌وی محلی اندازه‌گیری نشد (شاید Wi-Fi هم ضعیف باشد)", 1)
	}
}

// filternetRegion is the region config to use: the code the app sent, cleaned by FilterNet
// (lower case, letters, digits, - and _, at most 16), or global when empty. Any region FilterNet
// has a config for works without a new Hiddify release.
func filternetRegion(region string) string {
	return filternet.NormalizeRegion(region)
}

// filternetStage is the stage the app is told. FilterNet reports the parts of its probes as stages
// of their own (dpi, cloud); in the API they are all "probes", which the app has a text for. The
// event's detail still names the part.
func filternetStage(stage string) string {
	switch stage {
	case "dpi", "cloud":
		return "probes"
	}
	return stage
}
