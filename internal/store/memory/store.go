package memory

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"minifinance/internal/domain"
)

type Store struct {
	mu            sync.Mutex
	persistPath   string
	accounts      map[int64]*domain.Account
	orders        map[string]*domain.PayOrder
	idemToOrder   map[string]string
	idemSignature map[string]string
	flows         []domain.AccountFlow
	tasks         map[string]*domain.SettlementTask
	outbox        map[string]*domain.OutboxMessage
	nextFlowID    int64
}

type snapshot struct {
	Accounts      map[int64]domain.Account       `json:"accounts"`
	Orders        map[string]domain.PayOrder     `json:"orders"`
	IdemToOrder   map[string]string              `json:"idem_to_order"`
	IdemSignature map[string]string              `json:"idem_signature"`
	Flows         []domain.AccountFlow           `json:"flows"`
	Tasks         map[string]domain.SettlementTask `json:"tasks"`
	Outbox        map[string]domain.OutboxMessage  `json:"outbox"`
	NextFlowID    int64                          `json:"next_flow_id"`
}

func NewStore() *Store {
	return &Store{
		accounts:      map[int64]*domain.Account{},
		orders:        map[string]*domain.PayOrder{},
		idemToOrder:   map[string]string{},
		idemSignature: map[string]string{},
		flows:         make([]domain.AccountFlow, 0, 64),
		tasks:         map[string]*domain.SettlementTask{},
		outbox:        map[string]*domain.OutboxMessage{},
		nextFlowID:    1,
	}
}

func NewStoreWithPersistence(path string) *Store {
	store := NewStore()
	store.persistPath = path
	store.loadSnapshot()
	return store
}

func (s *Store) loadSnapshot() {
	if s.persistPath == "" {
		return
	}
	body, err := os.ReadFile(s.persistPath)
	if err != nil {
		return
	}
	var data snapshot
	if err = json.Unmarshal(body, &data); err != nil {
		return
	}
	for id, account := range data.Accounts {
		copyValue := account
		s.accounts[id] = &copyValue
	}
	for orderNo, order := range data.Orders {
		copyValue := order
		s.orders[orderNo] = &copyValue
	}
	for key, task := range data.Tasks {
		copyValue := task
		s.tasks[key] = &copyValue
	}
	for key, outbox := range data.Outbox {
		copyValue := outbox
		s.outbox[key] = &copyValue
	}
	s.idemToOrder = data.IdemToOrder
	if s.idemToOrder == nil {
		s.idemToOrder = map[string]string{}
	}
	s.idemSignature = data.IdemSignature
	if s.idemSignature == nil {
		s.idemSignature = map[string]string{}
	}
	s.flows = data.Flows
	if s.flows == nil {
		s.flows = make([]domain.AccountFlow, 0, 64)
	}
	if data.NextFlowID > 0 {
		s.nextFlowID = data.NextFlowID
	}
}

func (s *Store) persistLocked() {
	if s.persistPath == "" {
		return
	}
	data := snapshot{
		Accounts:      map[int64]domain.Account{},
		Orders:        map[string]domain.PayOrder{},
		IdemToOrder:   s.idemToOrder,
		IdemSignature: s.idemSignature,
		Flows:         s.flows,
		Tasks:         map[string]domain.SettlementTask{},
		Outbox:        map[string]domain.OutboxMessage{},
		NextFlowID:    s.nextFlowID,
	}
	for id, account := range s.accounts {
		data.Accounts[id] = *account
	}
	for orderNo, order := range s.orders {
		data.Orders[orderNo] = *order
	}
	for key, task := range s.tasks {
		data.Tasks[key] = *task
	}
	for key, outbox := range s.outbox {
		data.Outbox[key] = *outbox
	}
	body, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(s.persistPath), 0755)
	tempPath := s.persistPath + ".tmp"
	if err = os.WriteFile(tempPath, body, 0644); err != nil {
		return
	}
	_ = os.Rename(tempPath, s.persistPath)
}

func (s *Store) SeedAccount(account domain.Account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	account.CreatedAt = now
	account.UpdatedAt = now
	copyValue := account
	s.accounts[account.ID] = &copyValue
	s.persistLocked()
}

func (s *Store) CreatePayment(idempotencyKey string, req domain.CreatePaymentRequest) (*domain.PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	signature := fmt.Sprintf("%s|%d|%d|%d|%s", req.OrderNo, req.PayerAccountID, req.PayeeAccountID, req.Amount, req.Currency)
	if existingOrderNo, ok := s.idemToOrder[idempotencyKey]; ok {
		if s.idemSignature[idempotencyKey] != signature {
			return nil, domain.ErrIdempotencyConflict
		}
		order := *s.orders[existingOrderNo]
		return &order, nil
	}

	payer, ok := s.accounts[req.PayerAccountID]
	if !ok {
		return nil, domain.ErrInvalidArgument
	}
	payee, ok := s.accounts[req.PayeeAccountID]
	if !ok {
		return nil, domain.ErrInvalidArgument
	}
	if req.Amount <= 0 || req.Currency == "" || req.OrderNo == "" || req.PayerAccountID == req.PayeeAccountID {
		return nil, domain.ErrInvalidArgument
	}
	if payer.Currency != req.Currency || payee.Currency != req.Currency {
		return nil, domain.ErrInvalidArgument
	}
	if payer.Status != 1 || payee.Status != 1 {
		return nil, domain.ErrInvalidArgument
	}

	orderNow := time.Now()
	order := &domain.PayOrder{
		OrderNo:          req.OrderNo,
		IdempotencyKey:   idempotencyKey,
		PayerAccountID:   req.PayerAccountID,
		PayeeAccountID:   req.PayeeAccountID,
		Amount:           req.Amount,
		Currency:         req.Currency,
		Status:           domain.PaymentInit,
		SettlementStatus: domain.SettlementPending,
		CreatedAt:        orderNow,
		UpdatedAt:        orderNow,
	}

	if order.Status != domain.PaymentInit {
		return nil, domain.ErrOrderStatusConflict
	}
	order.Status = domain.PaymentProcessing
	order.UpdatedAt = time.Now()

	if payer.Balance < req.Amount {
		order.Status = domain.PaymentFailed
		order.FailReason = domain.ErrInsufficientBalance.Error()
		s.orders[order.OrderNo] = order
		s.idemToOrder[idempotencyKey] = order.OrderNo
		s.idemSignature[idempotencyKey] = signature
		s.persistLocked()
		orderCopy := *order
		return &orderCopy, domain.ErrInsufficientBalance
	}

	payer.Balance -= req.Amount
	payer.FrozenBalance += req.Amount
	payer.Version += 1
	payer.UpdatedAt = time.Now()

	s.nextFlowID++
	flow := domain.AccountFlow{
		ID:              s.nextFlowID,
		AccountID:       payer.ID,
		OrderNo:         order.OrderNo,
		FlowType:        domain.FlowFreeze,
		Amount:          req.Amount,
		Direction:       domain.DirectionDebit,
		BalanceSnapshot: payer.Balance,
		FrozenSnapshot:  payer.FrozenBalance,
		Remark:          "freeze funds",
		CreatedAt:       time.Now(),
	}
	s.flows = append(s.flows, flow)

	order.Status = domain.PaymentSuccess
	order.SettlementStatus = domain.SettlementPending
	order.UpdatedAt = time.Now()
	s.orders[order.OrderNo] = order
	s.idemToOrder[idempotencyKey] = order.OrderNo
	s.idemSignature[idempotencyKey] = signature

	task := &domain.SettlementTask{
		OrderNo:    order.OrderNo,
		Status:     domain.TaskPending,
		RetryCount: 0,
		UpdatedAt:  time.Now(),
	}
	s.tasks[order.OrderNo] = task

	msg := &domain.OutboxMessage{
		MsgID:      "msg_" + order.OrderNo,
		Topic:      "settlement.trigger",
		BizKey:     order.OrderNo,
		Payload:    order.OrderNo,
		Status:     domain.OutboxNew,
		RetryCount: 0,
		CreatedAt:  time.Now(),
		UpdatedAt:  time.Now(),
	}
	s.outbox[msg.MsgID] = msg
	s.persistLocked()

	orderCopy := *order
	return &orderCopy, nil
}

func (s *Store) GetOrder(orderNo string) (*domain.PayOrder, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[orderNo]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copyValue := *order
	return &copyValue, nil
}

func (s *Store) TriggerSettlement(orderNo string) (*domain.SettlementTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[orderNo]
	if !ok {
		return nil, domain.ErrNotFound
	}
	if order.Status != domain.PaymentSuccess || order.SettlementStatus != domain.SettlementPending {
		return nil, domain.ErrOrderStatusConflict
	}
	order.SettlementStatus = domain.SettlementProcessing
	order.UpdatedAt = time.Now()
	task := s.tasks[orderNo]
	if task == nil {
		task = &domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskPending}
		s.tasks[orderNo] = task
	}
	task.Status = domain.TaskProcessing
	task.UpdatedAt = time.Now()
	s.persistLocked()
	copyValue := *task
	return &copyValue, nil
}

func (s *Store) ExecuteSettlement(orderNo string) (*domain.SettlementTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	order, ok := s.orders[orderNo]
	if !ok {
		return nil, domain.ErrNotFound
	}
	if order.Status != domain.PaymentSuccess {
		return nil, domain.ErrOrderStatusConflict
	}
	if order.SettlementStatus != domain.SettlementProcessing && order.SettlementStatus != domain.SettlementFailed && order.SettlementStatus != domain.SettlementPending {
		return nil, domain.ErrOrderStatusConflict
	}
	payer := s.accounts[order.PayerAccountID]
	payee := s.accounts[order.PayeeAccountID]
	if payer == nil || payee == nil {
		return nil, domain.ErrInvalidArgument
	}
	if payer.FrozenBalance < order.Amount {
		order.SettlementStatus = domain.SettlementFailed
		task := s.tasks[orderNo]
		if task == nil {
			task = &domain.SettlementTask{OrderNo: orderNo, Status: domain.TaskFailed}
			s.tasks[orderNo] = task
		}
		task.Status = domain.TaskFailed
		task.RetryCount += 1
		task.LastError = domain.ErrInsufficientBalance.Error()
		task.UpdatedAt = time.Now()
		s.persistLocked()
		copyValue := *task
		return &copyValue, domain.ErrInsufficientBalance
	}

	order.SettlementStatus = domain.SettlementProcessing
	order.UpdatedAt = time.Now()

	payer.FrozenBalance -= order.Amount
	payer.Version += 1
	payer.UpdatedAt = time.Now()
	payee.Balance += order.Amount
	payee.Version += 1
	payee.UpdatedAt = time.Now()

	s.nextFlowID++
	flowBuyer := domain.AccountFlow{
		ID:              s.nextFlowID,
		AccountID:       payer.ID,
		OrderNo:         order.OrderNo,
		FlowType:        domain.FlowUnfreezeDebit,
		Amount:          order.Amount,
		Direction:       domain.DirectionDebit,
		BalanceSnapshot: payer.Balance,
		FrozenSnapshot:  payer.FrozenBalance,
		Remark:          "settlement debit from frozen",
		CreatedAt:       time.Now(),
	}
	s.flows = append(s.flows, flowBuyer)

	s.nextFlowID++
	flowPayee := domain.AccountFlow{
		ID:              s.nextFlowID,
		AccountID:       payee.ID,
		OrderNo:         order.OrderNo,
		FlowType:        domain.FlowCreditIn,
		Amount:          order.Amount,
		Direction:       domain.DirectionCredit,
		BalanceSnapshot: payee.Balance,
		FrozenSnapshot:  payee.FrozenBalance,
		Remark:          "merchant credit in",
		CreatedAt:       time.Now(),
	}
	s.flows = append(s.flows, flowPayee)

	order.SettlementStatus = domain.SettlementSuccess
	order.UpdatedAt = time.Now()
	task := s.tasks[orderNo]
	if task == nil {
		task = &domain.SettlementTask{OrderNo: orderNo}
		s.tasks[orderNo] = task
	}
	task.Status = domain.TaskSuccess
	task.UpdatedAt = time.Now()

	if outbox, ok := s.outbox["msg_"+orderNo]; ok {
		outbox.Status = domain.OutboxSent
		outbox.UpdatedAt = time.Now()
	}
	s.persistLocked()

	copyValue := *task
	return &copyValue, nil
}

func (s *Store) GetSettlementTask(orderNo string) (*domain.SettlementTask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, ok := s.tasks[orderNo]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copyValue := *task
	return &copyValue, nil
}

func (s *Store) GetAccount(accountID int64) (*domain.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	account, ok := s.accounts[accountID]
	if !ok {
		return nil, domain.ErrNotFound
	}
	copyValue := *account
	return &copyValue, nil
}

func (s *Store) ListFlows(accountID int64, page int, pageSize int) []domain.AccountFlow {
	s.mu.Lock()
	defer s.mu.Unlock()
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	buffer := make([]domain.AccountFlow, 0)
	for _, item := range s.flows {
		if item.AccountID == accountID {
			buffer = append(buffer, item)
		}
	}
	start := (page - 1) * pageSize
	if start >= len(buffer) {
		return []domain.AccountFlow{}
	}
	end := start + pageSize
	if end > len(buffer) {
		end = len(buffer)
	}
	result := make([]domain.AccountFlow, end-start)
	copy(result, buffer[start:end])
	return result
}
