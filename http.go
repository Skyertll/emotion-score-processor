package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HTTPAPI is only an adapter; it never calls Process or ProcessTask.
type HTTPAPI struct{ Manager *TaskManager }

func (a *HTTPAPI) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/tasks", a.tasks)
	mux.HandleFunc("/tasks/", a.taskByID)
	return mux
}

type apiError struct {
	Error string `json:"error"`
}
type taskView struct {
	ID     int            `json:"id"`
	Status TaskStatus     `json:"status"`
	Result *EmotionResult `json:"result,omitempty"`
	Error  string         `json:"error,omitempty"`
}

func view(t Task) taskView {
	return taskView{ID: t.ID, Status: t.Status, Result: t.Result, Error: t.Error}
}
func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func apiFail(w http.ResponseWriter, code int, msg string) { respond(w, code, apiError{Error: msg}) }

func (a *HTTPAPI) tasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		apiFail(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var scores EmotionScores
	if err := dec.Decode(&scores); err != nil {
		if strings.Contains(err.Error(), "http: request body too large") {
			apiFail(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		apiFail(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		apiFail(w, http.StatusBadRequest, "JSON body must contain exactly one object")
		return
	}
	task, err := a.Manager.CreateAndSubmitAccepted(r.Context(), scores)
	if err != nil {
		switch {
		case errors.Is(err, ErrInvalidScore), errors.Is(err, ErrInvalidScoreSum):
			apiFail(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, ErrQueueFull):
			apiFail(w, http.StatusServiceUnavailable, "task queue is full")
		case errors.Is(err, ErrPoolStopped), errors.Is(err, ErrPoolNotStarted):
			apiFail(w, http.StatusServiceUnavailable, err.Error())
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			apiFail(w, http.StatusRequestTimeout, err.Error())
		default:
			apiFail(w, http.StatusInternalServerError, "internal error")
		}
		return
	}
	w.Header().Set("Location", fmt.Sprintf("/tasks/%d", task.ID))
	respond(w, http.StatusAccepted, view(task))
}
func (a *HTTPAPI) taskByID(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", "GET")
		apiFail(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	raw := strings.TrimPrefix(r.URL.Path, "/tasks/")
	if raw == "" || strings.Contains(raw, "/") {
		apiFail(w, http.StatusBadRequest, "invalid task id")
		return
	}
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		apiFail(w, http.StatusBadRequest, "invalid task id")
		return
	}
	if q, present := r.URL.Query()["wait_ms"]; present {
		if len(q) != 1 {
			apiFail(w, http.StatusBadRequest, "wait_ms must be one number")
			return
		}
		millis, err := strconv.Atoi(q[0])
		if err != nil || millis < 1 || millis > 30000 {
			apiFail(w, http.StatusBadRequest, "wait_ms must be 1..30000")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Duration(millis)*time.Millisecond)
		defer cancel()
		task, err := a.Manager.WaitTask(ctx, id)
		if err != nil {
			switch {
			case errors.Is(err, ErrTaskNotFound):
				apiFail(w, http.StatusNotFound, err.Error())
			case errors.Is(err, context.DeadlineExceeded):
				apiFail(w, http.StatusGatewayTimeout, "wait for task timed out")
			case errors.Is(err, context.Canceled):
				apiFail(w, http.StatusRequestTimeout, "request canceled")
			default:
				apiFail(w, http.StatusInternalServerError, "internal error")
			}
			return
		}
		respond(w, http.StatusOK, view(task))
		return
	}
	task, err := a.Manager.GetTask(id)
	if err != nil {
		apiFail(w, http.StatusNotFound, err.Error())
		return
	}
	respond(w, http.StatusOK, view(task))
}
