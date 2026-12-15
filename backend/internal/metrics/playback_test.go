package metrics

import (
	"context"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestPlaybackMetricsCountOutcomesAndMeasureSuccessfulOpens(t *testing.T) {
	ctx := context.Background()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() {
		otel.SetMeterProvider(previous)
		resetInstrumentsForTest()
		_ = provider.Shutdown(ctx)
	})
	get()
	opened := map[string]string{"source": "plugin", "event": "opened"}
	initial := collectMetrics(t, reader)
	if got := findInt64MetricValue(t, initial, playbackEventsName, opened); got != 0 {
		t.Fatalf("initial opened counter = %d, want 0", got)
	}
	assertPlaybackHistogramCounts(t, initial, 0)
	RecordPlaybackEvent(ctx, "opened", "plugin", 1500*time.Millisecond)
	RecordPlaybackEvent(ctx, "open_failed", "plugin", 2*time.Second)
	RecordPlaybackEvent(ctx, "started", "upload", 0)
	rm := collectMetrics(t, reader)
	for _, labels := range []map[string]string{opened, {"source": "plugin", "event": "open_failed"}, {"source": "upload", "event": "started"}} {
		if got := findInt64MetricValue(t, rm, playbackEventsName, labels); got != 1 {
			t.Fatalf("counter with %v = %d, want 1", labels, got)
		}
	}
	if got := findFloat64HistogramSum(t, rm, playbackOpenDurationName, map[string]string{"source": "plugin"}); got != 1.5 {
		t.Fatalf("sum of successful open times = %f seconds, want 1.5", got)
	}
	assertPlaybackHistogramCounts(t, rm, 1)
}

func assertPlaybackHistogramCounts(t *testing.T, data metricdata.ResourceMetrics, pluginCount uint64) {
	t.Helper()
	for _, scope := range data.ScopeMetrics {
		for _, instrument := range addPlaybackHistogramBaselines(scope.Metrics) {
			if instrument.Name != playbackOpenDurationName {
				continue
			}
			points := instrument.Data.(metricdata.Histogram[float64]).DataPoints
			want := map[string]uint64{"plugin": pluginCount, "upload": 0, "unknown": 0}
			for _, point := range points {
				attr, _ := point.Attributes.Value(attribute.Key("source"))
				source := attr.AsString()
				count, ok := want[source]
				if !ok || point.Count != count || len(point.BucketCounts) != len(playbackOpenDurationBounds)+1 {
					t.Fatalf("unexpected histogram point for %q: %+v", source, point)
				}
				delete(want, source)
			}
			if len(want) != 0 {
				t.Fatalf("missing histogram sources: %v", want)
			}
			return
		}
	}
	t.Fatal("playback histogram missing")
}
