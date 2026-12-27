package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/marcuspeh/trade_recorder/backend/app/middleware"
	"github.com/marcuspeh/trade_recorder/backend/app/services"
)

// Pinger is the health check dependency; *sql.DB satisfies it.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// Deps are the router's dependencies. Service is required; DB may be nil in
// tests (health then responds 503); Logger defaults to slog.Default.
type Deps struct {
	Service *services.LedgerBookService
	DB      Pinger
	Logger  *slog.Logger
}

type handler struct {
	ledgerBook *services.LedgerBookService
	db         Pinger
	logger     *slog.Logger
}

// NewRouter builds the full API handler chain:
//
//	RequestID → RequestLogging → mux
//
// with the ledger routes plus GET /health. It panics if Service is nil.
func NewRouter(deps Deps) http.Handler {
	if deps.Service == nil {
		panic("api: nil LedgerBookService")
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}
	h := &handler{
		ledgerBook: deps.Service,
		db:         deps.DB,
		logger:     logger,
	}
	mux := http.NewServeMux()
	h.register(mux)

	var chain http.Handler = mux
	chain = middleware.RequestLogging(logger)(chain)
	chain = middleware.RequestID(chain)
	return chain
}

func (h *handler) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", h.health)

	mux.HandleFunc("POST /ledger/orders", h.recordOrder)
	mux.HandleFunc("POST /ledger/fills", h.recordFill)
	mux.HandleFunc("POST /ledger/positions/sync", h.syncPositions)
	mux.HandleFunc("POST /ledger/snapshots", h.recordSnapshot)
	mux.HandleFunc("GET /ledger/portfolio/summary", h.portfolioSummary)
	mux.HandleFunc("GET /ledger/accounts/{id}/detail", h.accountDetail)

	// Catch-all so unknown routes return the JSON error envelope.
	mux.HandleFunc("/", h.notFound)
}

// health is the single health endpoint: it pings MySQL and returns 200 when
// ready or 503 with the error envelope when the database is unavailable.
func (h *handler) health(w http.ResponseWriter, r *http.Request) {
	if h.db == nil {
		writeErrorEnvelope(w, http.StatusServiceUnavailable, "not_ready", "database is not configured", nil)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := h.db.PingContext(ctx); err != nil {
		h.logger.WarnContext(r.Context(), "health ping failed",
			"request_id", middleware.RequestIDFromContext(r.Context()), "err", err)
		writeErrorEnvelope(w, http.StatusServiceUnavailable, "not_ready", "database is unavailable", nil)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

func (h *handler) notFound(w http.ResponseWriter, r *http.Request) {
	writeErrorEnvelope(w, http.StatusNotFound, "not_found", "route not found", nil)
}
