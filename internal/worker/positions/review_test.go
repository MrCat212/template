package positions

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/MrCat212/template/internal/domain/trip"
	"github.com/MrCat212/template/internal/gateway/push"
)

func reviewPool(t *testing.T, finder tripFinder, requester positionRequester, cfg Config, logger *slog.Logger) (*Pool, *sdkmetric.ManualReader) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	t.Cleanup(func() {
		if err := provider.Shutdown(context.Background()); err != nil {
			t.Errorf("shutdown meter provider: %v", err)
		}
	})
	p, err := New(finder, requester, logger, cfg, newManualTicker())
	if err != nil {
		t.Fatal(err)
	}
	p.metrics, err = newPoolMetricsWithMeter(provider.Meter("review"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { testStop(t, p) })
	return p, reader
}

func reviewMetricResults(t *testing.T, reader *sdkmetric.ManualReader, name string) map[string]int64 {
	t.Helper()
	var collected metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &collected); err != nil {
		t.Fatal(err)
	}
	results := make(map[string]int64)
	for _, scope := range collected.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != name {
				continue
			}
			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("expected sum for %s, got %T", name, instrument.Data)
			}
			for _, point := range sum.DataPoints {
				for _, attr := range point.Attributes.ToSlice() {
					if attr.Key == "result" {
						results[attr.Value.AsString()] += point.Value
					}
				}
			}
		}
	}
	return results
}

func assertReviewRequests(t *testing.T, reader *sdkmetric.ManualReader, want map[string]int64) {
	t.Helper()
	got := reviewMetricResults(t, reader, "tripgo.position_requests")
	if !maps.Equal(got, want) {
		t.Errorf("request results = %v, want %v", got, want)
	}
}

func enqueueReview(t *testing.T, p *Pool, item trip.StaleTrip) {
	t.Helper()
	if got := p.enqueue(context.Background(), item); got != resultQueued {
		t.Fatalf("enqueue %s: %s", item.ID, got)
	}
}

func TestWorkerRecoversFromPushPanic(t *testing.T) {
	base := time.Now().Add(-time.Hour)
	first := trip.StaleTrip{ID: uuid.New(), LastActivityAt: base}
	second := trip.StaleTrip{ID: uuid.New(), LastActivityAt: base.Add(time.Minute)}
	calls := make(chan uuid.UUID, 3)
	var logs bytes.Buffer
	firstCall := true // only accessed by the single worker
	p, reader := reviewPool(t, finderFunc(emptyFinder), requesterFunc(func(_ context.Context, item trip.StaleTrip) error {
		calls <- item.ID
		if item.ID == first.ID && firstCall {
			firstCall = false
			panic("push gateway panic")
		}
		return nil
	}), testConfig(), slog.New(slog.NewTextHandler(&logs, nil)))

	enqueueReview(t, p, first)
	enqueueReview(t, p, second)
	p.Start()
	for _, want := range []uuid.UUID{first.ID, second.ID} {
		if got := waitID(t, calls); got != want {
			t.Fatalf("worker got %s, want %s", got, want)
		}
	}
	// The second call can only start after the first job's recovery and
	// cleanup. The failed trip must not remain stuck in pending.
	enqueueReview(t, p, first)
	if got := waitID(t, calls); got != first.ID {
		t.Fatalf("retry got %s, want %s", got, first.ID)
	}
	testStop(t, p)
	if len(p.pending) != 0 {
		t.Fatalf("pending contains %d completed jobs", len(p.pending))
	}
	if !strings.Contains(logs.String(), "push gateway panic") ||
		!strings.Contains(logs.String(), "stack=") ||
		!strings.Contains(logs.String(), "runtime/debug.Stack") {
		t.Error("panic log is missing the panic value or stack")
	}
	assertReviewRequests(t, reader, map[string]int64{resultError: 1, resultSuccess: 2})
}

func TestPushDeadlineMetricIsError(t *testing.T) {
	cfg := testConfig()
	cfg.RequestTimeout = 20 * time.Millisecond
	p, reader := reviewPool(t, finderFunc(emptyFinder), requesterFunc(func(ctx context.Context, _ trip.StaleTrip) error {
		<-ctx.Done()
		return ctx.Err()
	}), cfg, testLogger())
	p.Start()
	enqueueReview(t, p, trip.StaleTrip{ID: uuid.New()})
	testStop(t, p)
	assertReviewRequests(t, reader, map[string]int64{resultError: 1})
}

func TestPushHTTPTimeoutMetricIsError(t *testing.T) {
	// Hold the real HTTP response until the client's deadline. Channels are
	// used for synchronization; the test does not sleep for a fixed delay.
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		entered <- struct{}{}
		<-release
		w.WriteHeader(http.StatusAccepted)
	}))
	t.Cleanup(func() { close(release); server.Close() })
	client, err := push.New(server.URL, 240*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	cfg := testConfig()
	cfg.RequestTimeout = 240 * time.Millisecond
	p, reader := reviewPool(t, finderFunc(emptyFinder), client, cfg, testLogger())
	p.Start()
	enqueueReview(t, p, trip.StaleTrip{ID: uuid.New(), DriverID: uuid.New()})
	testStop(t, p)
	select {
	case <-entered:
	default:
		t.Fatal("HTTP server did not receive the push")
	}
	assertReviewRequests(t, reader, map[string]int64{resultError: 1})
}

func TestReceivedCoordinateCancellationMetric(t *testing.T) {
	started := make(chan uuid.UUID, 1)
	p, reader := reviewPool(t, finderFunc(emptyFinder), requesterFunc(func(ctx context.Context, item trip.StaleTrip) error {
		started <- item.ID
		<-ctx.Done()
		return ctx.Err()
	}), testConfig(), testLogger())
	p.Start()
	item := trip.StaleTrip{ID: uuid.New()}
	enqueueReview(t, p, item)
	waitID(t, started)
	p.Cancel(item.ID)
	testStop(t, p)
	assertReviewRequests(t, reader, map[string]int64{resultCancelled: 1})
}

func TestShutdownCancellationMetricIsError(t *testing.T) {
	started := make(chan uuid.UUID, 1)
	p, reader := reviewPool(t, finderFunc(emptyFinder), requesterFunc(func(ctx context.Context, item trip.StaleTrip) error {
		started <- item.ID
		<-ctx.Done()
		return ctx.Err()
	}), testConfig(), testLogger())
	p.Start()
	enqueueReview(t, p, trip.StaleTrip{ID: uuid.New()})
	waitID(t, started)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := p.Stop(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("stop error = %v, want deadline exceeded", err)
	}
	assertReviewRequests(t, reader, map[string]int64{resultError: 1})
}

func TestDroppedOnlyInStaleChecks(t *testing.T) {
	base := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name       string
		incomingAt time.Time
		want       map[string]int64
	}{
		{name: "reject newer", incomingAt: base.Add(time.Minute), want: map[string]int64{resultDropped: 1}},
		{name: "evict newer", incomingAt: base.Add(-time.Minute), want: map[string]int64{resultQueued: 1, resultDropped: 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := testConfig()
			cfg.QueueSize = 1
			incoming := trip.StaleTrip{ID: uuid.New(), LastActivityAt: tc.incomingAt}
			finder := finderFunc(func(context.Context, time.Duration) ([]trip.StaleTrip, error) {
				return []trip.StaleTrip{incoming}, nil
			})
			p, reader := reviewPool(t, finder, requesterFunc(noOpRequester), cfg, testLogger())
			enqueueReview(t, p, trip.StaleTrip{ID: uuid.New(), LastActivityAt: base})
			// No workers are started: the queue is deterministically full.
			p.scanOnce(context.Background())
			if got := reviewMetricResults(t, reader, "tripgo.stale_checks"); !maps.Equal(got, tc.want) {
				t.Errorf("stale results = %v, want %v", got, tc.want)
			}
			assertReviewRequests(t, reader, map[string]int64{})
		})
	}
}
