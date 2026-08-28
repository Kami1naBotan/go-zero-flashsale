package main

import (
	"flag"
	"flashsale/pkg/envx"
	"flashsale/services/user/rpc/internal/config"
	"flashsale/services/user/rpc/internal/server"
	"flashsale/services/user/rpc/internal/svc"
	userpb "flashsale/services/user/rpc/pb"
	_ "time/tzdata"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

var configFile = flag.String("f", "services/user/rpc/etc/user.yaml", "config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	c.Etcd.Hosts = envx.CSV("ETCD_HOSTS", c.Etcd.Hosts)
	c.DatabaseDSN = envx.String("MYSQL_DSN", c.DatabaseDSN)
	c.CacheRedis.Addr = envx.String("REDIS_ADDR", c.CacheRedis.Addr)
	c.CacheRedis.Password = envx.String("REDIS_PASSWORD", c.CacheRedis.Password)
	c.Mail.Mode = envx.String("MAIL_MODE", c.Mail.Mode)
	c.Mail.Host = envx.String("SMTP_HOST", c.Mail.Host)
	c.Mail.Port = envx.Int("SMTP_PORT", c.Mail.Port)
	c.Mail.Username = envx.String("SMTP_USERNAME", c.Mail.Username)
	c.Mail.Password = envx.String("SMTP_PASSWORD", c.Mail.Password)
	c.Mail.From = envx.String("SMTP_FROM", c.Mail.From)
	c.Mail.ExposeCode = envx.Bool("MAIL_EXPOSE_CODE", c.Mail.ExposeCode)

	serviceContext := svc.NewServiceContext(c)
	serverInstance := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		userpb.RegisterUserServer(grpcServer, server.NewUserServer(serviceContext))
	})
	defer serverInstance.Stop()
	defer func() {
		_ = serviceContext.Close()
	}()

	logx.Infof("user.rpc listening at %s", c.ListenOn)
	serverInstance.Start()
}
