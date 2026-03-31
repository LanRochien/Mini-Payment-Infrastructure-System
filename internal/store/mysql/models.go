package mysql

import "time"

type accountModel struct {
	ID            int64  `gorm:"primaryKey;autoIncrement"`
	UserID        string `gorm:"size:64;not null;index:idx_user_currency,priority:1;uniqueIndex:uk_user_type_currency,priority:1"`
	AccountType   int    `gorm:"not null;uniqueIndex:uk_user_type_currency,priority:2"`
	Currency      string `gorm:"size:8;not null;default:CNY;index:idx_user_currency,priority:2;uniqueIndex:uk_user_type_currency,priority:3"`
	Balance       int64  `gorm:"not null;default:0"`
	FrozenBalance int64  `gorm:"not null;default:0"`
	Status        int    `gorm:"not null;default:1"`
	Version       int    `gorm:"not null;default:0"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (accountModel) TableName() string { return "account" }

type payOrderModel struct {
	ID               int64     `gorm:"primaryKey;autoIncrement"`
	OrderNo          string    `gorm:"size:64;not null;uniqueIndex:uk_order_no"`
	IdempotencyKey   string    `gorm:"size:128;not null;uniqueIndex:uk_idempotency_key"`
	PayerAccountID   int64     `gorm:"not null;index:idx_payer"`
	PayeeAccountID   int64     `gorm:"not null"`
	Amount           int64     `gorm:"not null"`
	Currency         string    `gorm:"size:8;not null;default:CNY"`
	Status           string    `gorm:"size:20;not null;default:INIT;index:idx_status,priority:1"`
	SettlementStatus string    `gorm:"size:20;not null;default:PENDING;index:idx_status,priority:2"`
	FailReason       string    `gorm:"size:255;default:''"`
	CreatedAt        time.Time `gorm:"index:idx_created_at"`
	UpdatedAt        time.Time
}

func (payOrderModel) TableName() string { return "pay_order" }

type accountFlowModel struct {
	ID              int64     `gorm:"primaryKey;autoIncrement"`
	AccountID       int64     `gorm:"not null;index:idx_account_id_created_at,priority:1"`
	OrderNo         string    `gorm:"size:64;not null;index:idx_order_no"`
	FlowType        int       `gorm:"not null"`
	Amount          int64     `gorm:"not null"`
	Direction       int       `gorm:"not null"`
	BalanceSnapshot int64     `gorm:"not null"`
	FrozenSnapshot  int64     `gorm:"not null"`
	Remark          string    `gorm:"size:255;default:''"`
	CreatedAt       time.Time `gorm:"index:idx_account_id_created_at,priority:2"`
}

func (accountFlowModel) TableName() string { return "account_flow" }

type settlementTaskModel struct {
	ID          int64      `gorm:"primaryKey;autoIncrement"`
	OrderNo     string     `gorm:"size:64;not null;uniqueIndex:uk_order_no"`
	Status      string     `gorm:"size:20;not null;default:PENDING;index:idx_status_retry,priority:1"`
	RetryCount  int        `gorm:"not null;default:0"`
	LastError   string     `gorm:"size:255;default:''"`
	NextRetryAt *time.Time `gorm:"index:idx_status_retry,priority:2"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

func (settlementTaskModel) TableName() string { return "settlement_task" }

type outboxMessageModel struct {
	ID             int64      `gorm:"primaryKey;autoIncrement"`
	MsgID          string     `gorm:"size:64;not null;uniqueIndex:uk_msg_id"`
	Topic          string     `gorm:"size:64;not null"`
	BizKey         string     `gorm:"size:64;not null;index:idx_biz_key"`
	Payload        string     `gorm:"type:text;not null"`
	Status         string     `gorm:"size:20;not null;default:NEW;index:idx_status_retry,priority:1"`
	RetryCount     int        `gorm:"not null;default:0"`
	LastError      string     `gorm:"size:255;default:''"`
	Alerted        bool       `gorm:"not null;default:false;index:idx_alerted"`
	NextRetryAt    *time.Time `gorm:"index:idx_status_retry,priority:2"`
	DeadLetteredAt *time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (outboxMessageModel) TableName() string { return "message_outbox" }
