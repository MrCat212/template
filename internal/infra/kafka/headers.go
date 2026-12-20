package kafka

import (
	"strings"

	"github.com/twmb/franz-go/pkg/kgo"
)

type headerCarrier struct {
	record *kgo.Record
}

func (c headerCarrier) Get(key string) string {
	for i := len(c.record.Headers) - 1; i >= 0; i-- {
		if strings.EqualFold(c.record.Headers[i].Key, key) {
			return string(c.record.Headers[i].Value)
		}
	}
	return ""
}

func (c headerCarrier) Set(key, value string) {
	for i, header := range c.record.Headers {
		if strings.EqualFold(header.Key, key) {
			c.record.Headers[i].Value = []byte(value)
			return
		}
	}
	c.record.Headers = append(c.record.Headers, kgo.RecordHeader{Key: key, Value: []byte(value)})
}

func (c headerCarrier) Keys() []string {
	keys := make([]string, 0, len(c.record.Headers))
	for _, header := range c.record.Headers {
		keys = append(keys, header.Key)
	}
	return keys
}
