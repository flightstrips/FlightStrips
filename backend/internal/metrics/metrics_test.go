package metrics

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func resetInstrumentsForTest() {
	once = sync.Once{}
	inst = nil
}

func TestConnectionFailureLabelsCannotIntroduceUnboundedCardinality(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() {
		otel.SetMeterProvider(previous)
		resetInstrumentsForTest()
		_ = provider.Shutdown(context.Background())
	})
	RecordConnectionEvent(context.Background(), "frontend", "read_timeout")
	RecordConnectionEvent(context.Background(), "cid-123456", "ray-unique")
	rm := collectMetrics(t, reader)
	if got := findInt64MetricValue(t, rm, "websocket.connection.events", map[string]string{"source": "frontend", "event": "read_timeout"}); got != 1 {
		t.Fatalf("failure count = %d", got)
	}
	if got := findInt64MetricValue(t, rm, "websocket.connection.events", map[string]string{"source": "other", "event": "other"}); got != 1 {
		t.Fatalf("bounded fallback count = %d", got)
	}
	for _, scope := range rm.ScopeMetrics {
		for _, metric := range scope.Metrics {
			if metric.Name != "websocket.connection.events" {
				continue
			}
			for _, point := range metric.Data.(metricdata.Sum[int64]).DataPoints {
				if point.Attributes.Len() != 2 {
					t.Fatalf("unexpected diagnostic metric labels: %v", point.Attributes)
				}
			}
		}
	}
}

func collectMetrics(t *testing.T, reader *sdkmetric.ManualReader) metricdata.ResourceMetrics {
	t.Helper()

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatalf("collect metrics: %v", err)
	}
	return rm
}

func attributesMatch(set attribute.Set, want map[string]string) bool {
	// Emit rather than AsString so non-string attributes, such as the boolean
	// notify flag on CDM recalculations, are comparable too.
	actual := map[string]string{}
	for _, kv := range set.ToSlice() {
		actual[string(kv.Key)] = kv.Value.Emit()
	}

	for key, wantValue := range want {
		if actual[key] != wantValue {
			return false
		}
	}
	return true
}

func findInt64MetricValue(t *testing.T, rm metricdata.ResourceMetrics, metricName string, want map[string]string) int64 {
	t.Helper()

	for _, scope := range rm.ScopeMetrics {
		for _, metric := range scope.Metrics {
			if metric.Name != metricName {
				continue
			}

			switch data := metric.Data.(type) {
			case metricdata.Sum[int64]:
				for _, point := range data.DataPoints {
					if attributesMatch(point.Attributes, want) {
						return point.Value
					}
				}
			case metricdata.Gauge[int64]:
				for _, point := range data.DataPoints {
					if attributesMatch(point.Attributes, want) {
						return point.Value
					}
				}
			}
		}
	}

	t.Fatalf("metric %q with attributes %v not found", metricName, want)
	return 0
}

func findFloat64HistogramSum(t *testing.T, rm metricdata.ResourceMetrics, metricName string, want map[string]string) float64 {
	t.Helper()

	for _, scope := range rm.ScopeMetrics {
		for _, metric := range scope.Metrics {
			if metric.Name != metricName {
				continue
			}

			if data, ok := metric.Data.(metricdata.Histogram[float64]); ok {
				for _, point := range data.DataPoints {
					if attributesMatch(point.Attributes, want) {
						return point.Sum
					}
				}
			}
		}
	}

	t.Fatalf("metric %q with attributes %v not found", metricName, want)
	return 0
}

func findInt64Histogram(t *testing.T, rm metricdata.ResourceMetrics, metricName string, want map[string]string) metricdata.HistogramDataPoint[int64] {
	t.Helper()
	for _, scope := range rm.ScopeMetrics {
		for _, recorded := range scope.Metrics {
			if recorded.Name != metricName {
				continue
			}
			if data, ok := recorded.Data.(metricdata.Histogram[int64]); ok {
				for _, point := range data.DataPoints {
					if attributesMatch(point.Attributes, want) {
						return point
					}
				}
			}
		}
	}
	t.Fatalf("metric %q with attributes %v not found", metricName, want)
	return metricdata.HistogramDataPoint[int64]{}
}

func TestPayloadMetricsRecordSerializedBytesWithBoundedDimensions(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() { otel.SetMeterProvider(previousProvider); resetInstrumentsForTest() })

	MessageReceived(context.Background(), "live", "ekch", "frontend", "strip_update", "0.16.0", 89)
	RecordOutboundPayload(context.Background(), "frontend", "strip_update", 137)
	RecordOutboundPayload(context.Background(), "euroscope", "backend_sync", 2048)
	rm := collectMetrics(t, reader)

	for _, test := range []struct {
		direction, source, messageType, metricName string
		size                                       int64
	}{
		{direction: "inbound", source: "frontend", messageType: "strip_update", metricName: "websocket.message.bytes.received", size: 89},
		{direction: "outbound", source: "frontend", messageType: "strip_update", metricName: "websocket.message.bytes.sent", size: 137},
		{direction: "outbound", source: "euroscope", messageType: "backend_sync", metricName: "websocket.message.bytes.sent", size: 2048},
	} {
		attrs := map[string]string{"direction": test.direction, "source": test.source, "type": test.messageType}
		if got := findInt64MetricValue(t, rm, test.metricName, attrs); got != test.size {
			t.Fatalf("%s %s payload byte counter = %d, want %d", test.direction, test.source, got, test.size)
		}
		point := findInt64Histogram(t, rm, "websocket.message.size.bytes", attrs)
		if point.Count != 1 || point.Sum != test.size {
			t.Fatalf("%s %s payload histogram count/sum = %d/%d, want 1/%d", test.direction, test.source, point.Count, point.Sum, test.size)
		}
		if point.Attributes.Len() != 3 {
			t.Fatalf("payload metrics have %d dimensions, want only direction, source, and type", point.Attributes.Len())
		}
	}
}

func TestPayloadHistogramRetainsOversizedMessages(t *testing.T) {
	reader := newTestReader(t)
	const upper = 512 * 1024
	for _, size := range []int{upper, upper + 1, 2 * upper} {
		RecordOutboundPayload(context.Background(), "euroscope", "backend_sync", size)
	}
	rm := collectMetrics(t, reader)
	attrs := map[string]string{"direction": "outbound", "source": "euroscope", "type": "backend_sync"}
	point := findInt64Histogram(t, rm, "websocket.message.size.bytes", attrs)
	wantBounds := []float64{64, 128, 256, 512, 1024, 2048, 4096, 8192, 16384, 32768, 65536, 131072, 262144, upper}
	if !slices.Equal(point.Bounds, wantBounds) {
		t.Fatalf("payload bounds = %v, want %v", point.Bounds, wantBounds)
	}
	if got := point.BucketCounts[len(wantBounds)-1:]; !slices.Equal(got, []uint64{1, 2}) {
		t.Fatalf("last finite and overflow buckets = %v, want [1 2]", got)
	}
	const total = 4*upper + 1
	if point.Count != 3 || point.Sum != total {
		t.Fatalf("payload count/sum = %d/%d, want 3/%d", point.Count, point.Sum, total)
	}
	if got := findInt64MetricValue(t, rm, "websocket.message.bytes.sent", attrs); got != total {
		t.Fatalf("bytes sent = %d, want %d", got, total)
	}
}

func TestConnectionAndClientMetricsUseReadableLabels(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() {
		otel.SetMeterProvider(previousProvider)
		resetInstrumentsForTest()
	})

	ConnectionOpened(context.Background(), "live", "ekch", "frontend", "ekch_del", "0.16.0")
	ConnectionClosed(context.Background(), "live", "ekch", "frontend", "ekch_del", "0.16.0")

	rm := collectMetrics(t, reader)

	totalValue := findInt64MetricValue(t, rm, "websocket.connections.active", map[string]string{
		"session_name":   "LIVE",
		"airport":        "EKCH",
		"source":         "frontend",
		"client_version": "0.16.0",
	})
	if totalValue != 0 {
		t.Fatalf("expected connection up/down counter to net to 0, got %d", totalValue)
	}

	clientValue := findInt64MetricValue(t, rm, "websocket.clients.active", map[string]string{
		"session_name":   "LIVE",
		"airport":        "EKCH",
		"source":         "frontend",
		"callsign":       "EKCH_DEL",
		"client_version": "0.16.0",
	})
	if clientValue != 0 {
		t.Fatalf("expected client up/down counter to net to 0, got %d", clientValue)
	}
}

func TestMasterClientMetricTracksCurrentCallsign(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() {
		otel.SetMeterProvider(previousProvider)
		resetInstrumentsForTest()
	})

	MasterClientAssigned(context.Background(), "live", "ekch", "ekch_a_twr", "0.16.0")
	MasterClientCleared(context.Background(), "live", "ekch", "ekch_a_twr", "0.16.0")
	MasterClientAssigned(context.Background(), "live", "ekch", "ekch_d_twr", "0.16.1")

	rm := collectMetrics(t, reader)

	if got := findInt64MetricValue(t, rm, "euroscope.master_client.active", map[string]string{
		"session_name":   "LIVE",
		"airport":        "EKCH",
		"callsign":       "EKCH_A_TWR",
		"client_version": "0.16.0",
	}); got != 0 {
		t.Fatalf("expected previous master gauge to net to 0, got %d", got)
	}

	if got := findInt64MetricValue(t, rm, "euroscope.master_client.active", map[string]string{
		"session_name":   "LIVE",
		"airport":        "EKCH",
		"callsign":       "EKCH_D_TWR",
		"client_version": "0.16.1",
	}); got != 1 {
		t.Fatalf("expected current master gauge to be 1, got %d", got)
	}
}

func TestPlaybackSessionMetricsCombineOnlyAdditiveMeasurements(t *testing.T) {
	reader := newTestReader(t)
	ctx := context.Background()
	sessions := []string{" playback_a ", "PLAYBACK_B"}
	for i, session := range sessions {
		ConnectionOpened(ctx, session, "ekch", "frontend", "EKCH_DEL", "1")
		MessageReceived(ctx, session, "ekch", "frontend", "sync", "1", 42)
		PositionQueueDepth(ctx, session, "ekch", i+1)
		RecordTrafficSnapshot(ctx, session, "ekch", int64(i+1), 0, 0, 0)
		RecordSATRelevantFlights(ctx, session, "ekch", i+3, 0)
	}
	for _, session := range []string{"live", "sweatbox_a"} {
		PositionQueueDepth(ctx, session, "ekch", 1)
	}
	PositionQueueDepth(ctx, "playback_a", "ekbi", 4)
	rm := collectMetrics(t, reader)
	playback := map[string]string{"session_name": "PLAYBACK", "airport": "EKCH"}
	if got := findInt64MetricValue(t, rm, "websocket.messages.received", playback); got != 2 {
		t.Fatalf("playback messages = %d, want 2", got)
	}
	for _, test := range []struct {
		session, airport string
		count            uint64
		sum              int64
	}{
		{"PLAYBACK", "EKCH", 2, 3}, {"PLAYBACK", "EKBI", 1, 4},
		{"LIVE", "EKCH", 1, 1}, {"SWEATBOX_A", "EKCH", 1, 1},
	} {
		attrs := map[string]string{"session_name": test.session, "airport": test.airport}
		point := findInt64Histogram(t, rm, "websocket.position.queue.depth", attrs)
		if point.Count != test.count || point.Sum != test.sum {
			t.Fatalf("%v queue count/sum = %d/%d, want %d/%d", attrs, point.Count, point.Sum, test.count, test.sum)
		}
	}
	for i, session := range []string{"PLAYBACK_A", "PLAYBACK_B"} {
		attrs := map[string]string{"session_name": session, "airport": "EKCH"}
		if got := findInt64MetricValue(t, rm, "traffic.aircraft.on_stand", attrs); got != int64(i+1) {
			t.Fatalf("%s on stand = %d, want %d", session, got, i+1)
		}
		attrs["state"] = "online"
		if got := findInt64MetricValue(t, rm, "sat.vatsim.records", attrs); got != int64(i+3) {
			t.Fatalf("%s online = %d, want %d", session, got, i+3)
		}
	}
	for remaining := len(sessions); remaining >= 0; remaining-- {
		for _, name := range []string{"websocket.connections.active", "websocket.clients.active"} {
			if got := findInt64MetricValue(t, rm, name, playback); got != int64(remaining) {
				t.Fatalf("%s = %d, want %d", name, got, remaining)
			}
		}
		if remaining > 0 {
			ConnectionClosed(ctx, sessions[remaining-1], "ekch", "frontend", "EKCH_DEL", "1")
			rm = collectMetrics(t, reader)
		}
	}
}

func TestPDCAndTrafficMetricsUseSessionNameAndAirport(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() {
		otel.SetMeterProvider(previousProvider)
		resetInstrumentsForTest()
	})

	PDCRequestReceived(context.Background(), "playback", "ekch", "web")
	PDCRequestOutcome(context.Background(), "playback", "ekch", "web", "requested_manual_review")
	PDCStateChange(context.Background(), "playback", "ekch", "REQUESTED")
	RecordTrafficSnapshot(context.Background(), "playback", "ekch", 3, 2, 1, 4)

	rm := collectMetrics(t, reader)

	if got := findInt64MetricValue(t, rm, "pdc.requests.received", map[string]string{
		"session_name": "PLAYBACK",
		"airport":      "EKCH",
		"channel":      "WEB",
	}); got != 1 {
		t.Fatalf("expected received counter 1, got %d", got)
	}

	if got := findInt64MetricValue(t, rm, "pdc.requests.outcomes", map[string]string{
		"session_name": "PLAYBACK",
		"airport":      "EKCH",
		"channel":      "WEB",
		"outcome":      "requested_manual_review",
	}); got != 1 {
		t.Fatalf("expected outcome counter 1, got %d", got)
	}

	if got := findInt64MetricValue(t, rm, "pdc.state_changes", map[string]string{
		"session_name": "PLAYBACK",
		"airport":      "EKCH",
		"state":        "REQUESTED",
	}); got != 1 {
		t.Fatalf("expected state change counter 1, got %d", got)
	}

	if got := findInt64MetricValue(t, rm, "traffic.departures.rate_15m", map[string]string{
		"session_name": "PLAYBACK",
		"airport":      "EKCH",
	}); got != 4 {
		t.Fatalf("expected departure traffic gauge 4, got %d", got)
	}
}

func TestEuroscopeSyncMetricsUseSessionNameAndAirport(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() {
		otel.SetMeterProvider(previousProvider)
		resetInstrumentsForTest()
	})

	RecordEuroscopeSync(context.Background(), "live", "ekch", "0.16.0", 12, 4, 3, 1, 9, 150*time.Millisecond)

	rm := collectMetrics(t, reader)

	attrs := map[string]string{
		"session_name":   "LIVE",
		"airport":        "EKCH",
		"client_version": "0.16.0",
	}

	if got := findInt64MetricValue(t, rm, "euroscope.sync.input_strips", attrs); got != 12 {
		t.Fatalf("expected strip input counter 12, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "euroscope.sync.input_controllers", attrs); got != 4 {
		t.Fatalf("expected controller input counter 4, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "euroscope.sync.changed_strips", attrs); got != 3 {
		t.Fatalf("expected changed strip counter 3, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "euroscope.sync.changed_controllers", attrs); got != 1 {
		t.Fatalf("expected changed controller counter 1, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "euroscope.sync.db_operations", attrs); got != 9 {
		t.Fatalf("expected db operations counter 9, got %d", got)
	}
	if got := findFloat64HistogramSum(t, rm, "euroscope.sync.duration", attrs); got != 0.15 {
		t.Fatalf("expected sync duration histogram sum 0.15, got %f", got)
	}
}

func TestSATMetricsAvoidPersonalDataDimensions(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() { otel.SetMeterProvider(previousProvider); resetInstrumentsForTest() })

	ctx := context.Background()
	RecordSATFeedSnapshot(ctx, 5*time.Second, 7, 3)
	RecordSATAssignment(ctx, "ASSIGNED", "AUTOMATIC", "airline_rule", 2)
	RecordSATOutcome(ctx, "no_compatible_stand", "ARRIVAL")
	RecordSATConflict(ctx, "database_contention")
	RecordSATExpiration(ctx, "DEPARTURE", "RESERVED")
	RecordSATReconciliation(ctx, 250*time.Millisecond, "success")
	RecordSATReconciliationPasses(ctx, 2, false)
	rm := collectMetrics(t, reader)

	if got := findInt64MetricValue(t, rm, "sat.assignments", map[string]string{"stage": "ASSIGNED", "source": "AUTOMATIC", "category": "airline_rule"}); got != 1 {
		t.Fatalf("expected assignment counter 1, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "sat.allocation.outcomes", map[string]string{"outcome": "no_compatible_stand", "category": "ARRIVAL"}); got != 1 {
		t.Fatalf("expected outcome counter 1, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "sat.allocation.conflicts", map[string]string{"kind": "database_contention"}); got != 1 {
		t.Fatalf("expected conflict counter 1, got %d", got)
	}
	if got := findInt64MetricValue(t, rm, "sat.assignments.expired", map[string]string{"direction": "DEPARTURE", "stage": "RESERVED"}); got != 1 {
		t.Fatalf("expected expiration counter 1, got %d", got)
	}
}

func TestAMANMetricsBoundLabelsAndExcludeFlightIdentifiers(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	previousProvider := otel.GetMeterProvider()
	otel.SetMeterProvider(provider)
	resetInstrumentsForTest()
	t.Cleanup(func() { otel.SetMeterProvider(previousProvider); resetInstrumentsForTest() })

	ctx := context.Background()
	RecordAMANObservation(ctx, 3*time.Second, "SAS123")
	RecordAMANGeometryCache(ctx, "hit")
	RecordAMANRouteMaterialization(ctx, 20*time.Millisecond, "success")
	RecordAMANPredictor(ctx, 10*time.Millisecond, "high", "weather")
	RecordAMANPredictionDrift(ctx, "superstable", 2*time.Second)
	RecordAMANSequenceRevision(ctx)
	RecordAMANSequenceConflict(ctx, "revision")
	RecordAMANCommand(ctx, "accepted")
	RecordAMANFlightDegradation(ctx, "disconnected")
	RecordAMANSourceRefresh(ctx, "vatsim", "stale")
	RecordAMANPublicationFailure(ctx, "frontend")
	RecordAMANPredictionFilter(ctx, "filtered")
	RecordAMANPredictionFilter(ctx, "SAS123")
	RecordAMANGuidanceChange(ctx, -6*time.Minute, true, true)
	rm := collectMetrics(t, reader)

	if got := findInt64MetricValue(t, rm, "aman.geometry.cache", map[string]string{"outcome": "hit"}); got != 1 {
		t.Fatalf("geometry cache = %d, want 1", got)
	}
	if got := findInt64MetricValue(t, rm, "aman.commands", map[string]string{"outcome": "accepted"}); got != 1 {
		t.Fatalf("commands = %d, want 1", got)
	}
	if got := findFloat64HistogramSum(t, rm, "aman.observation.age", map[string]string{"state": "other"}); got != 3 {
		t.Fatalf("observation age = %f, want 3", got)
	}

	for _, scope := range rm.ScopeMetrics {
		for _, recorded := range scope.Metrics {
			if len(recorded.Name) < 5 || recorded.Name[:5] != "aman." {
				continue
			}
			for _, attrs := range metricAttributeSets(recorded.Data) {
				for _, attribute := range attrs.ToSlice() {
					if attribute.Value.AsString() == "SAS123" || string(attribute.Key) == "callsign" || string(attribute.Key) == "route" || string(attribute.Key) == "command_id" {
						t.Fatalf("AMAN metric %s contains unbounded attribute %s=%s", recorded.Name, attribute.Key, attribute.Value.AsString())
					}
				}
			}
		}
	}
}

func metricAttributeSets(data metricdata.Aggregation) []attribute.Set {
	var result []attribute.Set
	switch values := data.(type) {
	case metricdata.Sum[int64]:
		for _, point := range values.DataPoints {
			result = append(result, point.Attributes)
		}
	case metricdata.Histogram[float64]:
		for _, point := range values.DataPoints {
			result = append(result, point.Attributes)
		}
	}
	return result
}
