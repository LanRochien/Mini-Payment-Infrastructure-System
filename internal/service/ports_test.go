package service

import (
	"testing"

	"minifinance/internal/domain"
)

type paymentStoreMock struct{}

type settlementStoreMock struct{}

type accountStoreMock struct{}

func (paymentStoreMock) CreatePayment(idempotencyKey string, req domain.CreatePaymentRequest) (*domain.PayOrder, error) {
	return &domain.PayOrder{OrderNo: req.OrderNo, IdempotencyKey: idempotencyKey, Status: domain.PaymentSuccess}, nil
}

func (paymentStoreMock) GetOrder(orderNo string) (*domain.PayOrder, error) {
	return &domain.PayOrder{OrderNo: orderNo, Status: domain.PaymentSuccess}, nil
}

func (settlementStoreMock) TriggerSettlement(orderNo string) (*domain.SettlementTask, error) {
	return &domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskProcessing}, nil
}

func (settlementStoreMock) ExecuteSettlement(orderNo string) (*domain.SettlementTask, error) {
	return &domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskSuccess}, nil
}

func (settlementStoreMock) GetSettlementTask(orderNo string) (*domain.SettlementTask, error) {
	return &domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskSuccess}, nil
}

func (accountStoreMock) SeedAccount(account domain.Account) {}

func (accountStoreMock) GetAccount(accountID int64) (*domain.Account, error) {
	return &domain.Account{ID: accountID, Balance: 1000}, nil
}

func (accountStoreMock) ListFlows(accountID int64, page int, pageSize int) []domain.AccountFlow {
	return []domain.AccountFlow{{AccountID: accountID, OrderNo: "PO_PORTS_1"}}
}

func TestService_NewServiceWithPorts(t *testing.T) {
	svc := NewServiceWithPorts(paymentStoreMock{}, settlementStoreMock{}, accountStoreMock{}, nil)

	order, err := svc.CreatePayment("idem_ports_1", domain.CreatePaymentRequest{OrderNo: "PO_PORTS_1", PayerAccountID: 1, PayeeAccountID: 2, Amount: 100, Currency: "CNY"})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	if order.OrderNo != "PO_PORTS_1" {
		t.Fatalf("unexpected order no: %s", order.OrderNo)
	}

	task, err := svc.RunSettlement("PO_PORTS_1")
	if err != nil {
		t.Fatalf("run settlement failed: %v", err)
	}
	if task.Status != domain.TaskSuccess {
		t.Fatalf("unexpected task status: %s", task.Status)
	}

	flows := svc.GetFlows(123, 1, 20)
	if len(flows) != 1 || flows[0].OrderNo != "PO_PORTS_1" {
		t.Fatalf("unexpected flows: %+v", flows)
	}
}
