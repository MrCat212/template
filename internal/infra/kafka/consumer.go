package kafka

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/twmb/franz-go/pkg/kadm"
	"github.com/twmb/franz-go/pkg/kgo"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

//go:generate go tool mockgen -source=consumer.go -destination=consumer_mock_test.go -package=kafka

type commandHandler interface {
	Process(context.Context, *kgo.Record) error
}

type ConsumerConfig struct {
	Brokers     []string
	Topic       string
	Group       string
	Timeout     time.Duration
	BatchSize   int
	LagInterval time.Duration
}

type Consumer struct {
	cfg      ConsumerConfig
	handler  commandHandler
	logger   *slog.Logger
	lag      metric.Int64Gauge
	stopPoll context.CancelFunc
	stopWork context.CancelFunc
	done     chan struct{}
}

func NewConsumer(cfg ConsumerConfig, handler commandHandler, logger *slog.Logger) (*Consumer, error) {
	if len(cfg.Brokers) == 0 || cfg.Topic == "" || cfg.Group == "" || cfg.Timeout <= 0 || cfg.BatchSize <= 0 || cfg.LagInterval <= 0 {
		return nil, fmt.Errorf("invalid Kafka consumer configuration")
	}
	gauge, err := otel.Meter(instrumentationName).Int64Gauge("tripgo.consumer.lag", metric.WithUnit("{message}"))
	if err != nil {
		return nil, fmt.Errorf("create consumer lag metric: %w", err)
	}
	return &Consumer{cfg: cfg, handler: handler, logger: logger, lag: gauge, done: make(chan struct{})}, nil
}

func (c *Consumer) Start(ctx context.Context) {
	workCtx, stopWork := context.WithCancel(context.WithoutCancel(ctx))
	pollCtx, stopPoll := context.WithCancel(workCtx)
	c.stopWork, c.stopPoll = stopWork, stopPoll
	go c.run(pollCtx, workCtx)
}

func (c *Consumer) Close(ctx context.Context) error {
	c.stopPoll()
	defer c.stopWork()
	select {
	case <-c.done:
		return nil
	case <-ctx.Done():
		c.stopWork()
		<-c.done
		return ctx.Err()
	}
}

func (c *Consumer) run(pollCtx, workCtx context.Context) {
	defer close(c.done)
	for pollCtx.Err() == nil {
		if err := c.session(pollCtx, workCtx); err != nil && pollCtx.Err() == nil {
			c.logger.ErrorContext(workCtx, "Kafka consumer session failed", "error", err)
		}
		if pollCtx.Err() != nil {
			return
		}
		timer := time.NewTimer(time.Second)
		select {
		case <-pollCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func (c *Consumer) session(pollCtx, workCtx context.Context) error {
	client, err := kgo.NewClient(kgo.SeedBrokers(c.cfg.Brokers...), kgo.ConsumerGroup(c.cfg.Group),
		kgo.ConsumeTopics(c.cfg.Topic), kgo.ConsumeResetOffset(kgo.NewOffset().AtStart()),
		kgo.DisableAutoCommit(), kgo.BlockRebalanceOnPoll(), kgo.RequestTimeoutOverhead(c.cfg.Timeout))
	if err != nil {
		return fmt.Errorf("create Kafka consumer: %w", err)
	}
	defer client.CloseAllowingRebalance()
	nextLag := time.Now()
	admin := kadm.NewClient(client)
	for pollCtx.Err() == nil {
		if err := c.poll(pollCtx, workCtx, client); err != nil {
			return err
		}
		if pollCtx.Err() == nil && !time.Now().Before(nextLag) {
			c.updateLag(pollCtx, admin)
			nextLag = time.Now().Add(c.cfg.LagInterval)
		}
	}
	return nil
}

func (c *Consumer) poll(pollCtx, workCtx context.Context, client *kgo.Client) error {
	ctx, cancel := context.WithTimeout(pollCtx, c.cfg.LagInterval)
	fetches := client.PollRecords(ctx, c.cfg.BatchSize)
	cancel()
	defer client.AllowRebalance()
	records := fetches.Records()
	completed, processErr := c.processBatch(pollCtx, workCtx, records)
	var commitErr error
	if len(completed) != 0 {
		commitCtx, cancelCommit := context.WithTimeout(workCtx, c.cfg.Timeout)
		commitErr = client.CommitRecords(commitCtx, completed...)
		cancelCommit()
	}
	if err := errors.Join(processErr, commitErr); err != nil {
		return fmt.Errorf("process or commit Kafka batch: %w", err)
	}
	for _, fetchErr := range fetches.Errors() {
		if !errors.Is(fetchErr.Err, context.DeadlineExceeded) && !errors.Is(fetchErr.Err, context.Canceled) {
			return fmt.Errorf("fetch Kafka records: %w", fetchErr.Err)
		}
	}
	return nil
}

type partitionResult struct {
	last *kgo.Record
	err  error
}

func (c *Consumer) processBatch(pollCtx, workCtx context.Context, records []*kgo.Record) ([]*kgo.Record, error) {
	partitions := make(map[int32][]*kgo.Record)
	for _, record := range records {
		partitions[record.Partition] = append(partitions[record.Partition], record)
	}
	results := make(chan partitionResult, len(partitions))
	var wg sync.WaitGroup
	for _, partition := range partitions {
		wg.Add(1)
		go func(items []*kgo.Record) {
			defer wg.Done()
			results <- c.processPartition(pollCtx, workCtx, items)
		}(partition)
	}
	wg.Wait()
	close(results)
	completed := make([]*kgo.Record, 0, len(partitions))
	var batchErr error
	for result := range results {
		if result.last != nil {
			completed = append(completed, result.last)
		}
		batchErr = errors.Join(batchErr, result.err)
	}
	return completed, batchErr
}

func (c *Consumer) processPartition(pollCtx, workCtx context.Context, records []*kgo.Record) partitionResult {
	var result partitionResult
	for _, record := range records {
		if pollCtx.Err() != nil {
			break
		}
		if err := c.processRecord(workCtx, record); err != nil {
			result.err = err
			break
		}
		result.last = record
	}
	return result
}

func (c *Consumer) processRecord(ctx context.Context, record *kgo.Record) error {
	ctx = otel.GetTextMapPropagator().Extract(ctx, headerCarrier{record: record})
	ctx, span := otel.Tracer(instrumentationName).Start(ctx, "trip.commands consume",
		trace.WithSpanKind(trace.SpanKindConsumer), trace.WithAttributes(attribute.String(destinationAttribute, record.Topic)))
	defer span.End()
	err := c.handler.Process(ctx, record)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	return err
}

func (c *Consumer) updateLag(ctx context.Context, admin *kadm.Client) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()
	groups, err := admin.Lag(ctx, c.cfg.Group)
	if err != nil {
		c.logger.DebugContext(ctx, "cannot read consumer lag", "error", err)
		return
	}
	group, ok := groups[c.cfg.Group]
	if !ok || group.Error() != nil || group.Lag.IsEmpty() {
		return
	}
	var lag int64
	for _, partition := range group.Lag.Sorted() {
		if partition.Err != nil || partition.Lag < 0 {
			return
		}
		if partition.Topic == c.cfg.Topic {
			lag += partition.Lag
		}
	}
	c.lag.Record(ctx, lag)
}
