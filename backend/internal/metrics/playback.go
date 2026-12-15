package metrics

import (
	"context"
	"slices"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

const playbackEventsName = "playback.events"
const playbackOpenDurationName = "playback.open.duration"
const playbackOpenDurationDescription = "Browser token lookup, download and decode time for a successful recording load"

var playbackSources = []string{"plugin", "upload", "unknown"}
var playbackEventNames = []string{"opened", "open_failed", "started"}
var playbackOpenDurationBounds = []float64{.1, .25, .5, 1, 2, 3, 5, 8, 12, 20, 30, 60, 120, 300, 600, 1800, 3600}

func playbackEventAttributes(event, source string) metric.MeasurementOption {
	return metric.WithAttributes(attribute.String("event", event), attribute.String("source", source))
}

// RecordPlaybackEvent exports only the fixed event and source vocabularies.
func RecordPlaybackEvent(ctx context.Context, event, source string, elapsed time.Duration) {
	event = fixedLabel(event, playbackEventNames...)
	if event == "other" {
		return
	}
	source = fixedLabel(source, playbackSources...)
	if source == "other" {
		source = "unknown"
	}
	i := get()
	i.playbackEvents.Add(ctx, 1, playbackEventAttributes(event, source))
	if event == "opened" {
		i.playbackOpenDuration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(attribute.String("source", source)))
	}
}

type playbackBaselineExporter struct{ sdkmetric.Exporter }

// WithPlaybackHistogramBaselines publishes empty histogram buckets before the
// first real timing for each source so Prometheus can count that first timing.
// The SDK creates histogram series only after a Record call, which would add
// an artificial observation if used to initialize the series.
func WithPlaybackHistogramBaselines(exporter sdkmetric.Exporter) sdkmetric.Exporter {
	return playbackBaselineExporter{exporter}
}

func (e playbackBaselineExporter) Export(ctx context.Context, data *metricdata.ResourceMetrics) error {
	for i, scope := range data.ScopeMetrics {
		if scope.Scope.Name != "flightstrips" {
			continue
		}
		withBaselines := *data
		withBaselines.ScopeMetrics = slices.Clone(data.ScopeMetrics)
		withBaselines.ScopeMetrics[i].Metrics = addPlaybackHistogramBaselines(scope.Metrics)
		return e.Exporter.Export(ctx, &withBaselines)
	}
	return e.Exporter.Export(ctx, data)
}

func addPlaybackHistogramBaselines(instruments []metricdata.Metrics) []metricdata.Metrics {
	eventIndex := slices.IndexFunc(instruments, func(m metricdata.Metrics) bool { return m.Name == playbackEventsName })
	if eventIndex < 0 {
		return instruments
	}
	events := instruments[eventIndex].Data.(metricdata.Sum[int64])
	if len(events.DataPoints) == 0 {
		return instruments
	}
	histIndex := slices.IndexFunc(instruments, func(m metricdata.Metrics) bool { return m.Name == playbackOpenDurationName })
	histogram := metricdata.Histogram[float64]{Temporality: events.Temporality}
	if histIndex >= 0 {
		histogram = instruments[histIndex].Data.(metricdata.Histogram[float64])
	}
	points := slices.Clone(histogram.DataPoints)
	clock := events.DataPoints[0]
	for _, source := range playbackSources {
		attrs := attribute.NewSet(attribute.String("source", source))
		if slices.ContainsFunc(points, func(p metricdata.HistogramDataPoint[float64]) bool { return p.Attributes.Equals(&attrs) }) {
			continue
		}
		points = append(points, metricdata.HistogramDataPoint[float64]{
			Attributes: attrs, StartTime: clock.StartTime, Time: clock.Time,
			Bounds: playbackOpenDurationBounds, BucketCounts: make([]uint64, len(playbackOpenDurationBounds)+1),
		})
	}
	if len(points) == len(histogram.DataPoints) {
		return instruments
	}
	histogram.DataPoints = points
	instruments = slices.Clone(instruments)
	histogramMetric := metricdata.Metrics{
		Name: playbackOpenDurationName, Description: playbackOpenDurationDescription, Unit: "s", Data: histogram,
	}
	if histIndex < 0 {
		return append(instruments, histogramMetric)
	}
	instruments[histIndex] = histogramMetric
	return instruments
}
