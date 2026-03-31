package acceptance

import (
	"fmt"
	"sync"
	"testing"

	"minifinance/internal/domain"
	"minifinance/internal/service"
	"minifinance/internal/store/memory"
)

func setup() *service.Service {
	store := memory.NewStore()
	store.SeedAccount(domain.Account{ID: 10001, UserID: "buyer_001", AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 2_000_000, FrozenBalance: 0, Status: 1, Version: 0})
	store.SeedAccount(domain.Account{ID: 20001, UserID: "merchant_001", AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, FrozenBalance: 0, Status: 1, Version: 0})
	return service.NewService(store)
}

func TestAcceptance_ConcurrentDebit1000(t *testing.T) {
	svc := setup()
	var waitGroup sync.WaitGroup
	for i := 0; i < 1000; i++ {
		waitGroup.Add(1)
		go func(index int) {
			defer waitGroup.Done()
			_, _ = svc.CreatePayment(fmt.Sprintf("idem_acc_%d", index), domain.CreatePaymentRequest{
				OrderNo:        fmt.Sprintf("PO_ACC_%d", index),
				PayerAccountID: 10001,
				PayeeAccountID: 20001,
				Amount:         1000,
				Currency:       "CNY",
			})
		}(i)
	}
	waitGroup.Wait()

	buyer, _ := svc.GetAccount(10001)
	if buyer.Balance < 0 || buyer.FrozenBalance < 0 {
		t.Fatalf("account should never be negative, buyer=%+v", buyer)
	}
}

func TestAcceptance_Idempotency5Requests(t *testing.T) {
	svc := setup()
	req := domain.CreatePaymentRequest{
		OrderNo:        "PO_ACC_IDEM",
		PayerAccountID: 10001,
		PayeeAccountID: 20001,
		Amount:         500,
		Currency:       "CNY",
	}
	orderNo := ""
	for i := 0; i < 5; i++ {
		order, err := svc.CreatePayment("idem_acc_fixed", req)
		if err != nil {
			t.Fatalf("expected nil err at round %d, got %v", i, err)
		}
		if i == 0 {
			orderNo = order.OrderNo
			continue
		}
		if order.OrderNo != orderNo {
			t.Fatalf("idempotency broken, expected %s got %s", orderNo, order.OrderNo)
		}
	}
}
