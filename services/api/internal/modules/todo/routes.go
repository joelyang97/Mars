package todo

import "net/http"

func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/todo/tags", requireUser(http.HandlerFunc(h.ListTags)))
	mux.Handle("POST /api/todo/tags", requireUser(http.HandlerFunc(h.CreateTag)))
	mux.Handle("PATCH /api/todo/tags/{id}", requireUser(http.HandlerFunc(h.UpdateTag)))
	mux.Handle("DELETE /api/todo/tags/{id}", requireUser(http.HandlerFunc(h.DeleteTag)))

	mux.Handle("GET /api/todo/board", requireUser(http.HandlerFunc(h.Board)))
	mux.Handle("GET /api/todo/occurrences", requireUser(http.HandlerFunc(h.Occurrences)))
	mux.Handle("GET /api/todo/recurring", requireUser(http.HandlerFunc(h.ListRecurring)))
	mux.Handle("GET /api/todo/history", requireUser(http.HandlerFunc(h.ListHistory)))
	mux.Handle("POST /api/todo/recurrence/preview", requireUser(http.HandlerFunc(h.PreviewRecurrence)))

	mux.Handle("POST /api/todo/items", requireUser(http.HandlerFunc(h.CreateItem)))
	mux.Handle("PATCH /api/todo/items/{id}", requireUser(http.HandlerFunc(h.UpdateItem)))
	mux.Handle("DELETE /api/todo/items/{id}", requireUser(http.HandlerFunc(h.DeleteItem)))

	mux.Handle("POST /api/todo/items/{id}/complete", requireUser(http.HandlerFunc(h.CompleteOnce)))
	mux.Handle("POST /api/todo/items/{id}/uncomplete", requireUser(http.HandlerFunc(h.UncompleteOnce)))

	mux.Handle("POST /api/todo/items/{id}/occurrences/{scheduledDate}/complete", requireUser(http.HandlerFunc(h.CompleteOccurrence)))
	mux.Handle("POST /api/todo/items/{id}/occurrences/{scheduledDate}/uncomplete", requireUser(http.HandlerFunc(h.UncompleteOccurrence)))
	mux.Handle("POST /api/todo/items/{id}/occurrences/{scheduledDate}/skip", requireUser(http.HandlerFunc(h.SkipOccurrence)))
	mux.Handle("POST /api/todo/items/{id}/occurrences/{scheduledDate}/reschedule", requireUser(http.HandlerFunc(h.RescheduleOccurrence)))

	mux.Handle("POST /api/todo/overdue/skip-all", requireUser(http.HandlerFunc(h.SkipAllOverdue)))
}
