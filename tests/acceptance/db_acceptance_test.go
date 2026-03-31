package acceptance

import (
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"minifinance/internal/domain"
	"minifinance/internal/service"
	mysqlstore "minifinance/internal/store/mysql"
)

func setupMySQLService(t *testing.T) *service.Service {
	t.Helper()
	dsn := os.Getenv("MYSQL_DSN_TEST")
	if dsn == "" {
		t.Skip("MYSQL_DSN_TEST is empty, skip database acceptance test")
	}
	store, err := mysqlstore.NewStore(dsn)
	if err != nil {
		t.Fatalf("init mysql store failed: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return service.NewService(store)
}

func TestDBAcceptance_ConcurrentDebitMySQL(t *testing.T) {
	svc := setupMySQLService(t)
	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 3_000_000_000)
	merchantID := buyerID + 1

	svcStoreSeed(t, svc, buyerID, merchantID, timestamp)

	var waitGroup sync.WaitGroup
	var lock sync.Mutex
	successCount := 0
	for i := 0; i < 300; i++ {
		waitGroup.Add(1)
		go func(index int) {
			defer waitGroup.Done()
			_, err := svc.CreatePayment(fmt.Sprintf("idem_db_con_%d_%d", timestamp, index), domain.CreatePaymentRequest{
				OrderNo:        fmt.Sprintf("PO_DB_CON_%d_%d", timestamp, index),
				PayerAccountID: buyerID,
				PayeeAccountID: merchantID,
				Amount:         1000,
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

	buyer, err := svc.GetAccount(buyerID)
	if err != nil {
		t.Fatalf("query buyer failed: %v", err)
	}
	if buyer.Balance < 0 || buyer.FrozenBalance < 0 {
		t.Fatalf("negative funds detected: %+v", buyer)
	}
	if successCount != 100 {
		t.Fatalf("expected 100 successful payments, got %d", successCount)
	}
}

func TestDBAcceptance_IdempotencyMySQL(t *testing.T) {
	svc := setupMySQLService(t)
	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 4_000_000_000)
	merchantID := buyerID + 1
	svcStoreSeed(t, svc, buyerID, merchantID, timestamp)

	req := domain.CreatePaymentRequest{
		OrderNo:        fmt.Sprintf("PO_DB_IDEM_%d", timestamp),
		PayerAccountID: buyerID,
		PayeeAccountID: merchantID,
		Amount:         500,
		Currency:       "CNY",
	}

	first, err := svc.CreatePayment(fmt.Sprintf("idem_db_fixed_%d", timestamp), req)
	if err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	for i := 0; i < 4; i++ {
		order, repeatErr := svc.CreatePayment(fmt.Sprintf("idem_db_fixed_%d", timestamp), req)
		if repeatErr != nil {
			t.Fatalf("repeat call failed: %v", repeatErr)
		}
		if order.OrderNo != first.OrderNo {
			t.Fatalf("idempotency broken, expected %s got %s", first.OrderNo, order.OrderNo)
		}
	}

	buyer, err := svc.GetAccount(buyerID)
	if err != nil {
		t.Fatalf("query buyer failed: %v", err)
	}
	if buyer.Balance != 99_500 || buyer.FrozenBalance != 500 {
		t.Fatalf("unexpected funds after idempotent calls: %+v", buyer)
	}
}

func svcStoreSeed(t *testing.T, svc *service.Service, buyerID int64, merchantID int64, timestamp int64) {
	t.Helper()
	buyer := domain.Account{ID: buyerID, UserID: fmt.Sprintf("buyer_db_%d", timestamp), AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 100_000, FrozenBalance: 0, Status: 1, Version: 0}
	merchant := domain.Account{ID: merchantID, UserID: fmt.Sprintf("merchant_db_%d", timestamp), AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, FrozenBalance: 0, Status: 1, Version: 0}
	svc.SeedAccount(buyer)
	svc.SeedAccount(merchant)
}
