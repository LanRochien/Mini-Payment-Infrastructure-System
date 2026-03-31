package mq

import "testing"

func TestNilRabbitPublish(t *testing.T) {
	var rabbit *RabbitMQ
	if err := rabbit.PublishSettlement("PO1"); err == nil {
		t.Fatalf("expected error for nil rabbit")
	}
}

func TestNilRabbitConsume(t *testing.T) {
	var rabbit *RabbitMQ
	if err := rabbit.ConsumeSettlement(func(orderNo string) error { return nil }); err == nil {
		t.Fatalf("expected error for nil rabbit")
	}
}
