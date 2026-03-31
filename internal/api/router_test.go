package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"minifinance/internal/domain"
	"minifinance/internal/service"
	"minifinance/internal/store/memory"
)

func newTestRouter() http.Handler {
	store := memory.NewStore()
	store.SeedAccount(domain.Account{ID: 10001, UserID: "buyer_001", AccountType: domain.AccountTypeBuyer, Currency: "CNY", Balance: 1_000_000, FrozenBalance: 0, Status: 1, Version: 0})
	store.SeedAccount(domain.Account{ID: 20001, UserID: "merchant_001", AccountType: domain.AccountTypeMerchant, Currency: "CNY", Balance: 0, FrozenBalance: 0, Status: 1, Version: 0})
	svc := service.NewService(store)
	return NewRouter(svc)
}

func TestCreatePaymentAPI(t *testing.T) {
	router := newTestRouter()
	payload := map[string]interface{}{
		"order_no":         "PO_API_1",
		"payer_account_id": 10001,
		"payee_account_id": 20001,
		"amount":           100,
		"currency":         "CNY",
	}
	body, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payments", bytes.NewBuffer(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "idem_api_1")
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d, body=%s", w.Code, w.Body.String())
	}
}

func TestTriggerSettlementAPI(t *testing.T) {
	router := newTestRouter()
	createPayload := map[string]interface{}{
		"order_no":         "PO_API_2",
		"payer_account_id": 10001,
		"payee_account_id": 20001,
		"amount":           100,
		"currency":         "CNY",
	}
	body, _ := json.Marshal(createPayload)
	createReq := httptest.NewRequest(http.MethodPost, "/api/v1/payments", bytes.NewBuffer(body))
	createReq.Header.Set("Content-Type", "application/json")
	createReq.Header.Set("Idempotency-Key", "idem_api_2")
	createW := httptest.NewRecorder()
	router.ServeHTTP(createW, createReq)
	if createW.Code != http.StatusOK {
		t.Fatalf("create payment failed: %s", createW.Body.String())
	}

	triggerPayload := map[string]interface{}{"order_no": "PO_API_2"}
	triggerBody, _ := json.Marshal(triggerPayload)
	triggerReq := httptest.NewRequest(http.MethodPost, "/api/v1/settlements/trigger", bytes.NewBuffer(triggerBody))
	triggerReq.Header.Set("Content-Type", "application/json")
	triggerW := httptest.NewRecorder()
	router.ServeHTTP(triggerW, triggerReq)
	if triggerW.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d, body=%s", triggerW.Code, triggerW.Body.String())
	}
}

func TestHealthAPI(t *testing.T) {
	router := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestFrontendPage(t *testing.T) {
	router := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307, got %d", w.Code)
	}
	if location := w.Header().Get("Location"); location != "/frontend/" {
		t.Fatalf("expected location /frontend/, got %s", location)
	}

	reqFrontend := httptest.NewRequest(http.MethodGet, "/frontend/", nil)
	wFrontend := httptest.NewRecorder()
	router.ServeHTTP(wFrontend, reqFrontend)
	if wFrontend.Code != http.StatusOK {
		t.Fatalf("expected 200 for frontend page, got %d", wFrontend.Code)
	}
}

func TestRateLimiterAPI(t *testing.T) {
	router := newTestRouter()
	hitLimited := false
	for i := 0; i < 360; i++ {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/10001", nil)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		if w.Code == http.StatusTooManyRequests {
			hitLimited = true
			break
		}
	}
	if !hitLimited {
		t.Fatalf("expected to hit rate limiter but never got 429")
	}
}

func TestMetricsEndpoint(t *testing.T) {
	router := newTestRouter()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	w := httptest.NewRecorder()
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
}

func TestDLQEndpointsNotSupportedOnMemory(t *testing.T) {
	router := newTestRouter()
	reqList := httptest.NewRequest(http.MethodGet, "/api/v1/dlq/messages?limit=10", nil)
	wList := httptest.NewRecorder()
	router.ServeHTTP(wList, reqList)
	if wList.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501, got %d", wList.Code)
	}

	body := bytes.NewBufferString(`{"msg_id":"msg_x"}`)
	reqReplay := httptest.NewRequest(http.MethodPost, "/api/v1/dlq/replay", body)
	reqReplay.Header.Set("Content-Type", "application/json")
	wReplay := httptest.NewRecorder()
	router.ServeHTTP(wReplay, reqReplay)
	if wReplay.Code != http.StatusNotImplemented {
		t.Fatalf("expected 501, got %d", wReplay.Code)
	}
}

func TestGetPaymentSettlementAndFlows(t *testing.T) {
	router := newTestRouter()
	payload := map[string]interface{}{
		"order_no":         "PO_API_Q_1",
		"payer_account_id": 10001,
		"payee_account_id": 20001,
		"amount":           100,
		"currency":         "CNY",
	}
	body, _ := json.Marshal(payload)
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/v1/payments", bytes.NewBuffer(body))
	reqCreate.Header.Set("Content-Type", "application/json")
	reqCreate.Header.Set("Idempotency-Key", "idem_api_q_1")
	wCreate := httptest.NewRecorder()
	router.ServeHTTP(wCreate, reqCreate)
	if wCreate.Code != http.StatusOK {
		t.Fatalf("create failed: %s", wCreate.Body.String())
	}

	reqGet := httptest.NewRequest(http.MethodGet, "/api/v1/payments/PO_API_Q_1", nil)
	wGet := httptest.NewRecorder()
	router.ServeHTTP(wGet, reqGet)
	if wGet.Code != http.StatusOK {
		t.Fatalf("get payment failed: %d", wGet.Code)
	}

	reqTrig := httptest.NewRequest(http.MethodPost, "/api/v1/settlements/trigger", bytes.NewBufferString(`{"order_no":"PO_API_Q_1"}`))
	reqTrig.Header.Set("Content-Type", "application/json")
	wTrig := httptest.NewRecorder()
	router.ServeHTTP(wTrig, reqTrig)
	if wTrig.Code != http.StatusOK {
		t.Fatalf("trigger failed: %d", wTrig.Code)
	}

	reqSettle := httptest.NewRequest(http.MethodGet, "/api/v1/settlements/PO_API_Q_1", nil)
	wSettle := httptest.NewRecorder()
	router.ServeHTTP(wSettle, reqSettle)
	if wSettle.Code != http.StatusOK {
		t.Fatalf("get settlement failed: %d", wSettle.Code)
	}

	reqFlows := httptest.NewRequest(http.MethodGet, "/api/v1/accounts/10001/flows?page=1&page_size=10", nil)
	wFlows := httptest.NewRecorder()
	router.ServeHTTP(wFlows, reqFlows)
	if wFlows.Code != http.StatusOK {
		t.Fatalf("get flows failed: %d", wFlows.Code)
	}
}
