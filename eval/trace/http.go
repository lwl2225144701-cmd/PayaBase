package trace

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

// RegisterRoutes mounts the read-only M1 trace API on the main server's mux.
func RegisterRoutes(mux *http.ServeMux, store *Store) {
	mux.HandleFunc("GET /api/traces", listHandler(store))
	mux.HandleFunc("GET /api/traces/{trace_id}", getHandler(store))
}

func listHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		kind := strings.TrimSpace(q.Get("kind"))
		if kind != "" && kind != KindAsk && kind != KindDeliverable {
			writeErr(w, http.StatusBadRequest, "不支持的调用类型")
			return
		}
		limit, ok := queryInt(q.Get("limit"), 50)
		if !ok || limit < 1 || limit > MaxListLimit {
			writeErr(w, http.StatusBadRequest, "limit 必须是 1~200 的整数")
			return
		}
		offset, ok := queryInt(q.Get("offset"), 0)
		if !ok || offset < 0 {
			writeErr(w, http.StatusBadRequest, "offset 必须是非负整数")
			return
		}
		spans, total, err := store.List(r.Context(), ListParams{
			Kind:           kind,
			KBID:           q.Get("kb_id"),
			ConversationID: q.Get("conversation_id"),
			Limit:          limit,
			Offset:         offset,
		})
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "读取调用记录失败")
			return
		}
		writeData(w, http.StatusOK, map[string]any{
			"traces": spans,
			"total":  total,
			"limit":  limit,
			"offset": offset,
		})
	}
}

func getHandler(store *Store) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSpace(r.PathValue("trace_id"))
		if id == "" {
			writeErr(w, http.StatusBadRequest, "缺少 trace_id")
			return
		}
		t, err := store.Get(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			writeErr(w, http.StatusNotFound, "调用记录不存在")
			return
		}
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "读取调用记录失败")
			return
		}
		writeData(w, http.StatusOK, t)
	}
}

func queryInt(raw string, fallback int) (int, bool) {
	if strings.TrimSpace(raw) == "" {
		return fallback, true
	}
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	return n, err == nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeData(w http.ResponseWriter, status int, data any) {
	writeJSON(w, status, map[string]any{"data": data})
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
