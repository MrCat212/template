package config

import (
	"fmt"
	"os"
	"strings"
	"time"
)

func (cfg *Config) loadBroker() error {
	for _, value := range strings.Split(os.Getenv("BROKER_BROKERS"), ",") {
		if broker := strings.TrimSpace(value); broker != "" {
			cfg.BrokerBrokers = append(cfg.BrokerBrokers, broker)
		}
	}
	if len(cfg.BrokerBrokers) == 0 {
		return fmt.Errorf("BROKER_BROKERS is required")
	}
	cfg.TripEventsTopic = getEnv("TRIP_EVENTS_TOPIC", "trip.events.v1")
	timeout, err := time.ParseDuration(getEnv("BROKER_REQUEST_TIMEOUT", "3s"))
	if err != nil || timeout <= 0 {
		return fmt.Errorf("BROKER_REQUEST_TIMEOUT must be a positive duration")
	}
	cfg.BrokerRequestTimeout = timeout
	cfg.TripCommandsTopic = getEnv("TRIP_COMMANDS_TOPIC", "trip.commands.v1")
	cfg.TripCommandsDLQTopic = getEnv("TRIP_COMMANDS_DLQ_TOPIC", "trip.commands.v1.dlq")
	cfg.ConsumerGroup = getEnv("CONSUMER_GROUP", "trip-service")
	cfg.ConsumerBatchSize, err = positiveInt("CONSUMER_BATCH_SIZE", "3")
	if err != nil {
		return err
	}
	if cfg.ConsumerBatchSize > 32 {
		return fmt.Errorf("CONSUMER_BATCH_SIZE must not exceed 32")
	}
	cfg.ConsumerLagInterval, err = time.ParseDuration(getEnv("CONSUMER_LAG_INTERVAL", "5s"))
	if err != nil || cfg.ConsumerLagInterval <= 0 {
		return fmt.Errorf("CONSUMER_LAG_INTERVAL must be a positive duration")
	}
	return nil
}
