package service

import (
	"fmt"
	"sync"
	"testing"

	"minifinance/internal/domain"
	"minifinance/internal/store/memory"
)

func newTestService() *Service {
	store := memory.NewStore()
	store.SeedAccount(domain.Account{ID: 10001, UserID: "buyer_001", AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 1_000_000, FrozenBalance: 0, Status: 1, Version: 0})
	store.SeedAccount(domain.Account{ID: 20001, UserID: "merchant_001", AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, FrozenBalance: 0, Status: 1, Version: 0})
	return NewService(store)
}

func TestCreatePaymentSuccess(t *testing.T) {
	svc := newTestService()
	order, err := svc.CreatePayment("idem_1", domain.CreatePaymentRequest{
		OrderNo:        "PO_1",
		PayerAccountID: 10001,
		PayeeAccountID: 20001,
		Amount:         100,
		Currency:       "CNY",
	})
	if err != nil {
		t.Fatalf("expected nil err, got %v", err)
	}
	if order.Status != domain.PaymentSuccess {
		t.Fatalf("expected SUCCESS, got %s", order.Status)
	}
	buyer, _ := svc.GetAccount(10001)
	if buyer.Balance != 999900 || buyer.FrozenBalance != 100 {
		t.Fatalf("unexpected balance state: %+v", buyer)
	}
}

func TestIdempotencyReplay(t *testing.T) {
	svc := newTestService()
	req := domain.CreatePaymentRequest{OrderNo: "PO_2", PayerAccountID: 10001, PayeeAccountID: 20001, Amount: 100, Currency: "CNY"}
	order1, err1 := svc.CreatePayment("idem_2", req)
	order2, err2 := svc.CreatePayment("idem_2", req)
	if err1 != nil || err2 != nil {
		t.Fatalf("expected nil errs, got %v %v", err1, err2)
	}
	if order1.OrderNo != order2.OrderNo {
		t.Fatalf("idempotent replay mismatch %s != %s", order1.OrderNo, order2.OrderNo)
	}
}

func TestIdempotencyConflict(t *testing.T) {
	svc := newTestService()
	_, _ = svc.CreatePayment("idem_3", domain.CreatePaymentRequest{OrderNo: "PO_3", PayerAccountID: 10001, PayeeAccountID: 20001, Amount: 100, Currency: "CNY"})
	_, err := svc.CreatePayment("idem_3", domain.CreatePaymentRequest{OrderNo: "PO_3X", PayerAccountID: 10001, PayeeAccountID: 20001, Amount: 100, Currency: "CNY"})
	if err != domain.ErrIdempotencyConflict {
		t.Fatalf("expected ErrIdempotencyConflict, got %v", err)
	}
}

func TestSettlementSuccess(t *testing.T) {
	svc := newTestService()
	_, err := svc.CreatePayment("idem_4", domain.CreatePaymentRequest{OrderNo: "PO_4", PayerAccountID: 10001, PayeeAccountID: 20001, Amount: 500, Currency: "CNY"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.TriggerSettlement("PO_4")
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.RunSettlement("PO_4")
	if err != nil {
		t.Fatal(err)
	}
	task, err := svc.GetSettlement("PO_4")
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.TaskSuccess {
		t.Fatalf("expected settlement success, got %s", task.Status)
	}
	merchant, _ := svc.GetAccount(20001)
	if merchant.Balance != 500 {
		t.Fatalf("merchant balance expected 500, got %d", merchant.Balance)
	}
}

func TestConcurrentPaymentsNoNegativeBalance(t *testing.T) {
	svc := newTestService()
	var waitGroup sync.WaitGroup
	successCount := int64(0)
	var lock sync.Mutex
	for i := 0; i < 500; i++ {
		waitGroup.Add(1)
		go func(index int) {
			defer waitGroup.Done()
			_, err := svc.CreatePayment(fmt.Sprintf("idem_con_%d", index), domain.CreatePaymentRequest{
				OrderNo:        fmt.Sprintf("PO_CON_%d", index),
				PayerAccountID: 10001,
				PayeeAccountID: 20001,
				Amount:         3000,
				Currency:       "CNY",
			})
			if err == nil {
				lock.Lock()
				successCount++
				lock.Unlock()
			}
		}(i)
	}
	waitGroup.Wait()
	buyer, _ := svc.GetAccount(10001)
	if buyer.Balance < 0 || buyer.FrozenBalance < 0 {
		t.Fatalf("negative value detected: %+v", buyer)
	}
	if successCount != 333 {
		t.Fatalf("expected 333 successful payments, got %d", successCount)
	}
}
