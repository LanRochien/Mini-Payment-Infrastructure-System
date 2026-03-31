package service

import (
	"testing"

	"minifinance/internal/domain"
)

type deadLetterMock struct{}

type outboxMock struct{}

func (deadLetterMock) ListDeadLetters(limit int) ([]domain.OutboxMessage, error) {
	return []domain.OutboxMessage{{MsgID: "m1", Status: domain.OutboxDead}}, nil
}

func (deadLetterMock) ReplayDeadLetter(msgID string) error { return nil }

func (outboxMock) DispatchOutboxBatch(limit int) (int, error) { return 1, nil }
func (outboxMock) PullOutboxBatch(limit int) ([]domain.OutboxMessage, error) {
	return []domain.OutboxMessage{{MsgID: "m2", Status: domain.OutboxFailed}}, nil
}
func (outboxMock) MarkOutboxSent(msgID string) error                   { return nil }
func (outboxMock) MarkOutboxFailed(msgID string, retryCount int) error { return nil }

func TestServiceDeadLetterMethods(t *testing.T) {
	svc := NewServiceWithPorts(paymentStoreMock{}, settlementStoreMock{}, accountStoreMock{}, deadLetterMock{})
	items, err := svc.ListDeadLetters(10)
	if err != nil {
		t.Fatalf("list dead letters failed: %v", err)
	}
	if len(items) != 1 || items[0].MsgID != "m1" {
		t.Fatalf("unexpected dead letters: %+v", items)
	}
	if err = svc.ReplayDeadLetter("m1"); err != nil {
		t.Fatalf("replay failed: %v", err)
	}
}

func TestServiceOutboxMethods(t *testing.T) {
	svc := NewServiceWithPorts(paymentStoreMock{}, settlementStoreMock{}, accountStoreMock{}, outboxMock{})
	count, err := svc.DispatchOutboxBatch(10)
	if err != nil || count != 1 {
		t.Fatalf("dispatch failed count=%d err=%v", count, err)
	}
	items, err := svc.PullOutboxBatch(10)
	if err != nil || len(items) != 1 {
		t.Fatalf("pull failed items=%d err=%v", len(items), err)
	}
	if err = svc.MarkOutboxSent("m2"); err != nil {
		t.Fatalf("mark sent failed: %v", err)
	}
	if err = svc.MarkOutboxFailed("m2", 2); err != nil {
		t.Fatalf("mark failed failed: %v", err)
	}
}
