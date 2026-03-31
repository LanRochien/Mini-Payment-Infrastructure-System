package mysql

import (
	"os"
	"testing"

	"minifinance/internal/domain"
)

func TestValidateCreatePaymentRequest(t *testing.T) {
	valid := validateCreatePaymentRequest(domain.CreatePaymentRequest{OrderNo: "PO", PayerAccountID: 1, PayeeAccountID: 2, Amount: 10, Currency: "CNY"})
	if valid != nil {
		t.Fatalf("expected valid request")
	}

	invalid := validateCreatePaymentRequest(domain.CreatePaymentRequest{OrderNo: "", PayerAccountID: 1, PayeeAccountID: 1, Amount: 0, Currency: ""})
	if invalid != domain.ErrInvalidArgument {
		t.Fatalf("expected invalid argument, got %v", invalid)
	}
}

func TestLoadMaxOutboxRetry(t *testing.T) {
	_ = os.Unsetenv("MAX_OUTBOX_RETRY")
	if v := loadMaxOutboxRetry(); v != 5 {
		t.Fatalf("expected default 5, got %d", v)
	}
	_ = os.Setenv("MAX_OUTBOX_RETRY", "3")
	if v := loadMaxOutboxRetry(); v != 3 {
		t.Fatalf("expected 3, got %d", v)
	}
	_ = os.Setenv("MAX_OUTBOX_RETRY", "bad")
	if v := loadMaxOutboxRetry(); v != 5 {
		t.Fatalf("expected fallback 5, got %d", v)
	}
}

func TestValidateExecutableSettlementInvalidStatus(t *testing.T) {
	store := &Store{}
	err := store.validateExecutableSettlement(payOrderModel{Status: string(domain.PaymentFailed), SettlementStatus: string(domain.SettlementPending)})
	if err != domain.ErrOrderStatusConflict {
		t.Fatalf("expected status conflict, got %v", err)
	}
}
