package audit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/opendecree/decree/internal/storage/domain"
)

func (s *MemoryStore) InsertAuditWriteLog(_ context.Context, arg InsertAuditWriteLogParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.idCounter++
	id := fmt.Sprintf("00000000-0000-0000-0000-%012d", s.idCounter)

	// Find previous hash for this tenant.
	prevHash := ""
	for i := len(s.writeLogs) - 1; i >= 0; i-- {
		if s.writeLogs[i].TenantID == arg.TenantID {
			prevHash = s.writeLogs[i].EntryHash
			break
		}
	}

	kind := arg.ObjectKind
	if kind == "" {
		kind = "field"
	}
	now := time.Now()
	hash := ComputeEntryHash(ChainInput{
		PreviousHash:  prevHash,
		ID:            id,
		TenantID:      arg.TenantID,
		Actor:         arg.Actor,
		Action:        arg.Action,
		ObjectKind:    kind,
		CreatedAt:     now,
		Epoch:         1,
		FieldPath:     arg.FieldPath,
		OldValue:      arg.OldValue,
		NewValue:      arg.NewValue,
		ConfigVersion: arg.ConfigVersion,
		Metadata:      arg.Metadata,
	})

	s.writeLogs = append(s.writeLogs, domain.AuditWriteLog{
		ID:            id,
		TenantID:      arg.TenantID,
		Actor:         arg.Actor,
		Action:        arg.Action,
		ObjectKind:    kind,
		FieldPath:     arg.FieldPath,
		OldValue:      arg.OldValue,
		NewValue:      arg.NewValue,
		ConfigVersion: arg.ConfigVersion,
		Metadata:      arg.Metadata,
		PreviousHash:  prevHash,
		EntryHash:     hash,
		ChainEpoch:    1,
		CreatedAt:     now,
	})
	return nil
}

func (s *MemoryStore) GetAuditWriteLogOrdered(_ context.Context, tenantID string) ([]domain.AuditWriteLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []domain.AuditWriteLog
	for _, e := range s.writeLogs {
		if e.TenantID == tenantID {
			result = append(result, e)
		}
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result, nil
}

// MemoryStore implements Store using in-memory slices.
// Suitable for testing and single-process deployments.
type MemoryStore struct {
	mu         sync.RWMutex
	writeLogs  []domain.AuditWriteLog
	usageStats []domain.UsageStat
	idCounter  int64

	tenantFields tenantFieldLister // optional, see WithMemoryTenantFields
}

type tenantFieldLister func(ctx context.Context, tenantID string) ([]string, error)

// MemoryOption configures a MemoryStore.
type MemoryOption func(*MemoryStore)

// WithMemoryTenantFields sets fn to list the field paths in a tenant's schema
// version. GetUnusedFields needs it and fails without it, because the audit
// store has no schema data of its own.
func WithMemoryTenantFields(fn func(ctx context.Context, tenantID string) ([]string, error)) MemoryOption {
	return func(s *MemoryStore) { s.tenantFields = fn }
}

// NewMemoryStore creates a new in-memory audit store.
func NewMemoryStore(opts ...MemoryOption) *MemoryStore {
	s := &MemoryStore{}
	for _, o := range opts {
		o(s)
	}
	return s
}

func (s *MemoryStore) nextID() string {
	s.idCounter++
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", s.idCounter)
}

// AddWriteLog inserts a write log entry for testing purposes.
func (s *MemoryStore) AddWriteLog(entry domain.AuditWriteLog) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry.ID == "" {
		entry.ID = s.nextID()
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now()
	}
	s.writeLogs = append(s.writeLogs, entry)
}

func (s *MemoryStore) QueryAuditWriteLog(_ context.Context, arg QueryWriteLogParams) ([]domain.AuditWriteLog, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var filtered []domain.AuditWriteLog
	for _, e := range s.writeLogs {
		if arg.TenantID != "" && e.TenantID != arg.TenantID {
			continue
		}
		if arg.Actor != "" && e.Actor != arg.Actor {
			continue
		}
		if arg.FieldPath != "" && (e.FieldPath == nil || *e.FieldPath != arg.FieldPath) {
			continue
		}
		if arg.StartTime != nil && e.CreatedAt.Before(*arg.StartTime) {
			continue
		}
		if arg.EndTime != nil && e.CreatedAt.After(*arg.EndTime) {
			continue
		}
		filtered = append(filtered, e)
	}

	// Sort by CreatedAt DESC, ID DESC.
	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].ID > filtered[j].ID
		}
		return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
	})

	if arg.Cursor != nil {
		// Keyset: find rows that come after the cursor in (created_at DESC, id DESC) order.
		cur := arg.Cursor
		var after []domain.AuditWriteLog
		for _, e := range filtered {
			if e.CreatedAt.Before(cur.Time) ||
				(e.CreatedAt.Equal(cur.Time) && e.ID < cur.ID) {
				after = append(after, e)
			}
		}
		filtered = after
	} else {
		// Offset-based (backward compat).
		if int(arg.Offset) >= len(filtered) {
			return nil, nil
		}
		filtered = filtered[arg.Offset:]
	}

	if arg.Limit > 0 && int(arg.Limit) < len(filtered) {
		filtered = filtered[:arg.Limit]
	}

	return filtered, nil
}

func (s *MemoryStore) GetFieldUsage(_ context.Context, arg GetFieldUsageParams) ([]domain.UsageStat, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []domain.UsageStat
	for _, st := range s.usageStats {
		if st.TenantID != arg.TenantID {
			continue
		}
		if st.FieldPath != arg.FieldPath {
			continue
		}
		if arg.StartTime != nil && st.PeriodStart.Before(*arg.StartTime) {
			continue
		}
		if arg.EndTime != nil && st.PeriodStart.After(*arg.EndTime) {
			continue
		}
		result = append(result, st)
	}
	return result, nil
}

func (s *MemoryStore) GetTenantUsage(_ context.Context, arg GetTenantUsageParams) ([]domain.TenantUsageRow, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Aggregate by field path.
	type agg struct {
		readCount  int64
		lastReadAt *time.Time
	}
	byField := make(map[string]*agg)

	for _, st := range s.usageStats {
		if st.TenantID != arg.TenantID {
			continue
		}
		if arg.StartTime != nil && st.PeriodStart.Before(*arg.StartTime) {
			continue
		}
		if arg.EndTime != nil && st.PeriodStart.After(*arg.EndTime) {
			continue
		}
		a, ok := byField[st.FieldPath]
		if !ok {
			a = &agg{}
			byField[st.FieldPath] = a
		}
		a.readCount += st.ReadCount
		if st.LastReadAt != nil {
			if a.lastReadAt == nil || st.LastReadAt.After(*a.lastReadAt) {
				t := *st.LastReadAt
				a.lastReadAt = &t
			}
		}
	}

	result := make([]domain.TenantUsageRow, 0, len(byField))
	for fp, a := range byField {
		result = append(result, domain.TenantUsageRow{
			FieldPath:  fp,
			ReadCount:  a.readCount,
			LastReadAt: a.lastReadAt,
		})
	}

	// Sort by field path for deterministic output.
	sort.Slice(result, func(i, j int) bool {
		return result[i].FieldPath < result[j].FieldPath
	})

	return result, nil
}

func (s *MemoryStore) GetUnusedFields(ctx context.Context, arg GetUnusedFieldsParams) ([]string, error) {
	if s.tenantFields == nil {
		return nil, errors.New("in-memory audit store is not connected to a schema store")
	}
	// Called before taking the lock, because it reads from another store.
	paths, err := s.tenantFields(ctx, arg.TenantID)
	if err != nil {
		return nil, fmt.Errorf("list tenant fields: %w", err)
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	used := make(map[string]bool)
	for _, st := range s.usageStats {
		if st.TenantID == arg.TenantID && st.LastReadAt != nil && !st.LastReadAt.Before(arg.Since) {
			used[st.FieldPath] = true
		}
	}

	var unused []string
	for _, p := range paths {
		if !used[p] {
			unused = append(unused, p)
		}
	}
	sort.Strings(unused)
	return unused, nil
}

func (s *MemoryStore) UpsertUsageStats(_ context.Context, arg UpsertUsageStatsParams) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	lastReadAt := arg.LastReadAt

	for i, st := range s.usageStats {
		if st.TenantID == arg.TenantID && st.FieldPath == arg.FieldPath && st.PeriodStart.Equal(arg.PeriodStart) {
			s.usageStats[i].ReadCount += arg.ReadCount
			s.usageStats[i].LastReadBy = arg.LastReadBy
			s.usageStats[i].LastReadAt = &lastReadAt
			return nil
		}
	}

	s.usageStats = append(s.usageStats, domain.UsageStat{
		TenantID:    arg.TenantID,
		FieldPath:   arg.FieldPath,
		PeriodStart: arg.PeriodStart,
		ReadCount:   arg.ReadCount,
		LastReadBy:  arg.LastReadBy,
		LastReadAt:  &lastReadAt,
	})
	return nil
}
