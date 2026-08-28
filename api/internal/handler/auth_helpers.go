package handler

import (
	"flashsale/api/internal/auth"
	"flashsale/api/internal/svc"
	"net/http"
)

func requireAdmin(w http.ResponseWriter, r *http.Request, s *svc.ServiceContext) (string, bool) {
	subject, err := auth.User(r, s.Config.Auth.AdminSecret)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, response{Code: http.StatusUnauthorized, Msg: "管理员 token 无效或已过期"})
		return "", false
	}
	return subject, true
}

func requireUser(w http.ResponseWriter, r *http.Request, s *svc.ServiceContext) (string, bool) {
	subject, err := auth.User(r, s.Config.Auth.UserSecret)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, response{Code: http.StatusUnauthorized, Msg: "用户 token 无效或已过期"})
		return "", false
	}
	return subject, true
}
