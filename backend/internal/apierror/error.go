package apierror

import (
	"encoding/json"
	"net/http"
)

type Error struct {
	Code string `json:"code"`
	Message string `json:"message"`
	RequestID string `json:"requestId"`
	Details map[string]any `json:"details,omitempty"`
	HTTPStatus int `json:"-"`
}

func Write(w http.ResponseWriter, value Error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(value.HTTPStatus)
	_ = json.NewEncoder(w).Encode(struct { Error Error `json:"error"` }{Error: value})
}
