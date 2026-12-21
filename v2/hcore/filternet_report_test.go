package hcore

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/v7lthronyx1/filternet/pkg/filternet"
)

func TestFilternetRegionForwardsAnyNormalizedCode(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"ir", "ir"},
		{"cn", "cn"},
		{"ru", "ru"},
		{"tr", "tr"},
		{"af", "af"},
		{"id", "id"},
		{"br", "br"},
		{" TR ", "tr"},
		{"other", "global"},
		{"", "global"},
	}
	for _, tc := range cases {
		if got := filternetRegion(tc.in); got != tc.want {
			t.Errorf("filternetRegion(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRunFilternetReportStreamsProgressAndHTML(t *testing.T) {
	var captured filternet.Options
	mockRun := func(ctx context.Context, opts filternet.Options) (*filternet.Report, error) {
		captured = opts
		if opts.OnProgress != nil {
			opts.OnProgress(filternet.Progress{Stage: "region", Percent: 5, Detail: "resolving"})
			opts.OnProgress(filternet.Progress{Stage: "probes", Percent: 25, Detail: "probing"})
			opts.OnProgress(filternet.Progress{Stage: "done", Percent: 100, Detail: "done"})
		}
		return &filternet.Report{
			App:                filternet.AppName,
			Brand:              filternet.Brand,
			Author:             filternet.Author,
			Version:            filternet.Version,
			RepoURL:            filternet.RepoURL,
			Region:             opts.Region,
			RegionConfigSource: "github",
			Lang:               opts.Lang,
			Summary: filternet.DiagnosisSummary{
				RootCauseVerdict: "ISP_CORE_FILTERING_CONFIRMED",
				HealthScore:      18,
			},
		}, nil
	}

	var events []*FilternetReportEvent
	send := func(ev *FilternetReportEvent) error {
		events = append(events, ev)
		return nil
	}

	req := &FilternetReportRequest{
		Region: "tr",
		Lang:   "fa",
		Quick:  true,
	}
	err := runFilternetReport(context.Background(), req, "/tmp/fn-cache", mockRun, send)
	if err != nil {
		t.Fatalf("runFilternetReport returned error: %v", err)
	}
	if captured.Region != "tr" || captured.Lang != "fa" || captured.CacheDir != "/tmp/fn-cache" || !captured.RedactIP || !captured.Quick {
		t.Fatalf("unexpected filternet.Options: %+v", captured)
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 events (region, probes, done), got %d", len(events))
	}
	if events[0].Done || events[0].Stage != "region" || events[1].Done || events[1].Stage != "probes" {
		t.Fatalf("unexpected progress events: %+v %+v", events[0], events[1])
	}
	last := events[2]
	if !last.Done || last.Percent != 100 || last.Stage != "done" {
		t.Fatalf("unexpected final event: %+v", last)
	}
	if !bytes.Contains(last.Html, []byte("FilterNet")) {
		t.Fatalf("expected rendered HTML to contain FilterNet, got %d bytes", len(last.Html))
	}
}

func TestRunFilternetReportCancelledDropsPartial(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	mockRun := func(runCtx context.Context, opts filternet.Options) (*filternet.Report, error) {
		cancel()
		return &filternet.Report{App: filternet.AppName}, nil
	}

	var events []*FilternetReportEvent
	send := func(ev *FilternetReportEvent) error {
		events = append(events, ev)
		return nil
	}

	err := runFilternetReport(ctx, &FilternetReportRequest{Region: "ir", Lang: "en"}, "/tmp/fn-cache", mockRun, send)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	for _, ev := range events {
		if ev.Done {
			t.Fatalf("unexpected done event on cancelled run: %+v", ev)
		}
	}
}
