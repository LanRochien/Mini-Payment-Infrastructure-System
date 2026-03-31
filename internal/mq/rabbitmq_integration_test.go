package mq

import (
	"os"
	"testing"
	"time"
)

func TestRabbitMQPublishConsumeIntegration(t *testing.T) {
	url := os.Getenv("RABBITMQ_URL_TEST")
	if url == "" {
		t.Skip("RABBITMQ_URL_TEST is empty")
	}
	queue := "settlement.trigger.int.test"
	dlq := "settlement.dlq.int.test"
	rabbit, err := NewRabbitMQ(url, queue, dlq)
	if err != nil {
		t.Skipf("rabbit unavailable: %v", err)
	}
	defer rabbit.Close()

	done := make(chan string, 1)
	if err = rabbit.ConsumeSettlement(func(orderNo string) error {
		done <- orderNo
		return nil
	}); err != nil {
		t.Fatalf("consume failed: %v", err)
	}

	if err = rabbit.PublishSettlement("PO_MQ_INT_1"); err != nil {
		t.Fatalf("publish failed: %v", err)
	}

	select {
	case value := <-done:
		if value != "PO_MQ_INT_1" {
			t.Fatalf("unexpected consumed value: %s", value)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timeout waiting for consume")
	}
}
