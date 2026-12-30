package bench

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

type Service struct {
	store        *Store
	runCase      CaseRunner
	runRetrieval RetrievalRunner
}

type RetrievalRunner func(ctx context.Context, kbID string, c EvalCase) (CaseRunOutput, error)

func NewService(store *Store, runCase CaseRunner, runRetrieval RetrievalRunner) *Service {
	return &Service{store: store, runCase: runCase, runRetrieval: runRetrieval}
}

func (s *Service) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/eval/datasets", s.handleListDatasets)
	mux.HandleFunc("POST /api/eval/datasets", s.handleUpsertDataset)
	mux.HandleFunc("GET /api/eval/runs", s.handleListRuns)
	mux.HandleFunc("POST /api/eval/runs", s.handleCreateRun)
	mux.HandleFunc("GET /api/eval/runs/{run_id}", s.handleGetRun)
}

func (s *Service) handleListDatasets(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListDatasets(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取评测题库失败")
		return
	}
	writeData(w, http.StatusOK, map[string]any{"datasets": list})
}

func (s *Service) handleUpsertDataset(w http.ResponseWriter, r *http.Request) {
	var d Dataset
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		writeErr(w, http.StatusBadRequest, "题库 JSON 格式错误")
		return
	}
	if strings.TrimSpace(d.Name) == "" {
		writeErr(w, http.StatusBadRequest, "题库名称不能为空")
		return
	}
	if len(d.Cases) == 0 {
		writeErr(w, http.StatusBadRequest, "题库至少需要一道题")
		return
	}
	if err := s.store.UpsertDataset(r.Context(), &d); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存评测题库失败")
		return
	}
	writeData(w, http.StatusOK, d)
}

func (s *Service) handleListRuns(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		var n int
		if _, err := fmt.Sscanf(raw, "%d", &n); err != nil || n < 1 || n > 50 {
			writeErr(w, http.StatusBadRequest, "limit 必须是 1~50 的整数")
			return
		}
		limit = n
	}
	runs, err := s.store.ListRuns(r.Context(), strings.TrimSpace(r.URL.Query().Get("dataset_id")), limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取评测运行记录失败")
		return
	}
	writeData(w, http.StatusOK, map[string]any{"runs": runs})
}

type createRunRequest struct {
	DatasetID  string `json:"dataset_id"`
	ModelID    string `json:"model_id"`
	ModelLabel string `json:"model_label"`
	Level      string `json:"level"`
}

func (s *Service) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req createRunRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "请求参数格式错误")
		return
	}
	req.DatasetID = strings.TrimSpace(req.DatasetID)
	if req.DatasetID == "" {
		writeErr(w, http.StatusBadRequest, "请选择评测题库")
		return
	}
	ds, err := s.store.GetDataset(r.Context(), req.DatasetID)
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "评测题库不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取评测题库失败")
		return
	}
	if s.runCase == nil {
		writeErr(w, http.StatusServiceUnavailable, "评测执行器未配置")
		return
	}
	run := &Run{
		ID: uuid.NewString(), DatasetID: ds.ID, DatasetName: ds.Name, KBID: ds.KBID,
		ModelID: strings.TrimSpace(req.ModelID), ModelLabel: strings.TrimSpace(req.ModelLabel),
		Status: "completed", Items: make([]RunItem, 0, len(ds.Cases)), CreatedAt: time.Now().UTC(),
	}
	level := strings.TrimSpace(req.Level)
	if level == "" {
		level = "full"
	}
	if level != "full" && level != "fts_only" {
		writeErr(w, http.StatusBadRequest, "不支持的评测层级")
		return
	}
	for i, c := range ds.Cases {
		if c.ID == "" {
			c.ID = fmt.Sprintf("%s_c%d", ds.ID, i+1)
		}
		if c.Code == "" {
			c.Code = fmt.Sprintf("#%02d", i+1)
		}
		if c.ExpectedBehavior == "" {
			c.ExpectedBehavior = "answer"
		}
		if r.Context().Err() != nil {
			run.Status = "canceled"
			run.Error = "请求被取消"
			break
		}
		var out CaseRunOutput
		var runErr error
		if level == "fts_only" {
			if s.runRetrieval == nil {
				writeErr(w, http.StatusServiceUnavailable, "检索评测执行器未配置")
				return
			}
			out, runErr = s.runRetrieval(r.Context(), ds.KBID, c)
		} else {
			out, runErr = s.runCase(r.Context(), ds.KBID, run.ModelID, c)
		}
		if runErr != nil {
			out.Answer = ""
			out.ModelLabel = run.ModelLabel
			item := EvaluateCase(c, out)
			item.Issues = append(item.Issues, "Run error: "+runErr.Error())
			run.Items = append(run.Items, item)
			continue
		}
		if out.ModelLabel == "" {
			out.ModelLabel = run.ModelLabel
		}
		if run.ModelLabel == "" {
			run.ModelLabel = out.ModelLabel
		}
		run.Items = append(run.Items, EvaluateCase(c, out))
	}
	run.Metrics = ComputeMetrics(run.Items)
	saveCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.store.InsertRun(saveCtx, run); err != nil {
		writeErr(w, http.StatusInternalServerError, "保存评测结果失败")
		return
	}
	writeData(w, http.StatusCreated, run)
}

func (s *Service) handleGetRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.store.GetRun(r.Context(), strings.TrimSpace(r.PathValue("run_id")))
	if errors.Is(err, sql.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "评测运行不存在")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "读取评测运行失败")
		return
	}
	writeData(w, http.StatusOK, run)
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
