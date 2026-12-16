package hcore

import (
	"context"
	"embed"
	"errors"
	"strings"
	"time"

	"github.com/v7lthronyx1/filternet/pkg/filternet"
	"google.golang.org/grpc"
)

// filternetRegions are FilterNet's region configs (its regions/*.json, of the version in go.mod),
// embedded so the run never asks a server for them: FilterNet would fetch them from GitHub or
// jsDelivr, which a filtered network often blocks and which would let that repository change,
// without a new release, which servers every device probes and uploads to.
//
//go:embed filternet_regions/*.json
var filternetRegions embed.FS

// filternetReportTimeout bounds a whole run: the probes take about half a minute and the speed
// tests a few seconds each, but a network that drops packets makes every probe wait its timeout.
const filternetReportTimeout = 5 * time.Minute

// FilternetReport runs FilterNet (github.com/v7lthronyx1/filternet, by Aiden Azad) with no proxy,
// sends its progress, then the HTML report with done. The report goes back over gRPC, not as a
// file: the front core is another process than the app on desktop and macOS.
func (s *CoreService) FilternetReport(in *FilternetReportRequest, stream grpc.ServerStreamingServer[FilternetReportEvent]) error {
	return runFilternetReport(stream.Context(), in, filternetRunner, stream.Send)
}

// filternetRunner is filternet.Run; tests replace it.
var filternetRunner = filternet.Run

func runFilternetReport(
	ctx context.Context,
	in *FilternetReportRequest,
	run func(context.Context, filternet.Options) (*filternet.Report, error),
	send func(*FilternetReportEvent) error,
) error {
	ctx, cancel := context.WithTimeout(ctx, filternetReportTimeout)
	defer cancel()

	region := filternetRegion(in.GetRegion())
	regionJSON, err := filternetRegions.ReadFile("filternet_regions/" + region + ".json")
	if err != nil {
		return err
	}
	lang := "en"
	if in.GetLang() == "fa" {
		lang = "fa"
	}

	// FilterNet calls OnProgress from the goroutine that runs it, one call at a time. A failed send
	// means the app went away: the run is cancelled through ctx, and its error is returned.
	var sendErr error
	rep, err := run(ctx, filternet.Options{
		Lang:             lang,
		Region:           region,
		RegionConfigJSON: regionJSON,
		RedactIP:         true,
		Quick:            in.GetQuick(),
		OnProgress: func(p filternet.Progress) {
			if sendErr != nil || p.Stage == "done" {
				return
			}
			if err := send(&FilternetReportEvent{Stage: p.Stage, Percent: int32(p.Percent), Detail: p.Detail}); err != nil {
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
	html, err := filternet.RenderHTMLBytes(rep)
	if err != nil {
		return err
	}
	Log(LogLevel_INFO, LogType_CORE, "filternet report done: ", rep.Summary.RootCauseVerdict, ", health ", rep.Summary.HealthScore)
	return send(&FilternetReportEvent{Stage: "done", Percent: 100, Done: true, Html: html})
}

// filternetRegion is the region config to use: one FilterNet has, else global.
func filternetRegion(region string) string {
	switch r := strings.ToLower(strings.TrimSpace(region)); r {
	case "ir", "cn", "ru":
		return r
	default:
		return "global"
	}
}
