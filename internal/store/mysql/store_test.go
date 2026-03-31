package mysql

import (
	"fmt"
	"os"
	"testing"
	"time"

	"minifinance/internal/domain"
)

func TestMySQLStoreIntegration(t *testing.T) {
	dsn := os.Getenv("MYSQL_DSN_TEST")
	if dsn == "" {
		t.Skip("MYSQL_DSN_TEST is empty, skip mysql integration test")
	}
	store, err := NewStore(dsn)
	if err != nil {
		t.Fatalf("init mysql store failed: %v", err)
	}
	defer func() { _ = store.Close() }()
	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 7_000_000_000)
	merchantID := buyerID + 1
	store.SeedAccount(domain.Account{ID: buyerID, UserID: fmt.Sprintf("buyer_test_%d", timestamp), AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 10000, Status: 1})
	store.SeedAccount(domain.Account{ID: merchantID, UserID: fmt.Sprintf("merchant_test_%d", timestamp), AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, Status: 1})

	orderNo := fmt.Sprintf("PO_MYSQL_IT_%d", timestamp)
	_, err = store.CreatePayment(fmt.Sprintf("idem_mysql_it_%d", timestamp), domain.CreatePaymentRequest{
		OrderNo:        orderNo,
		PayerAccountID: buyerID,
		PayeeAccountID: merchantID,
		Amount:         200,
		Currency:       "CNY",
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}
	_, err = store.TriggerSettlement(orderNo)
	if err != nil {
		t.Fatalf("trigger settlement failed: %v", err)
	}
	_, err = store.ExecuteSettlement(orderNo)
	if err != nil {
		t.Fatalf("execute settlement failed: %v", err)
	}
	merchant, err := store.GetAccount(merchantID)
	if err != nil {
		t.Fatalf("query merchant failed: %v", err)
	}
	if merchant.Balance < 200 {
		t.Fatalf("merchant balance not updated correctly: %d", merchant.Balance)
	}
}

func TestMySQLDispatchOutbox(t *testing.T) {
	dsn := os.Getenv("MYSQL_DSN_TEST")
	if dsn == "" {
		t.Skip("MYSQL_DSN_TEST is empty, skip mysql integration test")
	}
	store, err := NewStore(dsn)
	if err != nil {
		t.Fatalf("init mysql store failed: %v", err)
	}
	defer func() { _ = store.Close() }()
	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 8_000_000_000)
	merchantID := buyerID + 1
	store.SeedAccount(domain.Account{ID: buyerID, UserID: fmt.Sprintf("buyer_dispatch_%d", timestamp), AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 50000, Status: 1})
	store.SeedAccount(domain.Account{ID: merchantID, UserID: fmt.Sprintf("merchant_dispatch_%d", timestamp), AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, Status: 1})

	orderNo := fmt.Sprintf("PO_MYSQL_OUTBOX_%d", timestamp)
	_, err = store.CreatePayment(fmt.Sprintf("idem_mysql_outbox_%d", timestamp), domain.CreatePaymentRequest{
		OrderNo:        orderNo,
		PayerAccountID: buyerID,
		PayeeAccountID: merchantID,
		Amount:         300,
		Currency:       "CNY",
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	for i := 0; i < 5; i++ {
		_, err = store.DispatchOutboxBatch(10000)
		if err != nil {
			t.Fatalf("dispatch failed: %v", err)
		}
		order, queryErr := store.GetOrder(orderNo)
		if queryErr != nil {
			t.Fatalf("query order failed: %v", queryErr)
		}
		if order.SettlementStatus == domain.SettlementSuccess {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("expected settlement success after outbox dispatch")
}

func TestMySQLOutboxMaxRetryDeadLetter(t *testing.T) {
	dsn := os.Getenv("MYSQL_DSN_TEST")
	if dsn == "" {
		t.Skip("MYSQL_DSN_TEST is empty, skip mysql integration test")
	}
	previous := os.Getenv("MAX_OUTBOX_RETRY")
	_ = os.Setenv("MAX_OUTBOX_RETRY", "2")
	defer func() {
		if previous == "" {
			_ = os.Unsetenv("MAX_OUTBOX_RETRY")
			return
		}
		_ = os.Setenv("MAX_OUTBOX_RETRY", previous)
	}()

	store, err := NewStore(dsn)
	if err != nil {
		t.Fatalf("init mysql store failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 9_000_000_000)
	merchantID := buyerID + 1
	store.SeedAccount(domain.Account{ID: buyerID, UserID: fmt.Sprintf("buyer_dead_%d", timestamp), AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 10000, Status: 1})
	store.SeedAccount(domain.Account{ID: merchantID, UserID: fmt.Sprintf("merchant_dead_%d", timestamp), AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, Status: 1})

	orderNo := fmt.Sprintf("PO_MYSQL_DEAD_%d", timestamp)
	_, err = store.CreatePayment(fmt.Sprintf("idem_mysql_dead_%d", timestamp), domain.CreatePaymentRequest{
		OrderNo:        orderNo,
		PayerAccountID: buyerID,
		PayeeAccountID: merchantID,
		Amount:         150,
		Currency:       "CNY",
	})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	msgID := "msg_" + orderNo
	if err = store.MarkOutboxFailed(msgID, 1); err != nil {
		t.Fatalf("mark outbox failed first time failed: %v", err)
	}
	if err = store.MarkOutboxFailed(msgID, 2); err != nil {
		t.Fatalf("mark outbox failed second time failed: %v", err)
	}

	var item outboxMessageModel
	if err = store.db.Where("msg_id = ?", msgID).Take(&item).Error; err != nil {
		t.Fatalf("query outbox failed: %v", err)
	}
	if item.Status != string(domain.OutboxDead) {
		t.Fatalf("expected outbox DEAD, got %s", item.Status)
	}
	if !item.Alerted {
		t.Fatalf("expected alerted=true when retry exhausted")
	}
	if item.DeadLetteredAt == nil {
		t.Fatalf("expected dead_lettered_at to be set")
	}

	messages, err := store.PullOutboxBatch(10)
	if err != nil {
		t.Fatalf("pull outbox failed: %v", err)
	}
	for _, message := range messages {
		if message.MsgID == msgID {
			t.Fatalf("dead-lettered outbox should not be pulled for retry")
		}
	}
}

func TestValidateTriggerableSettlement(t *testing.T) {
	store := &Store{}
	ok := store.validateTriggerableSettlement(payOrderModel{Status: string(domain.PaymentSuccess), SettlementStatus: string(domain.SettlementPending)})
	if ok != nil {
		t.Fatalf("expected nil, got %v", ok)
	}
	err := store.validateTriggerableSettlement(payOrderModel{Status: string(domain.PaymentFailed), SettlementStatus: string(domain.SettlementPending)})
	if err != domain.ErrOrderStatusConflict {
		t.Fatalf("expected ErrOrderStatusConflict, got %v", err)
	}
}

func TestValidateExecutableSettlement(t *testing.T) {
	store := &Store{}
	err := store.validateExecutableSettlement(payOrderModel{Status: string(domain.PaymentSuccess), SettlementStatus: string(domain.SettlementProcessing)})
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	err = store.validateExecutableSettlement(payOrderModel{Status: string(domain.PaymentSuccess), SettlementStatus: string(domain.SettlementSuccess)})
	if err != domain.ErrOrderStatusConflict {
		t.Fatalf("expected ErrOrderStatusConflict, got %v", err)
	}
}

func TestMySQLDeadLetterReplayAndQueries(t *testing.T) {
	dsn := os.Getenv("MYSQL_DSN_TEST")
	if dsn == "" {
		t.Skip("MYSQL_DSN_TEST is empty, skip mysql integration test")
	}
	store, err := NewStore(dsn)
	if err != nil {
		t.Fatalf("init mysql store failed: %v", err)
	}
	defer func() { _ = store.Close() }()

	timestamp := time.Now().UnixNano()
	buyerID := int64(timestamp%1_000_000_000 + 6_000_000_000)
	merchantID := buyerID + 1
	store.SeedAccount(domain.Account{ID: buyerID, UserID: fmt.Sprintf("buyer_query_%d", timestamp), AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 10000, Status: 1})
	store.SeedAccount(domain.Account{ID: merchantID, UserID: fmt.Sprintf("merchant_query_%d", timestamp), AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, Status: 1})

	orderNo := fmt.Sprintf("PO_MYSQL_QUERY_%d", timestamp)
	_, err = store.CreatePayment(fmt.Sprintf("idem_mysql_query_%d", timestamp), domain.CreatePaymentRequest{OrderNo: orderNo, PayerAccountID: buyerID, PayeeAccountID: merchantID, Amount: 100, Currency: "CNY"})
	if err != nil {
		t.Fatalf("create payment failed: %v", err)
	}

	if _, err = store.TriggerSettlement(orderNo); err != nil {
		t.Fatalf("trigger settlement failed: %v", err)
	}
	if _, err = store.ExecuteSettlement(orderNo); err != nil {
		t.Fatalf("execute settlement failed: %v", err)
	}
	if _, err = store.GetSettlementTask(orderNo); err != nil {
		t.Fatalf("get settlement task failed: %v", err)
	}
	flows := store.ListFlows(merchantID, 1, 20)
	if len(flows) == 0 {
		t.Fatalf("expected merchant flows")
	}

	msgID := "msg_" + orderNo
	if err = store.MarkOutboxSent(msgID); err != nil {
		t.Fatalf("mark outbox sent failed: %v", err)
	}
	if err = store.MarkOutboxFailed(msgID, 99); err != nil {
		t.Fatalf("mark outbox failed for dead-letter failed: %v", err)
	}
	dead, err := store.ListDeadLetters(20)
	if err != nil {
		t.Fatalf("list dead letters failed: %v", err)
	}
	found := false
	for _, item := range dead {
		if item.MsgID == msgID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected dead letter in list")
	}
	if err = store.ReplayDeadLetter(msgID); err != nil {
		t.Fatalf("replay dead letter failed: %v", err)
	}
}
