package main

import (
	"flag"
	"flashsale/api/internal/config"
	"flashsale/api/internal/handler"
	"flashsale/api/internal/svc"
	"flashsale/pkg/envx"
	"fmt"
	"net/http"
	"os"
	"time"
	_ "time/tzdata"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/rest"
)

var configFile = flag.String("f", "api/etc.yaml", "config file")
var healthCheck = flag.Bool("health-check", false, "check the local API readiness endpoint and exit")

func runHealthCheck() {
	client := &http.Client{Timeout: 5 * time.Second}

	resp, err := client.Get("http://127.0.0.1:8081/readyz")

	if err != nil {
		os.Exit(1)
	}
	defer resp.Body.Close()

	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		os.Exit(1)
	}
}

func validateConfig(c config.Config) {
	if len(c.Auth.AdminSecret) < 16 || len(c.Auth.UserSecret) < 16 {
		panic("JWT secrets must be at least 16 characters")
	}
	if len(c.Payment.CallbackSecret) < 16 {
		panic("payment callback secret must be at least 16 characters")
	}
	if c.Auth.AdminSecret == c.Auth.UserSecret {
		panic(fmt.Errorf("admin and front JWT secrets must be different"))
	}
}

func main() {
	flag.Parse()

	if *healthCheck {
		runHealthCheck()
		return
	}

	var c config.Config
	conf.MustLoad(*configFile, &c)

	etcdHosts := envx.CSV("ETCD_HOSTS", c.UserRpc.Etcd.Hosts)
	c.UserRpc.Etcd.Hosts = etcdHosts
	c.ProductRpc.Etcd.Hosts = etcdHosts
	c.FlashSaleRpc.Etcd.Hosts = etcdHosts
	c.Auth.AdminSecret = envx.String("ADMIN_JWT_SECRET", c.Auth.AdminSecret)
	c.Auth.UserSecret = envx.String("USER_JWT_SECRET", c.Auth.UserSecret)
	c.Auth.ExpireSeconds = envx.Int64("JWT_EXPIRE_SECONDS", c.Auth.ExpireSeconds)
	c.Payment.CallbackSecret = envx.String("PAYMENT_CALLBACK_SECRET", c.Payment.CallbackSecret)
	c.Payment.CallbackMaxSkewSeconds = envx.Int64("PAYMENT_CALLBACK_MAX_SKEW_SECONDS", c.Payment.CallbackMaxSkewSeconds)
	c.Payment.EnableMock = envx.Bool("PAYMENT_ENABLE_MOCK", c.Payment.EnableMock)
	c.CORSAllowedOrigins = envx.CSV("CORS_ALLOWED_ORIGINS", c.CORSAllowedOrigins)
	validateConfig(c)

	serviceContext := svc.NewServiceContext(c)

	server := rest.MustNewServer(c.RestConf, rest.WithCustomCors(func(header http.Header) {
		header.Set("Access-Control-Allow-Headers", "Content-Type,Authorization,X-Payment-Timestamp,X-Payment-Signature")
		header.Set("Access-Control-Allow-Methods", "GET,POST,PUT,DELETE,OPTIONS")
	}, nil, c.CORSAllowedOrigins...))
	defer server.Stop()

	server.AddRoutes([]rest.Route{
		{Method: http.MethodGet, Path: "/healthz", Handler: handler.Health()},
		{Method: http.MethodGet, Path: "/readyz", Handler: handler.Ready(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/health/ready", Handler: handler.Ready(serviceContext)},

		{Method: http.MethodPost, Path: "/api/v1/admin/auth/login", Handler: handler.AdminLogin(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/auth/login", Handler: handler.UserLogin(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/auth/register", Handler: handler.Register(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/auth/verification-codes", Handler: handler.SendEmail(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/admin/users", Handler: handler.AdminUserList(serviceContext)},

		{Method: http.MethodGet, Path: "/api/v1/products", Handler: handler.ProductList(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/products/detail", Handler: handler.ProductGet(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/admin/products", Handler: handler.ProductAdd(serviceContext)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/products", Handler: handler.ProductDelete(serviceContext)},
		{Method: http.MethodPut, Path: "/api/v1/admin/products", Handler: handler.ProductUpdate(serviceContext)},

		{Method: http.MethodGet, Path: "/api/v1/admin/flash-sales", Handler: handler.FlashSaleList(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/admin/flash-sales/products", Handler: handler.FlashSaleProducts(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/admin/flash-sales/detail", Handler: handler.FlashSaleGet(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/admin/flash-sales", Handler: handler.FlashSaleAdd(serviceContext)},
		{Method: http.MethodDelete, Path: "/api/v1/admin/flash-sales", Handler: handler.FlashSaleDelete(serviceContext)},
		{Method: http.MethodPut, Path: "/api/v1/admin/flash-sales", Handler: handler.FlashSaleUpdate(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/flash-sales", Handler: handler.PublicFlashSaleList(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/flash-sales/detail", Handler: handler.PublicFlashSaleDetail(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/flash-sales/orders", Handler: handler.SubmitOrder(serviceContext)},
		{Method: http.MethodGet, Path: "/api/v1/flash-sales/orders/result", Handler: handler.OrderResult(serviceContext)},

		{Method: http.MethodPost, Path: "/api/v1/payments", Handler: handler.CreatePayment(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/payments/callback", Handler: handler.PaymentCallback(serviceContext)},
		{Method: http.MethodPost, Path: "/api/v1/dev/payments/mock", Handler: handler.MockPayment(serviceContext)},
	})

	logx.Infof("flash-api listening at %s:%d", c.Host, c.Port)
	server.Start()
}
