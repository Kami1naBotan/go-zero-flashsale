package main

import (
	"context"
	"flag"
	"flashsale/pkg/envx"
	"flashsale/pkg/messaging"
	"flashsale/services/seckill/rpc/internal/logic"
	"flashsale/services/seckill/rpc/internal/svc"
	_ "time/tzdata"

	seckillpb "flashsale/services/seckill/rpc/pb"

	"flashsale/services/seckill/rpc/internal/config"
	"flashsale/services/seckill/rpc/internal/server"

	"github.com/zeromicro/go-zero/core/conf"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/zrpc"
	"google.golang.org/grpc"
)

var configFile = flag.String("f", "services/seckill/rpc/etc/flashsale.yaml", "config file")

func main() {
	flag.Parse()

	var c config.Config
	conf.MustLoad(*configFile, &c)

	c.Etcd.Hosts = envx.CSV("ETCD_HOSTS", c.Etcd.Hosts)
	c.DatabaseDSN = envx.String("MYSQL_DSN", c.DatabaseDSN)
	c.CacheRedis.Addr = envx.String("REDIS_ADDR", c.CacheRedis.Addr)
	c.CacheRedis.Password = envx.String("REDIS_PASSWORD", c.CacheRedis.Password)
	c.RabbitMQ.URL = envx.String("RABBITMQ_URL", c.RabbitMQ.URL)
	c.Kafka.Brokers = envx.CSV("KAFKA_BROKERS", c.Kafka.Brokers)
	c.Kafka.Topic = envx.String("KAFKA_TOPIC", c.Kafka.Topic)
	c.FaultInjection.Enabled = envx.Bool("FAULT_INJECTION_ENABLED", c.FaultInjection.Enabled)
	c.FaultInjection.Prefix = envx.String("FAULT_INJECTION_PREFIX", c.FaultInjection.Prefix)

	serviceContext := svc.NewServiceContext(c)
	defer func() {
		_ = serviceContext.Close()
	}()

	workerCtx, cancelWorkers := context.WithCancel(context.Background())
	defer cancelWorkers()

	go logic.DispatchOrderCommands(workerCtx, serviceContext)

	go logic.DispatchDomainEvents(workerCtx, serviceContext)

	go logic.ReconcileAdmissionStocks(workerCtx, serviceContext)

	rabbitConfig := messaging.RabbitConfig{
		URL:        c.RabbitMQ.URL,
		Exchange:   c.RabbitMQ.Exchange,
		Queue:      c.RabbitMQ.Queue,
		RoutingKey: c.RabbitMQ.RoutingKey,
	}

	if err := messaging.ConsumeOrders(workerCtx, rabbitConfig, "flashsale-order-worker", func(ctx context.Context, command messaging.OrderCommand) error {
		return logic.ProcessOrder(ctx, serviceContext, command)
	}); err != nil {
		panic(err)
	}

	if err := messaging.ConsumeDeadOrders(workerCtx, rabbitConfig, "flashsale-dead-order-worker", func(ctx context.Context, command messaging.OrderCommand) error {
		return logic.ProcessDeadOrder(ctx, serviceContext, command)
	}); err != nil {
		panic(err)
	}

	serverInstance := zrpc.MustNewServer(c.RpcServerConf, func(grpcServer *grpc.Server) {
		seckillpb.RegisterSeckillServiceServer(grpcServer, server.NewSeckillServer(serviceContext))
	})
	defer serverInstance.Stop()

	logx.Infof("flashsale.rpc listening at %s", c.ListenOn)

	serverInstance.Start()
}
