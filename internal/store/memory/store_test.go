package memory

import (
	"path/filepath"
	"testing"

	"minifinance/internal/domain"
)

func newMemoryStoreForSettlement() *Store {
	store := NewStore()
	store.SeedAccount(domain.Account{ID: 10001, UserID: "buyer", AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 1000, Status: 1})
	store.SeedAccount(domain.Account{ID: 20001, UserID: "merchant", AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, Status: 1})
	_, _ = store.CreatePayment("idem_settle_1", domain.CreatePaymentRequest{OrderNo: "PO_SETTLE_1", PayerAccountID: 10001, PayeeAccountID: 20001, Amount: 200, Currency: "CNY"})
	return store
}

func TestStorePersistence(t *testing.T) {
	dataFile := filepath.Join(t.TempDir(), "store.json")
	store := NewStoreWithPersistence(dataFile)
	store.SeedAccount(domain.Account{ID: 10001, UserID: "buyer_001", AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 1000, Status: 1})
	store.SeedAccount(domain.Account{ID: 20001, UserID: "merchant_001", AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, Status: 1})

	_, err := store.CreatePayment("idem_persist", domain.CreatePaymentRequest{
		OrderNo:        "PO_PERSIST_1",
		PayerAccountID: 10001,
		PayeeAccountID: 20001,
		Amount:         100,
		Currency:       "CNY",
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	storeReloaded := NewStoreWithPersistence(dataFile)
	order, err := storeReloaded.GetOrder("PO_PERSIST_1")
	if err != nil {
		t.Fatalf("expected reloaded order, got err: %v", err)
	}
	if order.Status != domain.PaymentSuccess {
		t.Fatalf("expected SUCCESS, got %s", order.Status)
	}
	buyer, err := storeReloaded.GetAccount(10001)
	if err != nil {
		t.Fatalf("expected reloaded account, got err: %v", err)
	}
	if buyer.Balance != 900 || buyer.FrozenBalance != 100 {
		t.Fatalf("unexpected reloaded buyer state: %+v", buyer)
	}
}

func TestTriggerAndExecuteSettlementSuccess(t *testing.T) {
	store := newMemoryStoreForSettlement()
	if _, err := store.TriggerSettlement("PO_SETTLE_1"); err != nil {
		t.Fatalf("trigger failed: %v", err)
	}
	task, err := store.ExecuteSettlement("PO_SETTLE_1")
	if err != nil {
		t.Fatalf("execute failed: %v", err)
	}
	if task.Status != domain.TaskSuccess {
		t.Fatalf("expected success, got %s", task.Status)
	}
	settlement, err := store.GetSettlementTask("PO_SETTLE_1")
	if err != nil || settlement.Status != domain.TaskSuccess {
		t.Fatalf("unexpected settlement: %+v err=%v", settlement, err)
	}
	flows := store.ListFlows(20001, 1, 20)
	if len(flows) == 0 {
		t.Fatalf("expected merchant flows")
	}
}

func TestExecuteSettlementInsufficientFrozen(t *testing.T) {
	store := newMemoryStoreForSettlement()
	if _, err := store.TriggerSettlement("PO_SETTLE_1"); err != nil {
		t.Fatalf("trigger failed: %v", err)
	}
	store.mu.Lock()
	store.accounts[10001].FrozenBalance = 0
	store.mu.Unlock()
	_, err := store.ExecuteSettlement("PO_SETTLE_1")
	if err != domain.ErrInsufficientBalance {
		t.Fatalf("expected insufficient balance, got %v", err)
	}
}
