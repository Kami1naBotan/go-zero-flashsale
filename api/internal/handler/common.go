package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

type response struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	_ = json.NewEncoder(w).Encode(value)
}

func decodeJSON(r *http.Request, target any) error {
	if r.Body == nil {
		return errors.New("request body is empty")
	}

	decoder := json.NewDecoder(io.LimitReader(r.Body, 1024*1024))
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(target); err != nil {
		return err
	}

	var extra any

	err := decoder.Decode(&extra)

	if !errors.Is(err, io.EOF) {
		if err == nil {
			err = errors.New("request body must contain only one JSON value")
		}
		return err
	}

	return nil
}

func parseInt32(value string, fallback int32) int32 {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}

	n, err := strconv.ParseInt(value, 10, 32)
	if err != nil {
		return fallback
	}
	return int32(n)
}
