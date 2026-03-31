package domain

import "time"

type PaymentStatus string

type SettlementStatus string

type OutboxStatus string

type TaskStatus string

const (
	PaymentInit       PaymentStatus = "INIT"
	PaymentProcessing PaymentStatus = "PROCESSING"
	PaymentSuccess    PaymentStatus = "SUCCESS"
	PaymentFailed     PaymentStatus = "FAILED"
)

const (
	SettlementPending    SettlementStatus = "PENDING"
	SettlementProcessing SettlementStatus = "PROCESSING"
	SettlementSuccess    SettlementStatus = "SUCCESS"
	SettlementFailed     SettlementStatus = "FAILED"
)

const (
	OutboxNew    OutboxStatus = "NEW"
	OutboxSent   OutboxStatus = "SENT"
	OutboxFailed OutboxStatus = "FAILED"
	OutboxDead   OutboxStatus = "DEAD"
)

const (
	TaskPending    TaskStatus = "PENDING"
	TaskProcessing TaskStatus = "PROCESSING"
	TaskSuccess    TaskStatus = "SUCCESS"
	TaskFailed     TaskStatus = "FAILED"
)

const (
	AccountTypeBuyer    = 1
	AccountTypeMerchant = 2
	AccountTypeEscrow   = 3
)

const (
	FlowConsumeDebit  = 1
	FlowCreditIn      = 2
	FlowFreeze        = 3
	FlowUnfreezeDebit = 4
	FlowRefund        = 5
)

const (
	DirectionCredit = 1
	DirectionDebit  = 2
)

type Account struct {
	ID            int64     `json:"account_id"`
	UserID        string    `json:"user_id"`
	AccountType   int       `json:"account_type"`
	Currency      string    `json:"currency"`
	Balance       int64     `json:"balance"`
	FrozenBalance int64     `json:"frozen_balance"`
	Status        int       `json:"status"`
	Version       int       `json:"version"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type PayOrder struct {
	OrderNo          string           `json:"order_no"`
	IdempotencyKey   string           `json:"idempotency_key"`
	PayerAccountID   int64            `json:"payer_account_id"`
	PayeeAccountID   int64            `json:"payee_account_id"`
	Amount           int64            `json:"amount"`
	Currency         string           `json:"currency"`
	Status           PaymentStatus    `json:"status"`
	SettlementStatus SettlementStatus `json:"settlement_status"`
	FailReason       string           `json:"fail_reason"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
}

type AccountFlow struct {
	ID              int64     `json:"id"`
	AccountID       int64     `json:"account_id"`
	OrderNo         string    `json:"order_no"`
	FlowType        int       `json:"flow_type"`
	Amount          int64     `json:"amount"`
	Direction       int       `json:"direction"`
	BalanceSnapshot int64     `json:"balance_snapshot"`
	FrozenSnapshot  int64     `json:"frozen_snapshot"`
	Remark          string    `json:"remark"`
	CreatedAt       time.Time `json:"created_at"`
}

type SettlementTask struct {
	OrderNo    string     `json:"order_no"`
	Status     TaskStatus `json:"status"`
	RetryCount int        `json:"retry_count"`
	LastError  string     `json:"last_error"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type OutboxMessage struct {
	MsgID      string       `json:"msg_id"`
	Topic      string       `json:"topic"`
	BizKey     string       `json:"biz_key"`
	Payload    string       `json:"payload"`
	Status     OutboxStatus `json:"status"`
	RetryCount int          `json:"retry_count"`
	CreatedAt  time.Time    `json:"created_at"`
	UpdatedAt  time.Time    `json:"updated_at"`
}

type CreatePaymentRequest struct {
	OrderNo        string `json:"order_no"`
	PayerAccountID int64  `json:"payer_account_id"`
	PayeeAccountID int64  `json:"payee_account_id"`
	Amount         int64  `json:"amount"`
	Currency       string `json:"currency"`
}
