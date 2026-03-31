package mysql

import (
	"context"
	"errors"
	"log"
	"os"
	"strconv"
	"strings"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"

	"minifinance/internal/alert"
	"minifinance/internal/domain"
	"minifinance/internal/observability"
)

type Store struct {
	db             *gorm.DB
	maxOutboxRetry int
	notifier       alert.Notifier
}

func NewStore(dsn string) (*Store, error) {
	gormLogger := logger.New(
		log.New(os.Stdout, "", log.LstdFlags),
		logger.Config{
			SlowThreshold:             500 * time.Millisecond,
			IgnoreRecordNotFoundError: true,
			LogLevel:                  logger.Error,
			Colorful:                  false,
		},
	)
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: gormLogger,
	})
	if err != nil {
		return nil, err
	}
	if err = db.AutoMigrate(&accountModel{}, &payOrderModel{}, &accountFlowModel{}, &settlementTaskModel{}, &outboxMessageModel{}); err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(20)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxIdleTime(2 * time.Minute)
	sqlDB.SetConnMaxLifetime(10 * time.Minute)
	return &Store{db: db, maxOutboxRetry: loadMaxOutboxRetry(), notifier: alert.NewNotifierFromEnv()}, nil
}

func (s *Store) Close() error {
	sqlDB, err := s.db.DB()
	if err != nil {
		return err
	}
	return sqlDB.Close()
}

func (s *Store) SeedAccount(account domain.Account) {
	var existing accountModel
	err := s.db.Where("id = ?", account.ID).Take(&existing).Error
	if err == nil {
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return
	}
	item := accountModel{ID: account.ID, UserID: account.UserID, AccountType: account.AccountType, Currency: account.Currency, Balance: account.Balance, FrozenBalance: account.FrozenBalance, Status: account.Status, Version: account.Version}
	_ = s.db.Create(&item).Error
}

func (s *Store) CreatePayment(idempotencyKey string, req domain.CreatePaymentRequest) (*domain.PayOrder, error) {
	if err := validateCreatePaymentRequest(req); err != nil {
		return nil, err
	}
	var result *domain.PayOrder
	err := s.db.Transaction(func(tx *gorm.DB) error {
		existingOrder, err := s.findIdempotentOrder(tx, idempotencyKey, req)
		if err != nil {
			return err
		}
		if existingOrder != nil {
			result = existingOrder
			return nil
		}

		payer, _, err := s.lockPaymentAccounts(tx, req)
		if err != nil {
			return err
		}

		order := payOrderModel{OrderNo: req.OrderNo, IdempotencyKey: idempotencyKey, PayerAccountID: req.PayerAccountID, PayeeAccountID: req.PayeeAccountID, Amount: req.Amount, Currency: req.Currency, Status: string(domain.PaymentProcessing), SettlementStatus: string(domain.SettlementPending), CreatedAt: time.Now(), UpdatedAt: time.Now()}

		if payer.Balance < req.Amount {
			failedOrder, insertErr := s.insertFailedOrder(tx, order, domain.ErrInsufficientBalance.Error())
			if insertErr != nil {
				return insertErr
			}
			result = failedOrder
			return domain.ErrInsufficientBalance
		}

		payerAfter, err := s.freezePayerBalance(tx, payer, req.Amount)
		if err != nil {
			return err
		}

		if err := s.createFreezeFlow(tx, payerAfter, req.OrderNo, req.Amount); err != nil {
			return err
		}

		order.Status = string(domain.PaymentSuccess)
		if err := s.insertPayOrder(tx, order); err != nil {
			return err
		}

		if err := s.createSettlementArtifacts(tx, req.OrderNo); err != nil {
			return err
		}

		orderDomain := toDomainOrder(order)
		result = &orderDomain
		return nil
	})
	if err != nil {
		return result, err
	}
	return result, nil
}

func validateCreatePaymentRequest(req domain.CreatePaymentRequest) error {
	if req.Amount <= 0 || req.Currency == "" || req.OrderNo == "" || req.PayerAccountID == req.PayeeAccountID {
		return domain.ErrInvalidArgument
	}
	return nil
}

func (s *Store) findIdempotentOrder(tx *gorm.DB, idempotencyKey string, req domain.CreatePaymentRequest) (*domain.PayOrder, error) {
	var existing payOrderModel
	if err := tx.Where("idempotency_key = ?", idempotencyKey).Take(&existing).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if existing.OrderNo != req.OrderNo || existing.PayerAccountID != req.PayerAccountID || existing.PayeeAccountID != req.PayeeAccountID || existing.Amount != req.Amount || existing.Currency != req.Currency {
		return nil, domain.ErrIdempotencyConflict
	}
	order := toDomainOrder(existing)
	return &order, nil
}

func (s *Store) lockPaymentAccounts(tx *gorm.DB, req domain.CreatePaymentRequest) (accountModel, accountModel, error) {
	var payer accountModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", req.PayerAccountID).Take(&payer).Error; err != nil {
		return accountModel{}, accountModel{}, domain.ErrInvalidArgument
	}
	var payee accountModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", req.PayeeAccountID).Take(&payee).Error; err != nil {
		return accountModel{}, accountModel{}, domain.ErrInvalidArgument
	}
	if payer.Currency != req.Currency || payee.Currency != req.Currency || payer.Status != 1 || payee.Status != 1 {
		return accountModel{}, accountModel{}, domain.ErrInvalidArgument
	}
	return payer, payee, nil
}

func (s *Store) insertFailedOrder(tx *gorm.DB, order payOrderModel, reason string) (*domain.PayOrder, error) {
	order.Status = string(domain.PaymentFailed)
	order.FailReason = reason
	if err := tx.Create(&order).Error; err != nil {
		if isDuplicate(err) {
			return nil, domain.ErrIdempotencyConflict
		}
		return nil, err
	}
	converted := toDomainOrder(order)
	return &converted, nil
}

func (s *Store) freezePayerBalance(tx *gorm.DB, payer accountModel, amount int64) (accountModel, error) {
	updateRes := tx.Model(&accountModel{}).
		Where("id = ? AND version = ? AND balance >= ?", payer.ID, payer.Version, amount).
		Updates(map[string]interface{}{
			"balance":        gorm.Expr("balance - ?", amount),
			"frozen_balance": gorm.Expr("frozen_balance + ?", amount),
			"version":        gorm.Expr("version + 1"),
			"updated_at":     time.Now(),
		})
	if updateRes.Error != nil {
		return accountModel{}, updateRes.Error
	}
	if updateRes.RowsAffected == 0 {
		return accountModel{}, domain.ErrInsufficientBalance
	}
	var payerAfter accountModel
	if err := tx.Where("id = ?", payer.ID).Take(&payerAfter).Error; err != nil {
		return accountModel{}, err
	}
	return payerAfter, nil
}

func (s *Store) createFreezeFlow(tx *gorm.DB, payerAfter accountModel, orderNo string, amount int64) error {
	flow := accountFlowModel{AccountID: payerAfter.ID, OrderNo: orderNo, FlowType: domain.FlowFreeze, Amount: amount, Direction: domain.DirectionDebit, BalanceSnapshot: payerAfter.Balance, FrozenSnapshot: payerAfter.FrozenBalance, Remark: "freeze funds", CreatedAt: time.Now()}
	return tx.Create(&flow).Error
}

func (s *Store) insertPayOrder(tx *gorm.DB, order payOrderModel) error {
	if err := tx.Create(&order).Error; err != nil {
		if isDuplicate(err) {
			return domain.ErrIdempotencyConflict
		}
		return err
	}
	return nil
}

func (s *Store) lockOrderForSettlement(tx *gorm.DB, orderNo string) (*payOrderModel, error) {
	var order payOrderModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("order_no = ?", orderNo).Take(&order).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	return &order, nil
}

func (s *Store) validateTriggerableSettlement(order payOrderModel) error {
	if order.Status != string(domain.PaymentSuccess) || order.SettlementStatus != string(domain.SettlementPending) {
		return domain.ErrOrderStatusConflict
	}
	return nil
}

func (s *Store) validateExecutableSettlement(order payOrderModel) error {
	if order.Status != string(domain.PaymentSuccess) {
		return domain.ErrOrderStatusConflict
	}
	if order.SettlementStatus != string(domain.SettlementProcessing) && order.SettlementStatus != string(domain.SettlementPending) && order.SettlementStatus != string(domain.SettlementFailed) {
		return domain.ErrOrderStatusConflict
	}
	return nil
}

func (s *Store) updateOrderSettlementStatus(tx *gorm.DB, orderNo string, status domain.SettlementStatus) error {
	return tx.Model(&payOrderModel{}).Where("order_no = ?", orderNo).Updates(map[string]interface{}{"settlement_status": string(status), "updated_at": time.Now()}).Error
}

func (s *Store) upsertSettlementTask(tx *gorm.DB, orderNo string, status domain.TaskStatus) error {
	task := settlementTaskModel{OrderNo: orderNo, Status: string(status), UpdatedAt: time.Now()}
	return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "order_no"}}, DoUpdates: clause.Assignments(map[string]interface{}{"status": string(status), "updated_at": time.Now()})}).Create(&task).Error
}

func (s *Store) lockSettlementAccounts(tx *gorm.DB, order payOrderModel) (accountModel, accountModel, error) {
	var payer accountModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", order.PayerAccountID).Take(&payer).Error; err != nil {
		return accountModel{}, accountModel{}, domain.ErrInvalidArgument
	}
	var payee accountModel
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", order.PayeeAccountID).Take(&payee).Error; err != nil {
		return accountModel{}, accountModel{}, domain.ErrInvalidArgument
	}
	return payer, payee, nil
}

func (s *Store) applySettlementTransfer(tx *gorm.DB, payer accountModel, payee accountModel, amount int64) error {
	payerUpdate := tx.Model(&accountModel{}).Where("id = ? AND version = ? AND frozen_balance >= ?", payer.ID, payer.Version, amount).Updates(map[string]interface{}{"frozen_balance": gorm.Expr("frozen_balance - ?", amount), "version": gorm.Expr("version + 1"), "updated_at": time.Now()})
	if payerUpdate.Error != nil {
		return payerUpdate.Error
	}
	if payerUpdate.RowsAffected == 0 {
		return domain.ErrInsufficientBalance
	}
	payeeUpdate := tx.Model(&accountModel{}).Where("id = ? AND version = ?", payee.ID, payee.Version).Updates(map[string]interface{}{"balance": gorm.Expr("balance + ?", amount), "version": gorm.Expr("version + 1"), "updated_at": time.Now()})
	if payeeUpdate.Error != nil {
		return payeeUpdate.Error
	}
	if payeeUpdate.RowsAffected == 0 {
		return domain.ErrOrderStatusConflict
	}
	return nil
}

func (s *Store) createSettlementArtifacts(tx *gorm.DB, orderNo string) error {
	task := settlementTaskModel{OrderNo: orderNo, Status: string(domain.TaskPending), RetryCount: 0, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "order_no"}}, DoNothing: true}).Create(&task).Error; err != nil {
		return err
	}
	outbox := outboxMessageModel{MsgID: "msg_" + orderNo, Topic: "settlement.trigger", BizKey: orderNo, Payload: orderNo, Status: string(domain.OutboxNew), RetryCount: 0, CreatedAt: time.Now(), UpdatedAt: time.Now()}
	if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "msg_id"}}, DoNothing: true}).Create(&outbox).Error; err != nil {
		return err
	}
	return nil
}

func (s *Store) GetOrder(orderNo string) (*domain.PayOrder, error) {
	var item payOrderModel
	if err := s.db.Where("order_no = ?", orderNo).Take(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	order := toDomainOrder(item)
	return &order, nil
}

func (s *Store) TriggerSettlement(orderNo string) (*domain.SettlementTask, error) {
	var output domain.SettlementTask
	err := s.db.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrderForSettlement(tx, orderNo)
		if err != nil {
			return err
		}
		if err = s.validateTriggerableSettlement(*order); err != nil {
			return err
		}
		if err = s.updateOrderSettlementStatus(tx, orderNo, domain.SettlementProcessing); err != nil {
			return err
		}
		if err = s.upsertSettlementTask(tx, orderNo, domain.TaskProcessing); err != nil {
			return err
		}
		output = domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskProcessing, RetryCount: 0, UpdatedAt: time.Now()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &output, nil
}

func (s *Store) ExecuteSettlement(orderNo string) (*domain.SettlementTask, error) {
	var result domain.SettlementTask
	err := s.db.Transaction(func(tx *gorm.DB) error {
		order, err := s.lockOrderForSettlement(tx, orderNo)
		if err != nil {
			return err
		}
		if err = s.validateExecutableSettlement(*order); err != nil {
			return err
		}

		payer, payee, err := s.lockSettlementAccounts(tx, *order)
		if err != nil {
			return err
		}
		if payer.FrozenBalance < order.Amount {
			_ = s.updateOrderSettlementStatus(tx, orderNo, domain.SettlementFailed)
			_ = tx.Exec("UPDATE settlement_task SET status=?, retry_count=retry_count+1, last_error=?, updated_at=? WHERE order_no=?", string(domain.TaskFailed), domain.ErrInsufficientBalance.Error(), time.Now(), orderNo).Error
			return domain.ErrInsufficientBalance
		}

		if err = s.updateOrderSettlementStatus(tx, orderNo, domain.SettlementProcessing); err != nil {
			return err
		}
		if err = s.applySettlementTransfer(tx, payer, payee, order.Amount); err != nil {
			return err
		}

		var payerAfter accountModel
		var payeeAfter accountModel
		if err := tx.Where("id = ?", payer.ID).Take(&payerAfter).Error; err != nil {
			return err
		}
		if err := tx.Where("id = ?", payee.ID).Take(&payeeAfter).Error; err != nil {
			return err
		}
		flowBuyer := accountFlowModel{AccountID: payer.ID, OrderNo: orderNo, FlowType: domain.FlowUnfreezeDebit, Amount: order.Amount, Direction: domain.DirectionDebit, BalanceSnapshot: payerAfter.Balance, FrozenSnapshot: payerAfter.FrozenBalance, Remark: "settlement debit from frozen", CreatedAt: time.Now()}
		flowPayee := accountFlowModel{AccountID: payee.ID, OrderNo: orderNo, FlowType: domain.FlowCreditIn, Amount: order.Amount, Direction: domain.DirectionCredit, BalanceSnapshot: payeeAfter.Balance, FrozenSnapshot: payeeAfter.FrozenBalance, Remark: "merchant credit in", CreatedAt: time.Now()}
		if err := tx.Create(&flowBuyer).Error; err != nil {
			return err
		}
		if err := tx.Create(&flowPayee).Error; err != nil {
			return err
		}

		if err = s.updateOrderSettlementStatus(tx, orderNo, domain.SettlementSuccess); err != nil {
			return err
		}
		if err := tx.Exec("UPDATE settlement_task SET status=?, updated_at=? WHERE order_no=?", string(domain.TaskSuccess), time.Now(), orderNo).Error; err != nil {
			return err
		}
		_ = tx.Exec("UPDATE message_outbox SET status=?, updated_at=? WHERE msg_id=?", string(domain.OutboxSent), time.Now(), "msg_"+orderNo).Error
		result = domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskSuccess, UpdatedAt: time.Now()}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Store) GetSettlementTask(orderNo string) (*domain.SettlementTask, error) {
	var item settlementTaskModel
	if err := s.db.Where("order_no = ?", orderNo).Take(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	task := domain.SettlementTask{OrderNo: item.OrderNo, Status: domain.TaskStatus(item.Status), RetryCount: item.RetryCount, LastError: item.LastError, UpdatedAt: item.UpdatedAt}
	return &task, nil
}

func (s *Store) GetAccount(accountID int64) (*domain.Account, error) {
	var item accountModel
	if err := s.db.Where("id = ?", accountID).Take(&item).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	account := domain.Account{ID: item.ID, UserID: item.UserID, AccountType: item.AccountType, Currency: item.Currency, Balance: item.Balance, FrozenBalance: item.FrozenBalance, Status: item.Status, Version: item.Version, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
	return &account, nil
}

func (s *Store) ListFlows(accountID int64, page int, pageSize int) []domain.AccountFlow {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	var items []accountFlowModel
	offset := (page - 1) * pageSize
	if err := s.db.Where("account_id = ?", accountID).Order("id desc").Offset(offset).Limit(pageSize).Find(&items).Error; err != nil {
		return []domain.AccountFlow{}
	}
	result := make([]domain.AccountFlow, 0, len(items))
	for _, item := range items {
		result = append(result, domain.AccountFlow{ID: item.ID, AccountID: item.AccountID, OrderNo: item.OrderNo, FlowType: item.FlowType, Amount: item.Amount, Direction: item.Direction, BalanceSnapshot: item.BalanceSnapshot, FrozenSnapshot: item.FrozenSnapshot, Remark: item.Remark, CreatedAt: item.CreatedAt})
	}
	return result
}

func (s *Store) DispatchOutboxBatch(limit int) (int, error) {
	if limit <= 0 {
		limit = 50
	}
	var messages []outboxMessageModel
	now := time.Now()
	err := s.db.Where("status IN ? AND (next_retry_at IS NULL OR next_retry_at <= ?)", []string{string(domain.OutboxNew), string(domain.OutboxFailed)}, now).
		Order("id asc").
		Limit(limit).
		Find(&messages).Error
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, message := range messages {
		orderNo := message.BizKey
		_, triggerErr := s.TriggerSettlement(orderNo)
		if triggerErr != nil && triggerErr != domain.ErrOrderStatusConflict {
			_ = s.markOutboxFailedWithPolicy(message.MsgID, message.RetryCount+1, triggerErr.Error())
			continue
		}

		_, executeErr := s.ExecuteSettlement(orderNo)
		if executeErr != nil && executeErr != domain.ErrOrderStatusConflict {
			_ = s.markOutboxFailedWithPolicy(message.MsgID, message.RetryCount+1, executeErr.Error())
			continue
		}

		_ = s.db.Model(&outboxMessageModel{}).Where("msg_id = ?", message.MsgID).Updates(map[string]interface{}{
			"status":           string(domain.OutboxSent),
			"last_error":       "",
			"alerted":          false,
			"dead_lettered_at": nil,
			"next_retry_at":    nil,
			"updated_at":       time.Now(),
		}).Error
		processed += 1
	}

	return processed, nil
}

func (s *Store) PullOutboxBatch(limit int) ([]domain.OutboxMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	var messages []outboxMessageModel
	now := time.Now()
	err := s.db.Where("status IN ? AND (next_retry_at IS NULL OR next_retry_at <= ?)", []string{string(domain.OutboxNew), string(domain.OutboxFailed)}, now).
		Order("id asc").
		Limit(limit).
		Find(&messages).Error
	if err != nil {
		return nil, err
	}
	result := make([]domain.OutboxMessage, 0, len(messages))
	for _, item := range messages {
		result = append(result, domain.OutboxMessage{
			MsgID:      item.MsgID,
			Topic:      item.Topic,
			BizKey:     item.BizKey,
			Payload:    item.Payload,
			Status:     domain.OutboxStatus(item.Status),
			RetryCount: item.RetryCount,
			CreatedAt:  item.CreatedAt,
			UpdatedAt:  item.UpdatedAt,
		})
	}
	return result, nil
}

func (s *Store) MarkOutboxSent(msgID string) error {
	return s.db.Model(&outboxMessageModel{}).Where("msg_id = ?", msgID).Updates(map[string]interface{}{
		"status":           string(domain.OutboxSent),
		"last_error":       "",
		"alerted":          false,
		"dead_lettered_at": nil,
		"next_retry_at":    nil,
		"updated_at":       time.Now(),
	}).Error
}

func (s *Store) MarkOutboxFailed(msgID string, retryCount int) error {
	return s.markOutboxFailedWithPolicy(msgID, retryCount, "DISPATCH_FAILED")
}

func (s *Store) markOutboxFailedWithPolicy(msgID string, retryCount int, lastError string) error {
	if retryCount < 1 {
		retryCount = 1
	}
	if lastError == "" {
		lastError = "DISPATCH_FAILED"
	}
	if retryCount >= s.maxOutboxRetry {
		now := time.Now()
		err := s.db.Model(&outboxMessageModel{}).Where("msg_id = ?", msgID).Updates(map[string]interface{}{
			"status":           string(domain.OutboxDead),
			"retry_count":      retryCount,
			"last_error":       lastError,
			"alerted":          true,
			"dead_lettered_at": now,
			"next_retry_at":    nil,
			"updated_at":       now,
		}).Error
		if err != nil {
			return err
		}
		observability.IncOutboxDead()
		s.notifyDeadLetter(msgID, retryCount, lastError)
		return nil
	}
	nextRetry := time.Now().Add(time.Duration(retryCount) * time.Second)
	return s.db.Model(&outboxMessageModel{}).Where("msg_id = ?", msgID).Updates(map[string]interface{}{
		"status":           string(domain.OutboxFailed),
		"retry_count":      retryCount,
		"last_error":       lastError,
		"alerted":          false,
		"dead_lettered_at": nil,
		"next_retry_at":    nextRetry,
		"updated_at":       time.Now(),
	}).Error
}

func (s *Store) ListDeadLetters(limit int) ([]domain.OutboxMessage, error) {
	if limit <= 0 {
		limit = 50
	}
	var messages []outboxMessageModel
	err := s.db.Where("status = ?", string(domain.OutboxDead)).Order("id desc").Limit(limit).Find(&messages).Error
	if err != nil {
		return nil, err
	}
	result := make([]domain.OutboxMessage, 0, len(messages))
	for _, item := range messages {
		result = append(result, domain.OutboxMessage{MsgID: item.MsgID, Topic: item.Topic, BizKey: item.BizKey, Payload: item.Payload, Status: domain.OutboxStatus(item.Status), RetryCount: item.RetryCount, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt})
	}
	return result, nil
}

func (s *Store) ReplayDeadLetter(msgID string) error {
	now := time.Now()
	return s.db.Model(&outboxMessageModel{}).Where("msg_id = ? AND status = ?", msgID, string(domain.OutboxDead)).Updates(map[string]interface{}{
		"status":           string(domain.OutboxFailed),
		"next_retry_at":    now,
		"alerted":          false,
		"last_error":       "",
		"dead_lettered_at": nil,
		"updated_at":       now,
	}).Error
}

func (s *Store) notifyDeadLetter(msgID string, retryCount int, lastError string) {
	if s.notifier == nil {
		return
	}
	var item outboxMessageModel
	if err := s.db.Where("msg_id = ?", msgID).Take(&item).Error; err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = s.notifier.NotifyDeadLetter(ctx, alert.Event{Type: "OUTBOX_DEAD", MsgID: msgID, BizKey: item.BizKey, RetryCount: retryCount, Error: lastError, At: time.Now().Format(time.RFC3339)})
}

func loadMaxOutboxRetry() int {
	raw := os.Getenv("MAX_OUTBOX_RETRY")
	if raw == "" {
		return 5
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < 1 {
		return 5
	}
	return parsed
}

func toDomainOrder(item payOrderModel) domain.PayOrder {
	return domain.PayOrder{OrderNo: item.OrderNo, IdempotencyKey: item.IdempotencyKey, PayerAccountID: item.PayerAccountID, PayeeAccountID: item.PayeeAccountID, Amount: item.Amount, Currency: item.Currency, Status: domain.PaymentStatus(item.Status), SettlementStatus: domain.SettlementStatus(item.SettlementStatus), FailReason: item.FailReason, CreatedAt: item.CreatedAt, UpdatedAt: item.UpdatedAt}
}

func isDuplicate(err error) bool {
	if err == nil {
		return false
	}
	message := err.Error()
	return strings.Contains(message, "Duplicate") || strings.Contains(message, "duplicate")
}
