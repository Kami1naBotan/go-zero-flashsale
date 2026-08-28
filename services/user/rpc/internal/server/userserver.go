package server

import (
	"context"
	"flashsale/services/user/rpc/internal/logic"
	"flashsale/services/user/rpc/internal/svc"
	userpb "flashsale/services/user/rpc/pb"
)

type UserServer struct {
	userpb.UnimplementedUserServer
	Svc *svc.ServiceContext
}

func NewUserServer(s *svc.ServiceContext) *UserServer {
	return &UserServer{Svc: s}
}

func (s *UserServer) AdminLogin(ctx context.Context, in *userpb.AdminLoginRequest) (*userpb.AdminLoginResponse, error) {
	return logic.AdminLogin(ctx, s.Svc, in)
}

func (s *UserServer) FrontUserList(ctx context.Context, in *userpb.FrontUserListRequest) (*userpb.FrontUserListResponse, error) {
	return logic.FrontUserList(ctx, s.Svc, in)
}

func (s *UserServer) SendEmail(ctx context.Context, in *userpb.SendEmailRequest) (*userpb.CommonResponse, error) {
	return logic.SendEmail(ctx, s.Svc, in)
}

func (s *UserServer) Register(ctx context.Context, in *userpb.RegisterRequest) (*userpb.CommonResponse, error) {
	return logic.Register(ctx, s.Svc, in)
}

func (s *UserServer) Login(ctx context.Context, in *userpb.LoginRequest) (*userpb.LoginResponse, error) {
	return logic.Login(ctx, s.Svc, in)
}
