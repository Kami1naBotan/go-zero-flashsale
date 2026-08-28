package logic

import (
	"context"
	crand "crypto/rand"
	"errors"
	"flashsale/services/user/rpc/internal/model"
	"flashsale/services/user/rpc/internal/svc"
	userpb "flashsale/services/user/rpc/pb"
	"fmt"
	"math/big"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/zeromicro/go-zero/core/logx"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

const (
	verificationTTl      = 5 * time.Minute
	verificationRateTTL  = 60 * time.Second
	maxVerificationTries = 5
)

func normalizePage(page, size int32) (int32, int32) {
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 10
	}
	return page, size
}

func hashPassword(password string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(b), err
}

func verifyPassword(stored, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(stored), []byte(plain)) == nil
}

func normalizeEmail(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

func validEmail(value string) bool {
	addr, err := mail.ParseAddress(value)
	return err == nil && strings.EqualFold(addr.Address, value) && strings.Contains(value, "@")
}

func randomVerificationCode() (string, error) {
	n, err := crand.Int(crand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

func AdminLogin(ctx context.Context, s *svc.ServiceContext, in *userpb.AdminLoginRequest) (*userpb.AdminLoginResponse, error) {
	name := strings.TrimSpace(in.Username)
	if name == "" || in.Password == "" {
		return &userpb.AdminLoginResponse{
			Code: http.StatusBadRequest,
			Msg:  "用户名和密码不能为空",
		}, nil
	}

	var row model.AdminUser
	err := s.DB.WithContext(ctx).Where("username = ?", name).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &userpb.AdminLoginResponse{
			Code: http.StatusUnauthorized,
			Msg:  "用户名或密码错误",
		}, nil
	}
	if err != nil {
		return &userpb.AdminLoginResponse{
			Code: http.StatusInternalServerError,
			Msg:  "查询管理员失败",
		}, err
	}
	if row.Status != 1 {
		return &userpb.AdminLoginResponse{
			Code: http.StatusForbidden,
			Msg:  "账号已停用",
		}, nil
	}

	ok := verifyPassword(row.PasswordHash, in.Password)
	if !ok {
		return &userpb.AdminLoginResponse{
			Code: http.StatusUnauthorized,
			Msg:  "用户名或密码错误",
		}, nil
	}

	return &userpb.AdminLoginResponse{
		Code:     http.StatusOK,
		Msg:      "登录成功",
		UserName: row.Username,
	}, nil
}

func FrontUserList(ctx context.Context, s *svc.ServiceContext, in *userpb.FrontUserListRequest) (*userpb.FrontUserListResponse, error) {
	page, size := normalizePage(in.CurrentPage, in.PageSize)

	var total int64
	if err := s.DB.WithContext(ctx).Model(&model.User{}).Count(&total).Error; err != nil {
		return nil, err
	}

	var rows []model.User
	offset := int((page - 1) * size)
	limit := int(size)
	if err := s.DB.WithContext(ctx).Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, err
	}

	resp := &userpb.FrontUserListResponse{
		Code:     http.StatusOK,
		Msg:      "查询成功",
		Total:    int32(total),
		Current:  page,
		PageSize: size,
	}

	for _, row := range rows {
		resp.FrontUsers = append(resp.FrontUsers, &userpb.FrontUser{
			Email:      row.Email,
			Desc:       row.Description,
			Status:     strconv.Itoa(row.Status),
			CreateTime: row.CreatedAt.Format("2006-01-02 15:04:05"),
		})
	}

	return resp, nil
}

func SendEmail(ctx context.Context, s *svc.ServiceContext, in *userpb.SendEmailRequest) (*userpb.CommonResponse, error) {
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "邮箱格式不正确",
		}, nil
	}

	var count int64
	if err := s.DB.WithContext(ctx).Model(&model.User{}).Where("email = ?", email).Count(&count).Error; err != nil {
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "查询用户失败",
		}, err
	}
	if count > 0 {
		return &userpb.CommonResponse{
			Code: http.StatusConflict,
			Msg:  "邮箱已存在，请直接登录",
		}, nil
	}

	rateKey := "flashsale:verify-rate:" + email
	allowed, err := s.Redis.SetNX(ctx, rateKey, "1", verificationRateTTL).Result()
	if err != nil {
		return &userpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "验证码服务器暂不可用",
		}, err
	}
	if !allowed {
		return &userpb.CommonResponse{
			Code: http.StatusTooManyRequests,
			Msg:  "验证码发送过于频繁，请稍后再试",
		}, nil
	}

	code, err := randomVerificationCode()
	if err != nil {
		_ = s.Redis.Del(ctx, rateKey).Err()
		return &userpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "验证码生成失败",
		}, err
	}

	verifyKey := "flashsale:verify:" + email
	if err := s.Redis.Set(ctx, verifyKey, code, verificationTTl).Err(); err != nil {
		_ = s.Redis.Del(ctx, rateKey).Err()
		return &userpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "验证码缓存失败",
		}, err
	}
	_ = s.Redis.Del(ctx, "flashsale:verify-attempts:"+email).Err()

	cfg := s.Config.Mail
	mode := strings.ToLower(strings.TrimSpace(cfg.Mode))
	if mode == "" {
		mode = "log"
	}

	if mode == "log" {
		logx.Infof("development verification code email=%s code=%s expires=%s", email, code, verificationTTl)
		msg := "验证码已生成，请查看 user-rpc 日志"
		if cfg.ExposeCode {
			msg = "开发者模式验证码：" + code
		}
		return &userpb.CommonResponse{
			Code: http.StatusOK,
			Msg:  msg,
		}, nil
	}

	if mode != "smtp" {
		_ = s.Redis.Del(ctx, verifyKey, rateKey).Err()
		return &userpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "邮件发送模式配置错误",
		}, errors.New("unsupported mail mode: " + mode)
	}

	if cfg.Host == "" || cfg.Port <= 0 || cfg.Username == "" || cfg.Password == "" || cfg.From == "" {
		_ = s.Redis.Del(ctx, verifyKey, rateKey).Err()
		return &userpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "SMTP 尚未配置",
		}, errors.New("smtp configuration incomplete")
	}

	auth := smtp.PlainAuth("", cfg.Username, cfg.Password, cfg.Host)
	subject := cfg.Subject
	if subject == "" {
		subject = "FlashSale email verification"
	}
	body := "From: " + cfg.From + "\r\n" +
		"To:" + email + "\r\n" +
		"Subject: " + subject + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=\"utf-8\"\r\n" +
		"您的验证码是：" + code + "，5分钟内有效。"

	if err = smtp.SendMail(fmt.Sprintf("%s:%d", cfg.Host, cfg.Port), auth, cfg.From, []string{email}, []byte(body)); err != nil {
		_ = s.Redis.Del(ctx, verifyKey, rateKey).Err()
		return &userpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "验证码发送失败",
		}, err
	}

	return &userpb.CommonResponse{
		Code: http.StatusOK,
		Msg:  "发送成功",
	}, nil
}

func Register(ctx context.Context, s *svc.ServiceContext, in *userpb.RegisterRequest) (*userpb.CommonResponse, error) {
	email := normalizeEmail(in.Email)
	if !validEmail(email) {
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "邮箱格式不正确",
		}, nil
	}
	if len(in.Password) < 8 || len(in.Password) > 72 {
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "密码长度必须为8-72位",
		}, nil
	}
	if in.Password != in.Repassword {
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "两次密码不一致",
		}, nil
	}

	verifyKey := "flashsale:verify:" + email
	attemptKey := "flashsale:verify-attempts:" + email
	stored, err := s.Redis.Get(ctx, verifyKey).Result()
	if errors.Is(err, redis.Nil) {
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "验证码已过期，请重新获取",
		}, nil
	}
	if err != nil {
		return &userpb.CommonResponse{
			Code: http.StatusServiceUnavailable,
			Msg:  "验证码服务器暂不可用",
		}, err
	}

	if stored != strings.TrimSpace(in.Code) {
		tries, incrErr := s.Redis.Incr(ctx, attemptKey).Result()
		if incrErr == nil && tries == 1 {
			_ = s.Redis.Expire(ctx, attemptKey, verificationTTl).Err()
		}
		if tries >= maxVerificationTries {
			_ = s.Redis.Del(ctx, verifyKey, attemptKey).Err()
			return &userpb.CommonResponse{
				Code: http.StatusTooManyRequests,
				Msg:  "验证码错误次数过多，请重新获取",
			}, nil
		}
		return &userpb.CommonResponse{
			Code: http.StatusBadRequest,
			Msg:  "邮箱验证码不正确",
		}, nil
	}

	hashed, err := hashPassword(in.Password)
	if err != nil {
		return &userpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "密码处理失败",
		}, err
	}

	row := &model.User{
		Email:        email,
		PasswordHash: hashed,
		Description:  "",
		Status:       1,
		CreatedAt:    time.Now(),
	}
	if err := s.DB.WithContext(ctx).Create(row).Error; err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) || strings.Contains(strings.ToLower(err.Error()), "duplicate") {
			return &userpb.CommonResponse{
				Code: http.StatusConflict,
				Msg:  "邮箱已存在，请直接登录",
			}, nil
		}
		return &userpb.CommonResponse{
			Code: http.StatusInternalServerError,
			Msg:  "注册失败",
		}, err
	}

	_ = s.Redis.Del(ctx, verifyKey, attemptKey).Err()
	return &userpb.CommonResponse{
		Code: http.StatusOK,
		Msg:  "注册成功，请登录",
	}, nil
}

func Login(ctx context.Context, s *svc.ServiceContext, in *userpb.LoginRequest) (*userpb.LoginResponse, error) {
	email := normalizeEmail(in.Email)
	if email == "" || in.Password == "" {
		return &userpb.LoginResponse{
			Code: http.StatusBadRequest,
			Msg:  "邮箱和密码不能为空",
		}, nil
	}

	var row model.User
	err := s.DB.WithContext(ctx).Where("email = ?", email).First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &userpb.LoginResponse{
			Code: http.StatusUnauthorized,
			Msg:  "邮箱或密码错误",
		}, nil
	}
	if err != nil {
		return &userpb.LoginResponse{
			Code: http.StatusInternalServerError,
			Msg:  "查询用户失败",
		}, err
	}
	if row.Status != 1 {
		return &userpb.LoginResponse{
			Code: http.StatusForbidden,
			Msg:  "账号已停用",
		}, nil
	}

	ok := verifyPassword(row.PasswordHash, in.Password)
	if !ok {
		return &userpb.LoginResponse{
			Code: http.StatusUnauthorized,
			Msg:  "邮箱或密码错误",
		}, nil
	}

	return &userpb.LoginResponse{
		Code:     http.StatusOK,
		Msg:      "登录成功",
		UserName: row.Email,
	}, nil
}
