package main

import (
	"flag"
	"flashsale/pkg/envx"
	"flashsale/services/product/rpc/internal/config"
	"flashsale/services/product/rpc/internal/server"
	"flashsale/services/product/rpc/internal/svc"
	_ "time/tzdata"

	productpb "flashsale/services/product/rpc/pb"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

var configFile = flag.String("f", "services/product/rpc/etc/product.yaml", "config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	c.Etcd.Hosts = envx.CSV("ETCD_HOSTS", c.Etcd.Hosts)
	c.DatabaseDSN = envx.String("MYSQL_DSN", c.DatabaseDSN)
	c.CacheRedis.Addr = envx.String("REDIS_ADDR", c.CacheRedis.Addr)
	c.CacheRedis.Password = envx.String("REDIS_PASSWORD", c.CacheRedis.Password)

	serviceContext := svc.NewServiceContext(c)

	serverInstance := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		productpb.RegisterProductServiceServer(grpcServer, server.NewProductServer(serviceContext))
	})
	defer serverInstance.Stop()
	defer func() {
		_ = serviceContext.Close()
	}()

	logx.Infof("product.rpc listening at %s", c.ListenOn)
	serverInstance.Start()
}
