package handler

import (
	"flashsale/api/internal/auth"
	"flashsale/api/internal/svc"
	userpb "flashsale/services/user/rpc/pb"
	"net/http"
)

type adminLoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userLoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type sendEmailRequest struct {
	Email string `json:"email"`
}

type registerRequest struct {
	Email                string `json:"email"`
	Code                 string `json:"code"`
	Password             string `json:"password"`
	PasswordConfirmation string `json:"password_confirmation"`
}

func AdminLogin(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req adminLoginRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.User.AdminLogin(r.Context(), &userpb.AdminLoginRequest{Username: req.Username, Password: req.Password})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "user-rpc call failed"})
			return
		}
		if resp.Code != http.StatusOK {
			writeJSON(w, statusFromCode(resp.Code), map[string]any{"code": resp.Code, "msg": resp.Msg})
			return
		}
		token, err := auth.Issue(resp.UserName, s.Config.Auth.AdminSecret, s.Config.Auth.ExpireSeconds)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, response{Code: http.StatusInternalServerError, Msg: "管理员 token 生成失败"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": http.StatusOK, "msg": resp.Msg, "username": resp.UserName, "token": token})
	}
}

func UserLogin(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req userLoginRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.User.Login(r.Context(), &userpb.LoginRequest{Email: req.Email, Password: req.Password})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "user-rpc call failed"})
			return
		}
		if resp.Code != http.StatusOK {
			writeJSON(w, statusFromCode(resp.Code), map[string]any{"code": resp.Code, "msg": resp.Msg})
			return
		}
		token, err := auth.Issue(resp.UserName, s.Config.Auth.UserSecret, s.Config.Auth.ExpireSeconds)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, response{Code: http.StatusInternalServerError, Msg: "用户 token 生成失败"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"code": http.StatusOK, "msg": resp.Msg, "email": resp.UserName, "token": token})
	}
}

func AdminUserList(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requireAdmin(w, r, s); !ok {
			return
		}
		query := r.URL.Query()
		resp, err := s.User.FrontUserList(r.Context(), &userpb.FrontUserListRequest{
			CurrentPage: parseInt32(query.Get("page"), 1), PageSize: parseInt32(query.Get("page_size"), 10),
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "user-rpc call failed"})
			return
		}
		users := make([]map[string]any, 0, len(resp.FrontUsers))
		for _, item := range resp.FrontUsers {
			users = append(users, map[string]any{
				"email": item.Email, "description": item.Desc, "status": item.Status, "created_at": item.CreateTime,
			})
		}
		writeJSON(w, statusFromCode(resp.Code), map[string]any{
			"code": resp.Code, "msg": resp.Msg, "users": users,
			"total": resp.Total, "page": resp.Current, "page_size": resp.PageSize,
		})
	}
}

func SendEmail(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req sendEmailRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.User.SendEmail(r.Context(), &userpb.SendEmailRequest{Email: req.Email})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "user-rpc call failed"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}

func Register(s *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req registerRequest
		if err := decodeJSON(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, response{Code: http.StatusBadRequest, Msg: "JSON 参数错误"})
			return
		}
		resp, err := s.User.Register(r.Context(), &userpb.RegisterRequest{
			Email: req.Email, Code: req.Code, Password: req.Password, Repassword: req.PasswordConfirmation,
		})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, response{Code: http.StatusServiceUnavailable, Msg: "user-rpc call failed"})
			return
		}
		writeJSON(w, statusFromCode(resp.Code), resp)
	}
}
