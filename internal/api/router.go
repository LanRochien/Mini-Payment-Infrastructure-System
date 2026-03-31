package api

import (
	"context"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"minifinance/internal/domain"
	"minifinance/internal/observability"
	"minifinance/internal/service"
)

type API struct {
	svc         *service.Service
	idempotency *idempotencyManager
}

func NewRouter(svc *service.Service) *gin.Engine {
	router := gin.New()
	router.Use(gin.Logger())
	router.Use(gin.Recovery())
	router.Use(httpMetricsMiddleware())

	api := &API{svc: svc, idempotency: newIdempotencyManager()}
	router.Static("/frontend", resolveFrontendDir())
	router.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusTemporaryRedirect, "/frontend/")
	})
	router.GET("/health", api.health)
	router.GET("/metrics", gin.WrapH(promhttp.Handler()))
	v1 := router.Group("/api/v1")
	v1.Use(createRateLimitMiddleware())
	v1.POST("/payments", api.createPayment)
	v1.GET("/payments/:order_no", api.getPayment)
	v1.POST("/settlements/trigger", api.triggerSettlement)
	v1.GET("/settlements/:order_no", api.getSettlement)
	v1.GET("/accounts/:account_id", api.getAccount)
	v1.GET("/accounts/:account_id/flows", api.getFlows)
	v1.GET("/dlq/messages", api.listDeadLetters)
	v1.POST("/dlq/replay", api.replayDeadLetter)

	return router
}

func resolveFrontendDir() string {
	candidates := []string{
		"frontend",
		"../../frontend",
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return "frontend"
}

type apiResponse struct {
	Code      string      `json:"code"`
	Message   string      `json:"message"`
	RequestID string      `json:"request_id"`
	Data      interface{} `json:"data"`
}

func (a *API) createPayment(c *gin.Context) {
	idempotencyKey := c.GetHeader("Idempotency-Key")
	if idempotencyKey == "" {
		writeError(c, domain.ErrInvalidArgument, "Idempotency-Key is required")
		return
	}
	if cached, ok := a.idempotency.getCachedResponse(c.Request.Context(), idempotencyKey); ok {
		c.JSON(http.StatusOK, cached)
		return
	}
	var req domain.CreatePaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, domain.ErrInvalidArgument, err.Error())
		return
	}
	lockAcquired := a.idempotency.tryAcquireLock(c.Request.Context(), idempotencyKey)
	if lockAcquired {
		defer a.idempotency.releaseLock(context.Background(), idempotencyKey)
	}
	order, err := a.svc.CreatePayment(idempotencyKey, req)
	if err != nil {
		writeError(c, err, err.Error())
		return
	}
	response := apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: order}
	a.idempotency.cacheResponse(c.Request.Context(), idempotencyKey, response)
	c.JSON(http.StatusOK, response)
}

func (a *API) getPayment(c *gin.Context) {
	orderNo := c.Param("order_no")
	order, err := a.svc.GetPayment(orderNo)
	if err != nil {
		writeError(c, err, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: order})
}

func (a *API) triggerSettlement(c *gin.Context) {
	var req struct {
		OrderNo string `json:"order_no"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.OrderNo == "" {
		writeError(c, domain.ErrInvalidArgument, "invalid request")
		return
	}
	task, err := a.svc.TriggerSettlement(req.OrderNo)
	if err != nil {
		writeError(c, err, err.Error())
		return
	}
	go func(orderNo string) {
		if _, runErr := a.svc.RunSettlement(orderNo); runErr != nil {
			log.Printf("settlement execution failed, order=%s, err=%v", orderNo, runErr)
		}
	}(req.OrderNo)
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: task})
}

func (a *API) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "UP", "time": time.Now().Format(time.RFC3339)})
}

func (a *API) getSettlement(c *gin.Context) {
	orderNo := c.Param("order_no")
	task, err := a.svc.GetSettlement(orderNo)
	if err != nil {
		writeError(c, err, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: task})
}

func (a *API) getAccount(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("account_id"), 10, 64)
	if err != nil {
		writeError(c, domain.ErrInvalidArgument, "invalid account_id")
		return
	}
	account, err := a.svc.GetAccount(accountID)
	if err != nil {
		writeError(c, err, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: account})
}

func (a *API) getFlows(c *gin.Context) {
	accountID, err := strconv.ParseInt(c.Param("account_id"), 10, 64)
	if err != nil {
		writeError(c, domain.ErrInvalidArgument, "invalid account_id")
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	flows := a.svc.GetFlows(accountID, page, pageSize)
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: flows})
}

func (a *API) listDeadLetters(c *gin.Context) {
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	items, err := a.svc.ListDeadLetters(limit)
	if err != nil {
		writeError(c, err, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: items})
}

func (a *API) replayDeadLetter(c *gin.Context) {
	var req struct {
		MsgID string `json:"msg_id"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || req.MsgID == "" {
		writeError(c, domain.ErrInvalidArgument, "invalid request")
		return
	}
	if err := a.svc.ReplayDeadLetter(req.MsgID); err != nil {
		writeError(c, err, err.Error())
		return
	}
	c.JSON(http.StatusOK, apiResponse{Code: "OK", Message: "success", RequestID: getRequestID(c), Data: gin.H{"msg_id": req.MsgID}})
}

func getRequestID(c *gin.Context) string {
	requestID := c.GetHeader("X-Request-Id")
	if requestID == "" {
		requestID = "req_generated"
	}
	return requestID
}

func writeError(c *gin.Context, err error, message string) {
	code := "INTERNAL_ERROR"
	statusCode := http.StatusInternalServerError
	switch err {
	case domain.ErrInvalidArgument:
		code = "INVALID_ARGUMENT"
		statusCode = http.StatusBadRequest
	case domain.ErrInsufficientBalance:
		code = "INSUFFICIENT_BALANCE"
		statusCode = http.StatusBadRequest
	case domain.ErrIdempotencyConflict:
		code = "IDEMPOTENCY_CONFLICT"
		statusCode = http.StatusConflict
	case domain.ErrOrderStatusConflict:
		code = "ORDER_STATUS_CONFLICT"
		statusCode = http.StatusConflict
	case domain.ErrRateLimited:
		code = "RATE_LIMITED"
		statusCode = http.StatusTooManyRequests
	case domain.ErrNotFound:
		code = "NOT_FOUND"
		statusCode = http.StatusNotFound
	case domain.ErrNotSupported:
		code = "NOT_SUPPORTED"
		statusCode = http.StatusNotImplemented
	}
	c.JSON(statusCode, apiResponse{Code: code, Message: message, RequestID: getRequestID(c), Data: gin.H{}})
}

func httpMetricsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		path := c.FullPath()
		if path == "" {
			path = c.Request.URL.Path
		}
		observability.ObserveHTTPRequest(c.Request.Method, path, c.Writer.Status(), time.Since(start))
	}
}
