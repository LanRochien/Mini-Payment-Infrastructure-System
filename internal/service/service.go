package service

import (
	"minifinance/internal/domain"
)

type PaymentStore interface {
	CreatePayment(idempotencyKey string, req domain.CreatePaymentRequest) (*domain.PayOrder, error)
	GetOrder(orderNo string) (*domain.PayOrder, error)
}

type SettlementStore interface {
	TriggerSettlement(orderNo string) (*domain.SettlementTask, error)
	ExecuteSettlement(orderNo string) (*domain.SettlementTask, error)
	GetSettlementTask(orderNo string) (*domain.SettlementTask, error)
}

type AccountStore interface {
	SeedAccount(account domain.Account)
	GetAccount(accountID int64) (*domain.Account, error)
	ListFlows(accountID int64, page int, pageSize int) []domain.AccountFlow
}

type Store interface {
	PaymentStore
	SettlementStore
	AccountStore
}

type Service struct {
	paymentStore    PaymentStore
	settlementStore SettlementStore
	accountStore    AccountStore
	outboxStore     any
}

type outboxDispatcher interface {
	DispatchOutboxBatch(limit int) (int, error)
}

type outboxPuller interface {
	PullOutboxBatch(limit int) ([]domain.OutboxMessage, error)
	MarkOutboxSent(msgID string) error
	MarkOutboxFailed(msgID string, retryCount int) error
}

type deadLetterManager interface {
	ListDeadLetters(limit int) ([]domain.OutboxMessage, error)
	ReplayDeadLetter(msgID string) error
}

func NewService(store Store) *Service {
	return NewServiceWithPorts(store, store, store, store)
}

func NewServiceWithPorts(paymentStore PaymentStore, settlementStore SettlementStore, accountStore AccountStore, outboxStore any) *Service {
	return &Service{
		paymentStore:    paymentStore,
		settlementStore: settlementStore,
		accountStore:    accountStore,
		outboxStore:     outboxStore,
	}
}

func (s *Service) CreatePayment(idempotencyKey string, req domain.CreatePaymentRequest) (*domain.PayOrder, error) {
	return s.paymentStore.CreatePayment(idempotencyKey, req)
}

func (s *Service) GetPayment(orderNo string) (*domain.PayOrder, error) {
	return s.paymentStore.GetOrder(orderNo)
}

func (s *Service) TriggerSettlement(orderNo string) (*domain.SettlementTask, error) {
	return s.settlementStore.TriggerSettlement(orderNo)
}

func (s *Service) RunSettlement(orderNo string) (*domain.SettlementTask, error) {
	return s.settlementStore.ExecuteSettlement(orderNo)
}

func (s *Service) GetSettlement(orderNo string) (*domain.SettlementTask, error) {
	return s.settlementStore.GetSettlementTask(orderNo)
}

func (s *Service) GetAccount(accountID int64) (*domain.Account, error) {
	return s.accountStore.GetAccount(accountID)
}

func (s *Service) GetFlows(accountID int64, page int, pageSize int) []domain.AccountFlow {
	return s.accountStore.ListFlows(accountID, page, pageSize)
}

func (s *Service) SeedAccount(account domain.Account) {
	s.accountStore.SeedAccount(account)
}

func (s *Service) DispatchOutboxBatch(limit int) (int, error) {
	dispatcher, ok := s.outboxStore.(outboxDispatcher)
	if !ok {
		return 0, domain.ErrNotSupported
	}
	if limit <= 0 {
		limit = 50
	}
	return dispatcher.DispatchOutboxBatch(limit)
}

func (s *Service) PullOutboxBatch(limit int) ([]domain.OutboxMessage, error) {
	puller, ok := s.outboxStore.(outboxPuller)
	if !ok {
		return nil, domain.ErrNotSupported
	}
	if limit <= 0 {
		limit = 50
	}
	return puller.PullOutboxBatch(limit)
}

func (s *Service) MarkOutboxSent(msgID string) error {
	puller, ok := s.outboxStore.(outboxPuller)
	if !ok {
		return domain.ErrNotSupported
	}
	return puller.MarkOutboxSent(msgID)
}

func (s *Service) MarkOutboxFailed(msgID string, retryCount int) error {
	puller, ok := s.outboxStore.(outboxPuller)
	if !ok {
		return domain.ErrNotSupported
	}
	return puller.MarkOutboxFailed(msgID, retryCount)
}

func (s *Service) ListDeadLetters(limit int) ([]domain.OutboxMessage, error) {
	manager, ok := s.outboxStore.(deadLetterManager)
	if !ok {
		return nil, domain.ErrNotSupported
	}
	return manager.ListDeadLetters(limit)
}

func (s *Service) ReplayDeadLetter(msgID string) error {
	manager, ok := s.outboxStore.(deadLetterManager)
	if !ok {
		return domain.ErrNotSupported
	}
	return manager.ReplayDeadLetter(msgID)
}
