package memstore

import (
	"context"
	"sort"
	"sync"

	"github.com/marcuspeh/trade_recorder/backend/app/core"
	ledgerstore "github.com/marcuspeh/trade_recorder/backend/internal/store"
)

// LedgerBook is an in-memory LedgerBookStore with the same transactional
// semantics as the SQL implementation: a mutex serializes transactions and
// reads, and a deep copy of the state is restored on any error or panic.
type LedgerBook struct {
	mu        sync.Mutex
	orders    map[string]core.Order
	fills     map[string]core.Fill
	positions map[string]map[string]core.Position // account_id -> symbol -> position
	snapshots map[string]core.AccountSnapshot     // id -> snapshot

	// AfterOp, when non-nil, is called after the named operation inside a
	// transaction; returning a non-nil error rolls the transaction back.
	AfterOp func(op string) error
}

// NewLedgerBook returns an empty in-memory ledger book store.
func NewLedgerBook() *LedgerBook {
	return &LedgerBook{
		orders:    make(map[string]core.Order),
		fills:     make(map[string]core.Fill),
		positions: make(map[string]map[string]core.Position),
		snapshots: make(map[string]core.AccountSnapshot),
	}
}

var _ ledgerstore.LedgerBookStore = (*LedgerBook)(nil)

type ledgerBookState struct {
	orders    map[string]core.Order
	fills     map[string]core.Fill
	positions map[string]map[string]core.Position
	snapshots map[string]core.AccountSnapshot
}

func (s *LedgerBook) snapshotState() ledgerBookState {
	st := ledgerBookState{
		orders:    make(map[string]core.Order, len(s.orders)),
		fills:     make(map[string]core.Fill, len(s.fills)),
		positions: make(map[string]map[string]core.Position, len(s.positions)),
		snapshots: make(map[string]core.AccountSnapshot, len(s.snapshots)),
	}
	for k, v := range s.orders {
		st.orders[k] = cloneLedgerOrder(v)
	}
	for k, v := range s.fills {
		st.fills[k] = v
	}
	for account, bySymbol := range s.positions {
		cp := make(map[string]core.Position, len(bySymbol))
		for sym, p := range bySymbol {
			cp[sym] = cloneLedgerPosition(p)
		}
		st.positions[account] = cp
	}
	for k, v := range s.snapshots {
		st.snapshots[k] = v
	}
	return st
}

func (s *LedgerBook) restoreState(st ledgerBookState) {
	s.orders = st.orders
	s.fills = st.fills
	s.positions = st.positions
	s.snapshots = st.snapshots
}

func (s *LedgerBook) after(op string) error {
	if s.AfterOp != nil {
		return s.AfterOp(op)
	}
	return nil
}

func (s *LedgerBook) WithTx(ctx context.Context, fn func(tx ledgerstore.LedgerBookTx) error) (err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	backup := s.snapshotState()
	defer func() {
		if p := recover(); p != nil {
			s.restoreState(backup)
			panic(p)
		}
		if err != nil {
			s.restoreState(backup)
		}
	}()
	err = fn(&ledgerBookTx{store: s})
	return err
}

func (s *LedgerBook) ListAccounts(ctx context.Context) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	set := make(map[string]struct{})
	for _, o := range s.orders {
		set[o.AccountID] = struct{}{}
	}
	for _, f := range s.fills {
		set[f.AccountID] = struct{}{}
	}
	for account := range s.positions {
		set[account] = struct{}{}
	}
	for _, snap := range s.snapshots {
		set[snap.AccountID] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for account := range set {
		out = append(out, account)
	}
	sort.Strings(out)
	return out, nil
}

func (s *LedgerBook) LatestSnapshots(ctx context.Context) (map[string]core.AccountSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]core.AccountSnapshot)
	for _, snap := range s.snapshots {
		cur, ok := out[snap.AccountID]
		if !ok || snap.CapturedAt.After(cur.CapturedAt) ||
			(snap.CapturedAt.Equal(cur.CapturedAt) && snap.ID > cur.ID) {
			out[snap.AccountID] = snap
		}
	}
	return out, nil
}

func (s *LedgerBook) OpenOrderCounts(ctx context.Context) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int)
	for _, o := range s.orders {
		if o.Status.Open() {
			out[o.AccountID]++
		}
	}
	return out, nil
}

func (s *LedgerBook) PositionCounts(ctx context.Context) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]int, len(s.positions))
	for account, bySymbol := range s.positions {
		out[account] = len(bySymbol)
	}
	return out, nil
}

func (s *LedgerBook) ListOrdersByAccount(ctx context.Context, accountID string) ([]core.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.Order, 0)
	for _, o := range s.orders {
		if o.AccountID == accountID {
			out = append(out, cloneLedgerOrder(o))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ClientOrderID < out[j].ClientOrderID
	})
	return out, nil
}

func (s *LedgerBook) ListFillsByAccount(ctx context.Context, accountID string) ([]core.Fill, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.Fill, 0)
	for _, f := range s.fills {
		if f.AccountID == accountID {
			out = append(out, f)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].FilledAt.Equal(out[j].FilledAt) {
			return out[i].FilledAt.Before(out[j].FilledAt)
		}
		return out[i].ExecID < out[j].ExecID
	})
	return out, nil
}

func (s *LedgerBook) ListPositionsByAccount(ctx context.Context, accountID string) ([]core.Position, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.Position, 0)
	for _, p := range s.positions[accountID] {
		out = append(out, cloneLedgerPosition(p))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Symbol < out[j].Symbol })
	return out, nil
}

func (s *LedgerBook) ListSnapshotsByAccount(ctx context.Context, accountID string) ([]core.AccountSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.AccountSnapshot, 0)
	for _, snap := range s.snapshots {
		if snap.AccountID == accountID {
			out = append(out, snap)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CapturedAt.Equal(out[j].CapturedAt) {
			return out[i].CapturedAt.Before(out[j].CapturedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

type ledgerBookTx struct {
	store *LedgerBook
}

func (t *ledgerBookTx) GetOrderForUpdate(ctx context.Context, clientOrderID string) (*core.Order, error) {
	o, ok := t.store.orders[clientOrderID]
	if !ok {
		return nil, ledgerstore.ErrNotFound
	}
	cp := cloneLedgerOrder(o)
	return &cp, nil
}

func (t *ledgerBookTx) InsertOrder(ctx context.Context, o core.Order) error {
	if _, exists := t.store.orders[o.ClientOrderID]; exists {
		return ledgerstore.ErrDuplicate
	}
	t.store.orders[o.ClientOrderID] = cloneLedgerOrder(o)
	return t.store.after("insert_order")
}

func (t *ledgerBookTx) UpdateOrder(ctx context.Context, o core.Order) error {
	if _, exists := t.store.orders[o.ClientOrderID]; !exists {
		return ledgerstore.ErrNotFound
	}
	t.store.orders[o.ClientOrderID] = cloneLedgerOrder(o)
	return t.store.after("update_order")
}

func (t *ledgerBookTx) GetFill(ctx context.Context, execID string) (*core.Fill, error) {
	f, ok := t.store.fills[execID]
	if !ok {
		return nil, ledgerstore.ErrNotFound
	}
	cp := f
	return &cp, nil
}

func (t *ledgerBookTx) InsertFill(ctx context.Context, f core.Fill) error {
	if _, exists := t.store.fills[f.ExecID]; exists {
		return ledgerstore.ErrDuplicate
	}
	t.store.fills[f.ExecID] = f
	return t.store.after("insert_fill")
}

func (t *ledgerBookTx) DeletePositionsByAccount(ctx context.Context, accountID string) (int64, error) {
	n := int64(len(t.store.positions[accountID]))
	delete(t.store.positions, accountID)
	if err := t.store.after("delete_positions"); err != nil {
		return 0, err
	}
	return n, nil
}

func (t *ledgerBookTx) UpsertPosition(ctx context.Context, p core.Position) error {
	bySymbol := t.store.positions[p.AccountID]
	if bySymbol == nil {
		bySymbol = make(map[string]core.Position)
		t.store.positions[p.AccountID] = bySymbol
	}
	bySymbol[p.Symbol] = cloneLedgerPosition(p)
	return t.store.after("upsert_position")
}

func (t *ledgerBookTx) InsertSnapshot(ctx context.Context, snap core.AccountSnapshot) error {
	if _, exists := t.store.snapshots[snap.ID]; exists {
		return ledgerstore.ErrDuplicate
	}
	t.store.snapshots[snap.ID] = snap
	return t.store.after("insert_snapshot")
}

func cloneLedgerOrder(o core.Order) core.Order {
	if o.IBOrderID != nil {
		v := *o.IBOrderID
		o.IBOrderID = &v
	}
	if o.LimitPrice != nil {
		v := *o.LimitPrice
		o.LimitPrice = &v
	}
	if o.ErrorMsg != nil {
		v := *o.ErrorMsg
		o.ErrorMsg = &v
	}
	return o
}

func cloneLedgerPosition(p core.Position) core.Position {
	if p.MarketPrice != nil {
		v := *p.MarketPrice
		p.MarketPrice = &v
	}
	return p
}
