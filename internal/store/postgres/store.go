// Package postgres is the Postgres implementation of store.Store.
// Backed by jackc/pgx/v5/pgxpool (pure-Go, native protocol).
//
// Concurrency: Postgres handles concurrent writes natively via MVCC +
// row-level locking. The pool serializes only when the connection limit
// is hit; otherwise multiple writers proceed in parallel. This is the
// main operational reason Postgres is preferred over SQLite under
// multi-agent load.
//
// INV-1 invariant is enforced the same way as the SQLite impl:
// every Save* emits a write_audit row in the SAME tx as the data write.
//
// Scope (spec 171 T5): this file is a PARTIAL impl for v1.0. Lifecycle,
// migrations, audit, sessions, research (SaveRun/GetRun/ListRuns/Recall/ListItems/LinkResearch),
// ResearchStatus, project CRUD (CreateProject/GetProject/ListProjects/ArchiveProject),
// SetActiveProject, Stats, ActiveConstitution, runWatchdog are
// implemented and project-filtered where applicable. The rest of the
// Store interface (~25 methods: SaveSpec, GetSpec, SaveBrandGuide,
// SaveArtifact, etc.) are stubs that return store.ErrNotConfigured.
//
// Production runs SQLite today (see dark.db at
// C:\Users\<name>\AppData\Local\dark-agents\dark.db). The Postgres path
// is research-only until the missing methods are implemented and
// tests are run live with DARK_TEST_POSTGRES_DSN set.
//
// INV-7 (project isolation) strategy: SPEC 171 T5 OPTION (b). The
// migration v7 no longer enables RLS (RLS was created in an earlier
// version of v7 but the Store never wrapped transactions in
// `withProjectTx` to set the GUC — every read returned 0 rows). RLS
// is removed. The Store now filters by explicit `WHERE project_id = $1`
// on every read and tags every write with the active project_id, same
// as SQLite. If you want RLS back, see option (a) in spec 171 T5 —
// wire `withProjectTx` around every read and write transaction AND
// run live Postgres tests.
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dark-agents/dark-memory-mcp/internal/agentmemory"
	"github.com/dark-agents/dark-memory-mcp/internal/atomic"
	"github.com/dark-agents/dark-memory-mcp/internal/audit"
	"github.com/dark-agents/dark-memory-mcp/internal/constitution"
	"github.com/dark-agents/dark-memory-mcp/internal/embedder"
	"github.com/dark-agents/dark-memory-mcp/internal/errorobs"
	"github.com/dark-agents/dark-memory-mcp/internal/eventholder"
	"github.com/dark-agents/dark-memory-mcp/internal/merkle"
	"github.com/dark-agents/dark-memory-mcp/internal/migrate"
	migratepostgres "github.com/dark-agents/dark-memory-mcp/internal/migrate/postgres"
	"github.com/dark-agents/dark-memory-mcp/internal/mods"
	"github.com/dark-agents/dark-memory-mcp/internal/project"
	"github.com/dark-agents/dark-memory-mcp/internal/research"
	"github.com/dark-agents/dark-memory-mcp/internal/safety"
	"github.com/dark-agents/dark-memory-mcp/internal/session"
	"github.com/dark-agents/dark-memory-mcp/internal/ssd"
	"github.com/dark-agents/dark-memory-mcp/internal/store"
	"github.com/dark-agents/dark-memory-mcp/internal/vibeflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// openPostgres opens a Postgres
func openPostgres(ctx context.Context, cfg store.Config) (store.Store, error) {
	if cfg.DSN == "" {
		return nil, fmt.Errorf("%w: Postgres DSN required", store.ErrInvalidArgument)
	}
	pcfg, err := pgxpool.ParseConfig(cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("postgres parse DSN: %w", err)
	}
	if cfg.MaxOpenConns > 0 {
		pcfg.MaxConns = int32(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		pcfg.MinConns = int32(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		pcfg.MaxConnLifetime = cfg.ConnMaxLifetime
	}
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return nil, fmt.Errorf("postgres pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres ping: %w", err)
	}
	s := &Store{pool: pool, cfg: cfg, canary: buildSafetyHolder(cfg)}
	migrate.SetClock(func() string { return time.Now().UTC().Format(time.RFC3339Nano) })
	if err := s.runMigrations(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	if err := s.runWatchdog(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return s, nil
}

// buildSafetyHolder mirrors the sqlite implementation.
func buildSafetyHolder(cfg store.Config) *safety.Holder {
	if cfg.Safety != nil && cfg.Safety.SetCanary != nil {
		return newCanaryProxy(cfg.Safety)
	}
	return &safety.Holder{}
}

// newCanaryProxy mirrors the sqlite implementation.
func newCanaryProxy(ext *store.SafetyHolder) *safety.Holder {
	h := &safety.Holder{}
	if ext.Active != nil {
		if cur := ext.Active(); cur != "" {
			h.Set(safety.CanaryToken(cur))
		}
	}
	return h
}

// SetCanary installs a canary token (INV-3).
func (s *Store) SetCanary(token string) {
	s.canary.Set(safety.CanaryToken(token))
}

// CanaryPresent reports whether a canary token is currently installed
// (INV-3). Mirrors the sqlite impl; the in-memory Holder is the source
// of truth (Review-w4-001: dark-mem-inspect now queries Store instead
// of creating a fresh empty Holder that always returned false).
func (s *Store) CanaryPresent() bool {
	return !s.canary.Active().IsZero()
}

// SetActiveProject installs the project_id (INV-7) for the
// `dark_mem.project_id` session GUC; the store.Store writes it via SET LOCAL
// at the start of every transaction so the DB rejects cross-project
// reads even if app code has a bug.
//
// W3-005: non-empty projectID is validated against the projects table;
// unknown ids return ErrInvalidArgument and leave the previous active
// project unchanged. The special id "default" is always allowed
// (legacy compat — see interface docs).
func (s *Store) SetActiveProject(ctx context.Context, projectID string) error {
	if projectID != "" && projectID != "default" {
		p, err := s.GetProject(ctx, projectID)
		if err != nil {
			return err
		}
		if p == nil {
			return fmt.Errorf("%w: project_id %q does not exist; create it first", store.ErrInvalidArgument, projectID)
		}
	}
	s.mu.Lock()
	s.activeProject = projectID
	s.mu.Unlock()
	return nil
}

// ActiveProject returns the currently installed project_id.
func (s *Store) ActiveProject() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeProject
}

// requireProject returns store.ErrSessionRequired if no project is active.
func (s *Store) requireProject() error {
	if s.ActiveProject() == "" {
		return fmt.Errorf("%w: no active project — call SetActiveProject first", store.ErrSessionRequired)
	}
	return nil
}

// projectIDOrActive returns wcProjectID if non-empty, otherwise the
// store.Store's active project. The Store refuses to write with no
// project at all (requireProject runs at the top of every Save*). Mirror
// of the same helper in the SQLite impl.
//
// DEPRECATED (SPEC-203): use resolveWriteProject instead — it adds the
// session as the authoritative source of the project.
func projectIDOrActive(wcProjectID, activeProject string) string {
	if wcProjectID != "" {
		return wcProjectID
	}
	return activeProject
}

// ProjectIDForSession returns the project_id that owns the given
// session_id, or "" when the session is unknown.
//
// SPEC-203: the lookup is by session_id ALONE — it does NOT filter by
// the active project, unlike GetSession. The active project is a
// mutable global slot shared by every client of the server process, so
// it cannot answer "which project owns THIS session". Mirror of the
// same method in the SQLite impl.
//
// MEASURED with process identity (2026-11-17): the server exposes
// runtime.pid and runtime.booted_at in health_ping. One process
// (pid 1209767, booted 14:11:05Z) served two clients of two different
// projects: its slot moved from dark-memory-mcp to <proyecto-vecino>,
// and health_ping reported the second one for that very process. The
// slot is per-PROCESS state and processes are shared.
func (s *Store) ProjectIDForSession(ctx context.Context, sessionID string) (string, error) {
	if strings.TrimSpace(sessionID) == "" {
		return "", nil
	}
	var projectID string
	err := s.pool.QueryRow(ctx,
		`SELECT project_id FROM sessions WHERE session_id = $1`, sessionID).Scan(&projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("postgres: project_id_for_session: %w", err)
	}
	return projectID, nil
}

// resolveWriteProject resolves the project_id a write belongs to.
//
// SPEC-204 chain, in this order:
//
//  1. The project that owns the session — the session is the
//     authority. The session is the one the caller named, or the one
//     the server resolved and injected into the context.
//  2. wc.ProjectID — the explicit project, used by the flows that name
//     no session (session_start and the administrative paths).
//  3. The active project slot — the legacy fallback, DEPRECATED as a
//     source of resolution (SPEC-204 §8).
//
// A resolution failure is an ERROR (SPEC-204 §4): degrading to the slot
// would reintroduce the bug this chain exists to remove, silently.
func (s *Store) resolveWriteProject(ctx context.Context, wc store.WriteContext) (string, error) {
	sid := session.ResolveCallSession(ctx, wc.SessionID)
	if sid != "" {
		pid, err := s.scopeProject(ctx, sid)
		if err != nil {
			return "", err
		}
		if pid != "" {
			return pid, nil
		}
	}
	if wc.ProjectID != "" {
		return wc.ProjectID, nil
	}
	return s.ActiveProject(), nil
}

// scopeProject returns the project that owns the given session.
//
// When the context carries that same session, the project it carries is
// reused (the server already resolved it for the gate). Otherwise the
// session is looked up by id.
//
// A lookup FAILURE is an error and is never degraded to the global slot
// (SPEC-204 §4).
func (s *Store) scopeProject(ctx context.Context, sessionID string) (string, error) {
	if strings.TrimSpace(sessionID) == "" {
		return "", nil
	}
	if sc, ok := session.ScopeFromContext(ctx); ok && sc.SessionID == sessionID && sc.ProjectID != "" {
		return sc.ProjectID, nil
	}
	return s.ProjectIDForSession(ctx, sessionID)
}

// ResolveProjectForCall resolves the project a call belongs to
// (SPEC-203): the session is the authority, then the explicit
// project, then the active project slot.
//
// SPEC-204: the session may come from the context (the server resolved
// it once, for the gate), and a resolution failure is an error.
func (s *Store) ResolveProjectForCall(ctx context.Context, projectID, sessionID string) (string, error) {
	sid := session.ResolveCallSession(ctx, sessionID)
	if sid != "" {
		pid, err := s.scopeProject(ctx, sid)
		if err != nil {
			return "", err
		}
		if pid != "" {
			return pid, nil
		}
	}
	if projectID != "" {
		return projectID, nil
	}
	return s.ActiveProject(), nil
}

// withProjectTx was REMOVED in spec 171 T5 (option b).
//
// The earlier version wrapped every operation in a tx that SET LOCAL
// dark_mem.project_id so the migration v7 RLS policies would filter
// rows by current_setting('dark_mem.project_id'). The migration has
// since dropped RLS (option b). The Store now filters by explicit
// `WHERE project_id = $1` like SQLite — no GUC magic, no transaction
// wrapping needed. withProjectTx is gone; if you re-introduce RLS in
// a future migration, wire this back around every read and write
// transaction. Don't forget live Postgres tests (DARK_TEST_POSTGRES_DSN).
//
// Removed helpers (quotePGString was only used by withProjectTx):
//   - withProjectTx: see comment above
//   - quotePGString: removed, no longer referenced

// ActiveConstitution returns the active constitution (id, version, sha256).
func (s *Store) ActiveConstitution(ctx context.Context) (string, string, string) {
	var id, ver, sha *string
	err := s.pool.QueryRow(ctx,
		`SELECT constitution_id, version, sha256
		 FROM constitutions WHERE enabled = TRUE
		 ORDER BY activated_at DESC NULLS LAST, version DESC
		 LIMIT 1`).Scan(&id, &ver, &sha)
	if err != nil || id == nil {
		return "", "", ""
	}
	return *id, *ver, *sha
}

// runWatchdog verifies the constitution file SHA against the stored
// value (INV-4). Mismatch returns store.ErrConstitutionDrift. First run
// records the SHA so subsequent Opens can detect drift.
//
// Wave INFRA-003 v2: upgrade scenario (mirror of the sqlite impl).
// When the file's version differs from the stored version AND the file's
// SHA differs AND DARK_CONSTITUTION_ACCEPT_BUMPS=1, write a NEW row
// for the new version and disable the old one. Without the env var,
// return ErrConstitutionDrift with an enhanced message that names the
// env var (operator-facing migration step).
func (s *Store) runWatchdog(ctx context.Context) error {
	if s.cfg.ConstitutionFile == "" {
		return nil
	}
	data, err := os.ReadFile(s.cfg.ConstitutionFile)
	if err != nil {
		return fmt.Errorf("watchdog: read constitution file: %w", err)
	}
	computed := safety.HashBytes(data)
	if s.cfg.ConstitutionID == "" {
		return nil
	}
	// Look up both SHA AND version for the upgrade detection below.
	var stored, storedVer *string
	err = s.pool.QueryRow(ctx,
		`SELECT sha256, version FROM constitutions WHERE constitution_id = $1 AND enabled = TRUE ORDER BY version DESC LIMIT 1`,
		s.cfg.ConstitutionID).Scan(&stored, &storedVer)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// DARK-MEM-018: parsed_json must hold the file content so
			// ActivePolicy's integrity check stays consistent.
			if _, err := s.pool.Exec(ctx,
				`INSERT INTO constitutions
				 (constitution_id, version, label, source, file_path, parsed_json, sha256, enabled, created_at, activated_at, last_verified_at, last_verified_sha256)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, $8, $9, $10, $11)
				 ON CONFLICT (constitution_id, version) DO NOTHING`,
				s.cfg.ConstitutionID, s.cfg.ConstitutionVer, "watchdog-initial",
				"watchdog", s.cfg.ConstitutionFile, string(data), computed,
				time.Now().UTC().Format(time.RFC3339Nano),
				time.Now().UTC().Format(time.RFC3339Nano),
				time.Now().UTC().Format(time.RFC3339Nano),
				computed,
			); err != nil {
				return fmt.Errorf("watchdog: write initial row: %w", err)
			}
			return nil
		}
		return fmt.Errorf("watchdog: query stored sha: %w", err)
	}
	if stored != nil && *stored != computed {
		// SHA mismatch — same scenario logic as the sqlite impl:
		//   (a) version bump → accept with opt-in
		//   (b) same-version tamper → refuse unconditionally
		storedVersion := ""
		if storedVer != nil {
			storedVersion = *storedVer
		}
		isVersionBump := storedVersion != "" && s.cfg.ConstitutionVer != "" && storedVersion != s.cfg.ConstitutionVer
		if isVersionBump && os.Getenv("DARK_CONSTITUTION_ACCEPT_BUMPS") == "1" {
			now := time.Now().UTC().Format(time.RFC3339Nano)
			_, _ = s.pool.Exec(ctx,
				`UPDATE constitutions SET enabled = FALSE, last_verified_at = $1 WHERE constitution_id = $2 AND version = $3`,
				now, s.cfg.ConstitutionID, storedVersion)
			_, err := s.pool.Exec(ctx,
				`INSERT INTO constitutions
				 (constitution_id, version, label, source, file_path, parsed_json, sha256, enabled, created_at, activated_at, last_verified_at, last_verified_sha256)
				 VALUES ($1, $2, $3, $4, $5, $6, $7, TRUE, $8, $9, $10, $11)`,
				s.cfg.ConstitutionID, s.cfg.ConstitutionVer, "watchdog-upgrade",
				"watchdog", s.cfg.ConstitutionFile, string(data), computed,
				now, now, now, computed)
			if err != nil {
				return fmt.Errorf("watchdog: write upgrade row: %w", err)
			}
			log.Printf("dark-mem-mcp: constitution upgrade %s -> %s accepted (file_sha=%s env=DARK_CONSTITUTION_ACCEPT_BUMPS=1)",
				storedVersion, s.cfg.ConstitutionVer, computed)
			return nil
		}
		if isVersionBump {
			return fmt.Errorf("%w: stored version=%s sha=%s, file version=%s sha=%s. To accept this upgrade, set DARK_CONSTITUTION_ACCEPT_BUMPS=1 in the server's environment and restart.",
				store.ErrConstitutionDrift, storedVersion, *stored, s.cfg.ConstitutionVer, computed)
		}
		return fmt.Errorf("%w: file=%s computed=%s stored=%s (version=%s; same-version tamper is refused unconditionally)",
			store.ErrConstitutionDrift, s.cfg.ConstitutionFile, computed, *stored, storedVersion)
	}
	// Healthy; update last_verified columns.
	//
	// DARK-MEM-018 self-heal: pre-fix watchdog rows stored
	// parsed_json='{}' with sha256=hash(file); backfill parsed_json
	// so ActivePolicy's hash(parsed_json) check matches.
	_, _ = s.pool.Exec(ctx,
		`UPDATE constitutions
		 SET last_verified_at = $1,
		     last_verified_sha256 = $2,
		     parsed_json = CASE WHEN parsed_json = '{}' THEN $3 ELSE parsed_json END
		 WHERE constitution_id = $4 AND version = $5`,
		time.Now().UTC().Format(time.RFC3339Nano), computed, string(data),
		s.cfg.ConstitutionID, s.cfg.ConstitutionVer)
	return nil
}

// Store is the Postgres implementation of store.Store.
type Store struct {
	mu     sync.Mutex
	pool   *pgxpool.Pool
	cfg    store.Config
	canary *safety.Holder

	// rawDB lazily wraps pgxpool as *sql.DB so the boot path can
	// construct v4alpha subsystems (e.g., v4alpha/audit.Writer) that
	// require the database/sql interface. nil until first RawDB call;
	// set once and reused.
	rawDB *sql.DB

	// activeProject (INV-7): every read/write is tagged with this
	// project_id; the migration v7 RLS policies enforce the filter at
	// the DB level using the dark_mem.project_id session setting.
	activeProject string

	// embedder is the Postgres parity for v2.9.0 PR-2 (hybrid retrieval).
	// Same shape as the sqlite Store: defaults to embedder.None();
	// wire via WithEmbedder at boot. Postgres vector search mirrors
	// SQLite's brute-force cosine; see internal/store/sqlite/vector.go
	// for the math, which the Postgres store path mirrors 1:1.
	embedder embedder.Embedder
}

// WithEmbedder returns s after recording e as the active embedder.
// Mirrors the sqlite Store.WithEmbedder exactly; the two Store
// implementations are wire-equal from the operator's POV.
//
// Phase 9 Chunk 8.3: returns store.Store (the interface) instead
// of *Store so callers that only have the interface can chain
// after NewStore.
func (s *Store) WithEmbedder(e embedder.Embedder) store.Store {
	if e == nil {
		e = embedder.None()
	}
	s.mu.Lock()
	s.embedder = e
	s.mu.Unlock()
	return s
}

// Embedder returns the active embedder (Postgres parity with sqlite).
func (s *Store) Embedder() embedder.Embedder {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.embedder == nil {
		return embedder.None()
	}
	return s.embedder
}

// GetAgentMemoryEntities returns the entity list for one row,
// sorted by entity ASC. Returns nil (not an error) when the row
// has no entities or doesn't exist in the active project (idempotent).
//
// v2.9.0 PR-3 (agent_memory row 160). Postgres mirror of the
// sqlite implementation. Cross-project reads return nil (INV-7).
//
// PR-3 minimum: the entity table itself ships in v24 (this turn);
// the Save-time entity write path on Postgres ships in PR-3.1
// (mirrors the deferred sqlite→postgres dispatch symmetry per
// row 160 PR-3 cross-cutting note).
func (s *Store) GetAgentMemoryEntities(ctx context.Context, memID int64) ([]agentmemory.Entity, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if memID <= 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT ent.entity, ent.source, ent.confidence, COALESCE(ent.model, '')
		  FROM agent_memory_entities ent
		  JOIN agent_memory        row ON row.id = ent.mem_id
		 WHERE ent.mem_id = $1 AND row.project_id = $2
		 ORDER BY ent.entity ASC`,
		memID, s.activeProject)
	if err != nil {
		return nil, fmt.Errorf("postgres: agent_memory_entities: query: %w", err)
	}
	defer rows.Close()
	var out []agentmemory.Entity
	for rows.Next() {
		var e agentmemory.Entity
		if err := rows.Scan(&e.Value, &e.Source, &e.Confidence, &e.Model); err != nil {
			return nil, fmt.Errorf("postgres: agent_memory_entities: scan: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: agent_memory_entities: rows: %w", err)
	}
	return out, nil
}

// ListAgentMemoryByAnyEntity returns the deduped mem_id list (in the
// active project) whose entity list contains at least one of the
// given values (OR semantics, case-insensitive). Postgres impl —
// mirrors internal/store/sqlite/entity.go:201 (Phase 15 T-401,
// closes row 2464 §1.13.5 deferral).
//
// Algorithm:
//  1. Lowercase + dedup + sort the input (matches SQLite store.go:208-228).
//  2. Use unnest($1::text[]) for the IN list — pgx-friendly, no manual
//     placeholder building. project_id filter applied via JOIN.
//  3. Empty input or no match → `nil, nil` (NOT an error).
//
// Phase 9 alpha.20 Chunk 8.4 (ProGraph 2-layer entity extraction, ADR-015).
func (s *Store) ListAgentMemoryByAnyEntity(ctx context.Context, entityValues []string) ([]int64, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if len(entityValues) == 0 {
		return nil, nil
	}
	// Lowercase + dedup + trim. Stored entities are already lowercase
	// (see internal/store/sqlite/store.go:4392 ToLower before INSERT).
	seen := make(map[string]struct{}, len(entityValues))
	values := make([]string, 0, len(entityValues))
	for _, v := range entityValues {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		values = append(values, v)
	}
	if len(values) == 0 {
		return nil, nil
	}
	sort.Strings(values) // deterministic ordering across runs

	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ent.mem_id
		  FROM agent_memory_entities ent
		  JOIN agent_memory        row ON row.id = ent.mem_id
		 WHERE ent.entity = ANY($1::text[])
		   AND row.project_id = $2
		 ORDER BY ent.mem_id ASC`,
		values, s.activeProject)
	if err != nil {
		return nil, fmt.Errorf("postgres: agent_memory_entities by-any-entity: query: %w", err)
	}
	defer rows.Close()

	out := make([]int64, 0)
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("postgres: agent_memory_entities by-any-entity: scan: %w", err)
		}
		out = append(out, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: agent_memory_entities by-any-entity: rows: %w", err)
	}
	return out, nil
}

// MarkSupersededAgentMemory is the postgres implementation of the
// bitemporal supersession primitive (alpha.20 Chunk 8.7, ADR-014).
// Phase 15 T-401: closes row 2464 §1.13.5 deferral.
//
// Algorithm mirrors internal/store/sqlite/bitemporal.go:69 (sqlite):
//  1. Read both rows; verify they exist, are kind=decision, and share
//     the active project. Cross-check first so we don't half-write.
//  2. Default trigger='operator_action' when empty; validTime=NOW (UTC
//     RFC3339Nano) when empty.
//  3. runInTx with pgx.Tx:
//     UPDATE agent_memory SET decision_state='superseded',
//     supersedes_id=newMemID,
//     valid_to=validTime
//     WHERE id=oldMemID AND project_id=active.
//     INSERT INTO decision_transitions (...).
//     recordWriteTx for INV-1 audit row.
//  4. After tx commits, EmitSupersede fires (matches sqlite behavior).
//
// INV-7: cross-project is rejected by pre-flight; pgx has no mutex
// equivalent so no deadlock risk on requireProject().
//
// Returns:
//   - store.ErrInvalidSupersession (wrapped) for same-id, missing,
//     non-decision-kind, or cross-project rows.
//   - any underlying tx error wrapped.
func (s *Store) MarkSupersededAgentMemory(
	ctx context.Context, wc store.WriteContext,
	oldMemID, newMemID int64,
	trigger, reason, evidence, validTime string,
) error {
	if oldMemID == newMemID {
		return fmt.Errorf("%w: cannot supersede self (id=%d)", store.ErrInvalidSupersession, oldMemID)
	}
	if oldMemID <= 0 || newMemID <= 0 {
		return fmt.Errorf("%w: invalid row id (old=%d new=%d)", store.ErrInvalidSupersession, oldMemID, newMemID)
	}
	if reason == "" {
		return fmt.Errorf("%w: reason is required", store.ErrInvalidSupersession)
	}
	if err := s.requireProject(); err != nil {
		return err
	}
	activeProject := s.activeProject
	if trigger == "" {
		trigger = "operator_action"
	}
	if validTime == "" {
		validTime = time.Now().UTC().Format(time.RFC3339Nano)
	}

	// Pre-flight: validate before opening one. Read with the active
	// project filter so a cross-project row is rejected here (matches
	// sqlite bitemporal.go:97-124).
	var oldKind, newKind string
	err := s.pool.QueryRow(ctx,
		`SELECT kind FROM agent_memory WHERE id = $1 AND project_id = $2`,
		oldMemID, activeProject,
	).Scan(&oldKind)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: old row not found or not in active project (id=%d)",
				store.ErrInvalidSupersession, oldMemID)
		}
		return fmt.Errorf("postgres: read old: %w", err)
	}
	err = s.pool.QueryRow(ctx,
		`SELECT kind FROM agent_memory WHERE id = $1 AND project_id = $2`,
		newMemID, activeProject,
	).Scan(&newKind)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%w: new row not found or not in active project (id=%d)",
				store.ErrInvalidSupersession, newMemID)
		}
		return fmt.Errorf("postgres: read new: %w", err)
	}
	if oldKind != agentmemory.KindDecision || newKind != agentmemory.KindDecision {
		return fmt.Errorf("%w: both rows must be kind=decision (old=%s new=%s)",
			store.ErrInvalidSupersession, oldKind, newKind)
	}

	txErr := s.runInTx(ctx, func(tx pgx.Tx) error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		// Step 1: mark old as superseded.
		tag, err := tx.Exec(ctx, `
			UPDATE agent_memory
			   SET decision_state = 'superseded',
			       supersedes_id  = $1,
			       valid_to       = $2
			 WHERE id = $3
			   AND project_id = $4`,
			newMemID, validTime, oldMemID, activeProject)
		if err != nil {
			return fmt.Errorf("postgres: supersede: %w", err)
		}
		if tag.RowsAffected() == 0 {
			// race: row deleted between pre-flight and tx.
			return fmt.Errorf("%w: old row vanished during supersession (id=%d)",
				store.ErrInvalidSupersession, oldMemID)
		}
		// Step 2: record transition.
		var evidenceArg interface{}
		if evidence == "" {
			evidenceArg = nil
		} else {
			evidenceArg = evidence
		}
		if _, err := tx.Exec(ctx, `
            INSERT INTO decision_transitions
                (decision_id, superseded_id, trigger, reason, evidence, project_id, created_at)
            VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			newMemID, oldMemID, trigger, reason, evidenceArg,
			activeProject, now); err != nil {
			return fmt.Errorf("postgres: decision_transitions: insert: %w", err)
		}
		// Step 3: INV-1 audit row.
		if wc.WritePath == "" {
			wc.WritePath = "MarkSupersededAgentMemory"
		}
		if err := s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "agent_memory",
			RowID:           oldMemID,
			ProjectID:       activeProject,
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       now,
		}, ""); err != nil {
			return fmt.Errorf("postgres: audit: %w", err)
		}
		return nil
	})
	if txErr != nil {
		return txErr
	}
	// Phase 12 T-103a-extension: emit the modification event AFTER tx
	// commit. Matches sqlite bitemporal.go:181-183. Fire-and-forget.
	ae := eventholder.Get()
	if ae != nil {
		ae.EmitSupersede(ctx, oldMemID, newMemID, trigger, reason)
	}
	return nil
}

// RecallAtTime is the postgres implementation of the bitemporal
// "as-of" query (alpha.20 Chunk 8.7). Phase 15 T-401: closes row 2464
// §1.13.5 deferral.
//
// Mirrors internal/store/sqlite/bitemporal.go:232 (sqlite):
//   - Filter: project_id == active AND archived_at IS NULL
//     AND COALESCE(valid_time, created_at) <= t.
//   - Optional kind filter (no kind = any kind).
//   - Sort: valid_time DESC (newest first), then id ASC (deterministic
//     tie-break).
//
// Same "lite form" caveats as the sqlite version: superseded rows ARE
// returned (the historical fact was known at time t). To exclude them,
// callers can filter client-side.
//
// Limit <= 0 means no limit. Empty kind means any kind. t.IsZero() is
// rejected with store.ErrInvalidArgument.
func (s *Store) RecallAtTime(
	ctx context.Context, t time.Time, kind string, limit int,
) ([]*agentmemory.AgentMemory, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if t.IsZero() {
		return nil, fmt.Errorf("%w: t must not be zero", store.ErrInvalidArgument)
	}
	activeProject := s.activeProject
	tStr := t.UTC().Format(time.RFC3339Nano)

	q := `
		SELECT id, project_id, COALESCE(session_id, ''), operator,
		       COALESCE(agent_id, ''), kind, COALESCE(memory_type, ''),
		       COALESCE(title, ''), content, COALESCE(tags, ''),
		       pinned, created_at, updated_at, COALESCE(archived_at, ''),
		       COALESCE(expires_at, ''),
		       COALESCE(transaction_time, ''), COALESCE(valid_time, '')
		  FROM agent_memory
		 WHERE project_id = $1
		   AND archived_at IS NULL
		   AND COALESCE(valid_time, created_at) <= $2`
	args := []interface{}{activeProject, tStr}
	if kind != "" {
		q += ` AND kind = $3`
		args = append(args, kind)
	}
	// Primary key DESC, tie-break DESC: rows saved within one clock
	// tick share COALESCE(valid_time, created_at), and "newest first"
	// must hold for the tie too (ASC would surface the oldest of the
	// tie first, and the LIMIT would keep exactly those).
	q += ` ORDER BY COALESCE(valid_time, created_at) DESC, id DESC`
	if limit > 0 {
		// Safe to inline: limit is validated to be > 0 here.
		q += fmt.Sprintf(` LIMIT %d`, limit)
	}

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("postgres: agent_memory recall_at_time: query: %w", err)
	}
	defer rows.Close()

	out := make([]*agentmemory.AgentMemory, 0)
	for rows.Next() {
		var m agentmemory.AgentMemory
		var pinnedInt int
		if err := rows.Scan(
			&m.ID, &m.ProjectID, &m.SessionID, &m.Operator, &m.AgentID,
			&m.Kind, &m.MemoryType, &m.Title, &m.Content, &m.Tags,
			&pinnedInt, &m.CreatedAt, &m.UpdatedAt, &m.ArchivedAt, &m.ExpiresAt,
			&m.TransactionTime, &m.ValidTime,
		); err != nil {
			return nil, fmt.Errorf("postgres: agent_memory recall_at_time: scan: %w", err)
		}
		m.Pinned = pinnedInt != 0
		out = append(out, &m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: agent_memory recall_at_time: rows: %w", err)
	}
	return out, nil
}

// Phase 12 T-105 (alpha.23) + Phase 13 T-203 (alpha.24): postgres
// parity for the events table surface. The schema lands in v32
// (events_polymorphic migration); runtime follows. Mirrors the
// sqlite implementation (internal/store/sqlite/events.go) with
// pgx-native syntax (no transactions, no s.mu — pgxpool serializes
// only when the connection limit is hit).
//
// All 6 read paths accept the same ListEventsFilter / scalar
// arguments the sqlite impl accepts, so callers can switch drivers
// without touching their code. Cross-project reads are allowed
// (admin / replay tool); tenant isolation at read time is the
// caller's responsibility, same as sqlite.

// InsertEvent appends one event row to the events table.
func (s *Store) InsertEvent(ctx context.Context, ev *store.Event) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	if ev.Kind != store.EventKindModification && ev.Kind != store.EventKindProgress {
		return 0, fmt.Errorf("%w: events: kind must be %q or %q (got %q)",
			store.ErrInvalidArgument, store.EventKindModification, store.EventKindProgress, ev.Kind)
	}
	if ev.Actor == "" {
		return 0, fmt.Errorf("%w: events: actor is required", store.ErrInvalidArgument)
	}
	activeProject := s.activeProject
	if ev.ProjectID == "" {
		ev.ProjectID = activeProject
	}
	if ev.TS == "" {
		ev.TS = time.Now().UTC().Format(time.RFC3339Nano)
	}
	// Empty string → NULL mapping (matches sqlite convention via
	// sql.NullString{Valid:false} on read; pgx maps nil to NULL).
	var id int64
	err := s.pool.QueryRow(ctx, `
		INSERT INTO events (
			project_id, kind, ts,
			actor, session_id, parent_event_id, root_event_id,
			target_table, target_row_id, operation, classification, source,
			rationale, rationale_kind, payload_before, payload_after,
			confidence, judge_verdict, judge_reasoning, judge_run_id,
			process_id, phase, progress_pct, message, duration_ms, error_msg,
			payload_json
		) VALUES (
			$1, $2, $3,
			$4, $5, $6, $7,
			$8, $9, $10, $11, $12,
			$13, $14, $15, $16,
			$17, $18, $19, $20,
			$21, $22, $23, $24, $25, $26,
			$27
		) RETURNING id`,
		ev.ProjectID, ev.Kind, ev.TS,
		ev.Actor, nullStr(ev.SessionID.String), nullInt64(ev.ParentEventID), nullInt64(ev.RootEventID),
		nullStr(ev.TargetTable.String), nullInt64(ev.TargetRowID), nullStr(ev.Operation.String), nullStr(ev.Classification.String), nullStr(ev.Source.String),
		nullStr(ev.Rationale.String), nullStr(ev.RationaleKind.String), nullStr(ev.PayloadBefore.String), nullStr(ev.PayloadAfter.String),
		nullFloat64(ev.Confidence), nullStr(ev.JudgeVerdict.String), nullStr(ev.JudgeReasoning.String), nullInt64(ev.JudgeRunID),
		nullStr(ev.ProcessID.String), nullStr(ev.Phase.String), nullFloat64(ev.ProgressPct), nullStr(ev.Message.String), nullInt64(ev.DurationMs), nullStr(ev.ErrorMsg.String),
		nullStr(ev.PayloadJSON.String),
	).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("events: insert: %w", err)
	}
	return id, nil
}

// GetEventByID returns the event with the given id, or nil if no
// such row exists. (sqlite returns store.ErrNotFound; the postgres
// impl returns nil + nil for parity with how the rest of the
// postgres store treats missing rows — see GetRun precedent.)
func (s *Store) GetEventByID(ctx context.Context, id int64) (*store.Event, error) {
	if id <= 0 {
		return nil, fmt.Errorf("%w: events: id must be positive (got %d)", store.ErrInvalidArgument, id)
	}
	row := s.pool.QueryRow(ctx, eventSelectAllFromWhereID, id)
	return scanEventPostgres(row)
}

// ListEvents returns events matching the filter, ordered by id ASC
// (canonical insertion order). Limit is clamped to [1, 10000] —
// matches the sqlite default. Negative Limit returns nil.
func (s *Store) ListEvents(ctx context.Context, f store.ListEventsFilter) ([]*store.Event, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if f.Kind != "" && f.Kind != store.EventKindModification && f.Kind != store.EventKindProgress {
		return nil, fmt.Errorf("%w: events: kind filter must be empty, %q, or %q",
			store.ErrInvalidArgument, store.EventKindModification, store.EventKindProgress)
	}
	if f.Limit < 0 {
		return nil, nil
	}
	if f.Limit > 10000 {
		f.Limit = 10000
	}

	q := eventSelectAllFrom + ` WHERE 1=1`
	args := []interface{}{}
	argN := 1
	if f.ProjectID != "" {
		q += ` AND project_id = $` + intToStr(argN)
		args = append(args, f.ProjectID)
		argN++
	} else {
		// INV-7 tenant scoping: enforce active project on reads when
		// the caller passes empty. Matches sqlite behavior.
		q += ` AND project_id = $` + intToStr(argN)
		args = append(args, s.activeProject)
		argN++
	}
	if f.Kind != "" {
		q += ` AND kind = $` + intToStr(argN)
		args = append(args, f.Kind)
		argN++
	}
	if f.TargetTable != "" {
		q += ` AND target_table = $` + intToStr(argN)
		args = append(args, f.TargetTable)
		argN++
	}
	if f.TargetRowID != 0 {
		q += ` AND target_row_id = $` + intToStr(argN)
		args = append(args, f.TargetRowID)
		argN++
	}
	if f.ProcessID != "" {
		q += ` AND process_id = $` + intToStr(argN)
		args = append(args, f.ProcessID)
		argN++
	}
	if f.SessionID != "" {
		q += ` AND session_id = $` + intToStr(argN)
		args = append(args, f.SessionID)
		argN++
	}
	if f.Actor != "" {
		q += ` AND actor = $` + intToStr(argN)
		args = append(args, f.Actor)
		argN++
	}
	if f.SinceID > 0 {
		q += ` AND id > $` + intToStr(argN)
		args = append(args, f.SinceID)
		argN++
	}
	q += ` ORDER BY id ASC`
	if f.Limit > 0 {
		q += ` LIMIT $` + intToStr(argN)
		args = append(args, f.Limit)
	}

	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("events: list: %w", err)
	}
	defer rows.Close()
	return scanEventsPostgres(rows)
}

// ListEventsByProcessID is a thin wrapper over ListEvents with the
// ProcessID filter set. Exists for parity with the sqlite API and
// for callers that don't want to build a ListEventsFilter literal.
func (s *Store) ListEventsByProcessID(ctx context.Context, processID string) ([]*store.Event, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if processID == "" {
		return nil, nil
	}
	return s.ListEvents(ctx, store.ListEventsFilter{
		ProcessID: processID,
		Limit:     10000,
	})
}

// ListEventsByRootEventID returns every event in the tree rooted at
// rootEventID. The root event itself is NOT included — the call
// returns its direct + transitive children for chain replay (e.g.,
// async drift judge lifecycle: started → in_progress → completed).
func (s *Store) ListEventsByRootEventID(ctx context.Context, rootEventID int64) ([]*store.Event, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if rootEventID <= 0 {
		return nil, fmt.Errorf("%w: events: root_event_id must be positive (got %d)", store.ErrInvalidArgument, rootEventID)
	}
	q := eventSelectAllFrom + ` WHERE root_event_id = $1 AND project_id = $2 ORDER BY id ASC LIMIT 10000`
	rows, err := s.pool.Query(ctx, q, rootEventID, s.activeProject)
	if err != nil {
		return nil, fmt.Errorf("events: list by root: %w", err)
	}
	defer rows.Close()
	return scanEventsPostgres(rows)
}

// ListEventsByParentEventID returns every event whose
// parent_event_id matches the given value. Useful for the
// event_replay 1-level tree expansion (parent → children).
func (s *Store) ListEventsByParentEventID(ctx context.Context, parentEventID int64) ([]*store.Event, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if parentEventID <= 0 {
		return nil, fmt.Errorf("%w: events: parent_event_id must be positive (got %d)", store.ErrInvalidArgument, parentEventID)
	}
	q := eventSelectAllFrom + ` WHERE parent_event_id = $1 AND project_id = $2 ORDER BY id ASC LIMIT 10000`
	rows, err := s.pool.Query(ctx, q, parentEventID, s.activeProject)
	if err != nil {
		return nil, fmt.Errorf("events: list by parent: %w", err)
	}
	defer rows.Close()
	return scanEventsPostgres(rows)
}

// eventSelectAllFrom is the canonical SELECT prefix for the
// postgres events table. Mirrors the sqlite constant
// (internal/store/sqlite/events.go) but with pgx-compatible
// column ordering — the field order matches scanEventPostgres.
const eventSelectAllFrom = `
SELECT id, project_id, kind, ts,
       actor, session_id, parent_event_id, root_event_id,
       target_table, target_row_id, operation, classification, source,
       rationale, rationale_kind, payload_before, payload_after,
       confidence, judge_verdict, judge_reasoning, judge_run_id,
       process_id, phase, progress_pct, message, duration_ms, error_msg,
       payload_json
  FROM events`

const eventSelectAllFromWhereID = eventSelectAllFrom + ` WHERE id = $1`

// scanEventPostgres scans one event row. Handles pgx ErrNoRows →
// (nil, nil) for parity with the rest of the postgres store's
// Get* path (matches GetRun precedent; the sqlite impl returns
// store.ErrNotFound for the same case — operators switching drivers
// must handle the difference).
func scanEventPostgres(row pgx.Row) (*store.Event, error) {
	var ev store.Event
	err := row.Scan(
		&ev.ID, &ev.ProjectID, &ev.Kind, &ev.TS,
		&ev.Actor, &ev.SessionID, &ev.ParentEventID, &ev.RootEventID,
		&ev.TargetTable, &ev.TargetRowID, &ev.Operation, &ev.Classification, &ev.Source,
		&ev.Rationale, &ev.RationaleKind, &ev.PayloadBefore, &ev.PayloadAfter,
		&ev.Confidence, &ev.JudgeVerdict, &ev.JudgeReasoning, &ev.JudgeRunID,
		&ev.ProcessID, &ev.Phase, &ev.ProgressPct, &ev.Message, &ev.DurationMs, &ev.ErrorMsg,
		&ev.PayloadJSON,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("events: scan: %w", err)
	}
	return &ev, nil
}

// scanEventsPostgres scans zero-or-more rows.
func scanEventsPostgres(rows pgx.Rows) ([]*store.Event, error) {
	out := []*store.Event{}
	for rows.Next() {
		var ev store.Event
		if err := rows.Scan(
			&ev.ID, &ev.ProjectID, &ev.Kind, &ev.TS,
			&ev.Actor, &ev.SessionID, &ev.ParentEventID, &ev.RootEventID,
			&ev.TargetTable, &ev.TargetRowID, &ev.Operation, &ev.Classification, &ev.Source,
			&ev.Rationale, &ev.RationaleKind, &ev.PayloadBefore, &ev.PayloadAfter,
			&ev.Confidence, &ev.JudgeVerdict, &ev.JudgeReasoning, &ev.JudgeRunID,
			&ev.ProcessID, &ev.Phase, &ev.ProgressPct, &ev.Message, &ev.DurationMs, &ev.ErrorMsg,
			&ev.PayloadJSON,
		); err != nil {
			return nil, fmt.Errorf("events: scan row: %w", err)
		}
		out = append(out, &ev)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("events: rows: %w", err)
	}
	return out, nil
}

// nullInt64 returns nil when v is the zero sql.NullInt64 (Valid=false),
// otherwise v.Int64. Used by INSERT statements to map
// sql.NullInt64 → SQL NULL cleanly via pgx.
func nullInt64(v sql.NullInt64) any {
	if !v.Valid {
		return nil
	}
	return v.Int64
}

// nullFloat64 mirrors nullInt64 for float64 columns.
func nullFloat64(v sql.NullFloat64) any {
	if !v.Valid {
		return nil
	}
	return v.Float64
}

func (s *Store) runMigrations(ctx context.Context) error {
	// Use pgx's connection to run migrations (raw exec).
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	for _, m := range migratepostgres.Migrations {
		// Mimic the migrate.Migrate() bookkeeping with ON CONFLICT DO NOTHING
		// because postgres-specific syntax.
		if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version BIGINT PRIMARY KEY,
			applied_at TEXT NOT NULL
		)`); err != nil {
			return fmt.Errorf("migrate: bookkeeping: %w", err)
		}
		var applied bool
		if err := conn.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM schema_migrations WHERE version = $1)`, m.Version).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		if m.Up != "" {
			if _, err := conn.Exec(ctx, m.Up); err != nil {
				return fmt.Errorf("migrate: v%d (%s) up: %w", m.Version, m.Name, err)
			}
		}
		if _, err := conn.Exec(ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES ($1, $2)
			 ON CONFLICT (version) DO NOTHING`,
			m.Version, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("migrate: v%d record: %w", m.Version, err)
		}
	}
	return nil
}

// Compile-time assertion that *Store satisfies store.Store.
var _ store.Store = (*Store)(nil)

// ----- lifecycle -----

func (s *Store) Close() error {
	if s.pool == nil {
		return nil
	}
	s.pool.Close()
	return nil
}
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }
func (s *Store) DriverName() string             { return string(store.DriverPostgres) }

// RawDB exposes a *sql.DB so the boot path can construct v4alpha
// subsystems (e.g., v4alpha/audit.Writer for Phase 22 alpha.32 B2
// cut-over) that take *sql.DB at construction. The interface historically
// hid *sql.DB to keep the v3 binary from depending on v4alpha internals
// (legacy_main.go:112 "deliberately hides *sql.DB"). Chunk 8.1.1 (or
// "a later alpha.20 chunk") was the planned escape hatch; first
// implemented in Phase 22 alpha.32.
//
// IMPLEMENTATION NOTE: pgx/v5/stdlib does NOT expose a wrapper for an
// existing *pgxpool.Pool (stdlib.OpenDB takes *pgx.ConnConfig, not a
// pool). The cleanest path that conforms to the *sql.DB shape is
// `sql.Open("pgx", dsn)` — the "pgx" driver is registered by an init()
// in pgx/v5/stdlib when that package is blank-imported. This yields a
// *sql.DB with an independent connection lifecycle (separate pool, same
// DSN). For audit-only traffic the overhead is negligible. Future
// optimization: pgx upstream may add a pool-to-sql.DB bridge — when it
// does, swap the cache assignment below for the bridge.
func (s *Store) RawDB() *sql.DB {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.rawDB == nil {
		db, err := sql.Open("pgx", s.cfg.DSN)
		if err != nil {
			// sql.Open does not actually connect (lazy) so err is
			// only returned for malformed driver names. Treat as
			// configuration error and surface through zero-value
			// handle — caller will hit a connection error on first
			// use, which is more diagnosable than nil-from-here.
			s.rawDB = nil
		} else {
			s.rawDB = db
		}
	}
	return s.rawDB
}

// ----- migrations -----

func (s *Store) Migrate(ctx context.Context) error { return s.runMigrations(ctx) }
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Release()
	var v int64
	if err := conn.QueryRow(ctx,
		`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&v); err != nil {
		return 0, err
	}
	return int(v), nil
}
func (s *Store) MigrationStatus(ctx context.Context) ([]store.MigrationStatus, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Release()
	rows, err := conn.Query(ctx, `SELECT version, applied_at FROM schema_migrations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	applied := map[int]string{}
	for rows.Next() {
		var v int64
		var ts string
		if err := rows.Scan(&v, &ts); err != nil {
			return nil, err
		}
		applied[int(v)] = ts
	}
	out := make([]store.MigrationStatus, 0, len(migratepostgres.Migrations))
	for _, m := range migratepostgres.Migrations {
		st := store.MigrationStatus{Version: m.Version, Name: m.Name}
		if ts, ok := applied[m.Version]; ok {
			st.Applied = true
			st.AppliedAt = ts
		}
		out = append(out, st)
	}
	return out, nil
}

// ----- audit (INV-1) -----

func (s *Store) RecordWrite(ctx context.Context, ev audit.WriteEvent) error {
	return s.recordWrite(ctx, ev, "")
}

// recordWriteTx writes a write_audit row using the given pgx.Tx.
// Used by every Save* method to ensure the audit row commits atomically
// with the data row (INV-1 hardening, debt-elimination commit). Same
// semantics as recordWrite but participates in the caller's tx.
//
// INV-7: project_id auto-filled from s.activeProject (postgres impl has
// no s.mu so no deadlock risk; reads the field directly). Empty is
// allowed for the 3 global tables per spec 171 T4c/T4f.
func (s *Store) recordWriteTx(ctx context.Context, tx pgx.Tx, ev audit.WriteEvent, contentHash string) error {
	if ev.CreatedAt == "" {
		ev.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if contentHash != "" && ev.ContentSHA256 == "" {
		ev.ContentSHA256 = contentHash
	}
	if ev.SessionID == "" {
		// SPEC-204: the server resolved the session once (for the gate)
		// and injected it into the context. EVERY write leaves the trace
		// of the session that made it.
		if sc, ok := session.ScopeFromContext(ctx); ok {
			ev.SessionID = sc.SessionID
		}
	}
	if ev.ProjectID == "" {
		ev.ProjectID = s.activeProject
	}
	canary := false
	if ev.CanaryPresent {
		canary = true
	}
	_, err := tx.Exec(ctx,
		`INSERT INTO write_audit (table_name, row_id, project_id, actor, session_id, write_path,
		                           content_sha256, canary_present, constitution_id, constitution_ver, notes, session_event, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		ev.TableName, ev.RowID, ev.ProjectID, ev.Actor, ev.SessionID, ev.WritePath,
		ev.ContentSHA256, canary, ev.ConstitutionID, ev.ConstitutionVer, ev.Notes, ev.SessionEvent, ev.CreatedAt)
	return err
}

// runInTx acquires a pgx.Tx and runs fn inside it. On error from fn
// the tx is rolled back; on success it is committed. Caller MUST use
// the pgx.Tx for all SQL operations and MUST call recordWriteTx for
// audit row emission. Used by every Save* method for INV-1 atomicity.
// Mirror of sqlite.runInTx for the postgres driver.
func (s *Store) runInTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(tx); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit tx: %w", err)
	}
	return nil
}

func (s *Store) recordWrite(ctx context.Context, ev audit.WriteEvent, contentHash string) error {
	if ev.CreatedAt == "" {
		ev.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if contentHash != "" && ev.ContentSHA256 == "" {
		ev.ContentSHA256 = contentHash
	}
	if ev.SessionID == "" {
		// SPEC-204: the server resolved the session once (for the gate)
		// and injected it into the context. EVERY write leaves the trace
		// of the session that made it.
		if sc, ok := session.ScopeFromContext(ctx); ok {
			ev.SessionID = sc.SessionID
		}
	}
	if ev.ProjectID == "" {
		ev.ProjectID = s.activeProject
	}
	canary := false
	if ev.CanaryPresent {
		canary = true
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO write_audit (table_name, row_id, project_id, actor, session_id, write_path,
		                           content_sha256, canary_present, constitution_id, constitution_ver, notes, session_event, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		ev.TableName, ev.RowID, ev.ProjectID, ev.Actor, ev.SessionID, ev.WritePath,
		ev.ContentSHA256, canary, ev.ConstitutionID, ev.ConstitutionVer, ev.Notes, ev.SessionEvent, ev.CreatedAt)
	return err
}

func (s *Store) ListWrites(ctx context.Context, f audit.ListFilters) ([]audit.WriteEvent, error) {
	q := `SELECT id, table_name, row_id, COALESCE(project_id, ''), actor, session_id, write_path,
	             content_sha256, canary_present, constitution_id, constitution_ver, notes, COALESCE(session_event, ''), created_at
	      FROM write_audit WHERE 1=1`
	args := []any{}
	if f.ProjectID != "" {
		q += ` AND project_id = $` + intToStr(len(args)+1)
		args = append(args, f.ProjectID)
	}
	if f.Since != "" {
		q += ` AND created_at >= $` + intToStr(len(args)+1)
		args = append(args, f.Since)
	}
	if f.Actor != "" {
		q += ` AND actor = $` + intToStr(len(args)+1)
		args = append(args, f.Actor)
	}
	if f.WritePath != "" {
		q += ` AND write_path = $` + intToStr(len(args)+1)
		args = append(args, f.WritePath)
	}
	if f.SessionID != "" {
		q += ` AND session_id = $` + intToStr(len(args)+1)
		args = append(args, f.SessionID)
	}
	if f.SinceID > 0 {
		q += ` AND id > $` + intToStr(len(args)+1)
		args = append(args, f.SinceID)
	}
	// F47: target table + row_id filters (parity with SQLite impl).
	if f.TableName != "" {
		q += ` AND table_name = $` + intToStr(len(args)+1)
		args = append(args, f.TableName)
	}
	if f.RowID > 0 {
		q += ` AND row_id = $` + intToStr(len(args)+1)
		args = append(args, f.RowID)
	}
	if f.Limit <= 0 {
		f.Limit = 50
	}
	q += ` ORDER BY id DESC LIMIT $` + intToStr(len(args)+1)
	args = append(args, f.Limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []audit.WriteEvent{}
	for rows.Next() {
		var ev audit.WriteEvent
		var notes *string
		var canary bool
		var sessionEvent *string
		if err := rows.Scan(&ev.ID, &ev.TableName, &ev.RowID, &ev.ProjectID, &ev.Actor, &ev.SessionID, &ev.WritePath,
			&ev.ContentSHA256, &canary, &ev.ConstitutionID, &ev.ConstitutionVer, &notes, &sessionEvent, &ev.CreatedAt); err != nil {
			return nil, err
		}
		ev.CanaryPresent = canary
		if notes != nil {
			ev.Notes = *notes
		}
		if sessionEvent != nil {
			ev.SessionEvent = *sessionEvent
		}
		out = append(out, ev)
	}
	return out, nil
}

// ----- sessions -----

func (s *Store) SaveSession(ctx context.Context, wc store.WriteContext, sess *session.Session) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return 0, projErr
	}
	if sess.StartedAt == "" {
		sess.StartedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if sess.Status == "" {
		sess.Status = string(session.StatusOpen)
	}
	if sess.LastHeartbeatAt == "" {
		sess.LastHeartbeatAt = sess.StartedAt
	}
	var id int64
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		// closed_at must be NULL (not empty string) for open/idle sessions
		// to satisfy the v12 CHECK constraint
		// `(status = 'open' AND closed_at IS NULL)`.
		var closedAt any
		if sess.ClosedAt != "" {
			closedAt = sess.ClosedAt
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO sessions (session_id, status, constitution_id, constitution_ver, active_mods,
			                     started_at, closed_at, last_heartbeat_at, parent_session_id,
			                     resurrected_from, notes, operator, project_id, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			 RETURNING id`,
			sess.SessionID, sess.Status, sess.ConstitutionID, sess.ConstitutionVer, sess.ActiveMods,
			sess.StartedAt, closedAt, sess.LastHeartbeatAt, sess.ParentSessionID,
			sess.ResurrectedFrom, sess.Notes, sess.Operator, projectID,
			sess.StartedAt, /* created_at proxy = started_at for new sessions */
		).Scan(&id); err != nil {
			return err
		}
		sess.ID = id
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "sessions",
			RowID:           id,
			Actor:           wc.Actor,
			SessionID:       sess.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       sess.StartedAt,
		}, "")
	})
	return id, err
}

// GetSessionByID returns the session row by id WITHOUT filtering by the
// active project (SPEC-203). Mirror of the SQLite impl.
func (s *Store) GetSessionByID(ctx context.Context, sessionID string) (*session.Session, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	var sess session.Session
	var notes, closedAt, heartbeat, parent, rescFrom sql.NullString
	row := s.pool.QueryRow(ctx,
		`SELECT id, session_id, status, constitution_id, constitution_ver, active_mods,
		        operator, started_at, closed_at, last_heartbeat_at,
		        parent_session_id, resurrected_from, notes
		 FROM sessions WHERE session_id = $1`, sessionID)
	if err := row.Scan(&sess.ID, &sess.SessionID, &sess.Status, &sess.ConstitutionID, &sess.ConstitutionVer, &sess.ActiveMods,
		&sess.Operator, &sess.StartedAt, &closedAt, &heartbeat, &parent, &rescFrom, &notes); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres: get_session_by_id: %w", err)
	}
	if closedAt.Valid {
		sess.ClosedAt = closedAt.String
	}
	if heartbeat.Valid {
		sess.LastHeartbeatAt = heartbeat.String
	}
	if parent.Valid {
		sess.ParentSessionID = parent.String
	}
	if rescFrom.Valid {
		sess.ResurrectedFrom = rescFrom.String
	}
	if notes.Valid {
		sess.Notes = notes.String
	}
	return &sess, nil
}

// GetVLPStateByID returns the vlp_state row by session id, scoped to
// the project that owns the session (SPEC-203 + SPEC-204). Mirror of
// the SQLite impl.
//
// SPEC-204 (M2): this was notImpl, so in postgres the frame source lost
// the ScopeFrame and the DriftFrame — and with them the scope
// validation and the drift check on the write path. The postgres smoke
// test in CI does not exercise the gate, which is why it passed in
// green.
//
// SPEC-204 (A2): vlp_state is UNIQUE(project_id, session_id), so the
// same session_id can live in two projects. The read is scoped to the
// project of the session: otherwise it can return another tenant's
// state into the gate's frames.
func (s *Store) GetVLPStateByID(ctx context.Context, sessionID string) (*store.VLPStateRow, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	projectID, err := s.scopeProject(ctx, sessionID)
	if err != nil {
		return nil, fmt.Errorf("postgres: get_vlp_state_by_id: %w", err)
	}
	if projectID == "" {
		return nil, nil
	}
	var (
		id          int64
		sid         string
		state       int
		lastEvent   *string
		lastVerdict *string
		turnCount   int
		minset      *string
		consID      *string
		consVer     *string
		createdAt   string
		updatedAt   string
		rowProject  string
		openSpecID  int64
	)
	err = s.pool.QueryRow(ctx, `
		SELECT id, session_id, state, last_event, last_verdict, turn_count,
		       minset_current, constitution_id, constitution_ver,
		       created_at, updated_at, project_id, open_spec_id
		FROM vlp_state WHERE session_id = $1 AND project_id = $2`,
		sessionID, projectID).Scan(&id, &sid, &state, &lastEvent, &lastVerdict,
		&turnCount, &minset, &consID, &consVer, &createdAt, &updatedAt, &rowProject, &openSpecID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("postgres: get_vlp_state_by_id: %w", err)
	}
	r := &store.VLPStateRow{
		ID:         id,
		SessionID:  sid,
		State:      state,
		TurnCount:  turnCount,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
		ProjectID:  rowProject,
		OpenSpecID: openSpecID,
	}
	if lastEvent != nil {
		r.LastEvent = *lastEvent
	}
	if lastVerdict != nil {
		r.LastVerdict = *lastVerdict
	}
	if minset != nil {
		r.MinsetCurrent = *minset
	}
	if consID != nil {
		r.ConstitutionID = *consID
	}
	if consVer != nil {
		r.ConstitutionVer = *consVer
	}
	return r, nil
}

func (s *Store) GetSession(ctx context.Context, sessionID string) (*session.Session, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.activeProject // capture before locking
	var sess session.Session
	var closedAt, heartbeat, parent, rescFrom, notes *string
	err := s.pool.QueryRow(ctx,
		`SELECT id, session_id, status, constitution_id, constitution_ver, active_mods,
		        operator, started_at, closed_at, last_heartbeat_at,
		        parent_session_id, resurrected_from, notes
		 FROM sessions WHERE session_id = $1 AND project_id = $2`, sessionID, activeProject).Scan(
		&sess.ID, &sess.SessionID, &sess.Status, &sess.ConstitutionID, &sess.ConstitutionVer, &sess.ActiveMods,
		&sess.Operator, &sess.StartedAt, &closedAt, &heartbeat, &parent, &rescFrom, &notes)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if closedAt != nil {
		sess.ClosedAt = *closedAt
	}
	if heartbeat != nil {
		sess.LastHeartbeatAt = *heartbeat
	}
	if parent != nil {
		sess.ParentSessionID = *parent
	}
	if rescFrom != nil {
		sess.ResurrectedFrom = *rescFrom
	}
	if notes != nil {
		sess.Notes = *notes
	}
	return &sess, nil
}

func (s *Store) CloseSession(ctx context.Context, wc store.WriteContext, sessionID, reason string) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	reasonClose, err := session.ParseCloseReason(reason)
	if err != nil {
		return err
	}
	dest := reasonClose.DestinationStatus()
	sessionEvent := session.SessionEventForReason(reasonClose)
	activeProject := s.activeProject // capture before locking
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions SET status = $1, closed_at = $2
			 WHERE session_id = $3 AND project_id = $4 AND status IN ('open','idle')`,
			string(dest), now, sessionID, activeProject)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return store.ErrNotFound
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "sessions",
			Actor:           wc.Actor,
			SessionID:       sessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    sessionEvent,
			CreatedAt:       now,
		}, "")
	})
}

// SaveHeartbeat refreshes sessions.last_heartbeat_at on an open
// or idle session. (Wave 5E.ii; INV-9.)
func (s *Store) SaveHeartbeat(ctx context.Context, wc store.WriteContext, sessionID string) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	activeProject := s.activeProject // capture before locking
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE sessions SET last_heartbeat_at = $1
			 WHERE session_id = $2 AND project_id = $3 AND status IN ('open','idle')`,
			now, sessionID, activeProject)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return store.ErrNotFound
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "sessions",
			Actor:           wc.Actor,
			SessionID:       sessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "heartbeat",
			CreatedAt:       now,
		}, "")
	})
}

// FindClosedAbortedForActor returns the most-recent closed_aborted
// session for the operator within lookback. (Wave 5E.ii.)
func (s *Store) FindClosedAbortedForActor(ctx context.Context, actor, operator, projectID, lookback string) (*session.Session, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if projectID == "" {
		projectID = s.activeProject
	}
	row := s.pool.QueryRow(ctx,
		`SELECT id, session_id, status, constitution_id, constitution_ver, active_mods,
		        operator, started_at, closed_at, last_heartbeat_at,
		        parent_session_id, resurrected_from, notes
		 FROM sessions
		 WHERE operator = $1 AND project_id = $2 AND status = 'closed_aborted'
		   AND closed_at >= $3
		 ORDER BY closed_at DESC LIMIT 1`,
		operator, projectID, lookback)
	var sess session.Session
	var notes, closedAt, heartbeat, parent, rescFrom sql.NullString
	if err := row.Scan(
		&sess.ID, &sess.SessionID, &sess.Status, &sess.ConstitutionID, &sess.ConstitutionVer, &sess.ActiveMods,
		&sess.Operator, &sess.StartedAt, &closedAt, &heartbeat, &parent, &rescFrom, &notes,
	); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	if closedAt.Valid {
		sess.ClosedAt = closedAt.String
	}
	if heartbeat.Valid {
		sess.LastHeartbeatAt = heartbeat.String
	}
	if parent.Valid {
		sess.ParentSessionID = parent.String
	}
	if rescFrom.Valid {
		sess.ResurrectedFrom = rescFrom.String
	}
	if notes.Valid {
		sess.Notes = notes.String
	}
	return &sess, nil
}

// SaveResurrect creates a new sessions row representing the
// resurrection of a closed_aborted session. (Wave 5E.ii + 5E.iv.b.)
// Returns the newly-created session row (with both ID and
// SessionID populated) so the caller can resume without a follow-up
// read. The INSERT ... RETURNING + write_audit are wrapped in a
// single transaction (atomic).
func (s *Store) SaveResurrect(ctx context.Context, wc store.WriteContext, original *session.Session) (*session.Session, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if original == nil {
		return nil, fmt.Errorf("store: SaveResurrect: original is nil")
	}
	if !session.Status(original.Status).IsResurrectable() && session.Status(original.Status) != session.StatusIdle {
		return nil, fmt.Errorf("store: SaveResurrect: original status %q is not resurrectable", original.Status)
	}
	activeProject := s.activeProject
	now := time.Now().UTC().Format(time.RFC3339Nano)
	rescFrom := original.ResurrectedFrom
	if rescFrom == "" {
		rescFrom = original.SessionID
	}
	newSess := &session.Session{
		SessionID:       session.NewSessionID(),
		Status:          string(session.StatusOpen),
		ConstitutionID:  original.ConstitutionID,
		ConstitutionVer: original.ConstitutionVer,
		ActiveMods:      original.ActiveMods,
		Operator:        original.Operator,
		StartedAt:       now,
		LastHeartbeatAt: now,
		ParentSessionID: original.SessionID,
		ResurrectedFrom: rescFrom,
		Notes:           fmt.Sprintf("resurrect of %s", original.SessionID),
	}
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		var newID int64
		// closed_at must be NULL (not empty string) for open/idle sessions
		// to satisfy the v12 CHECK constraint.
		var closedAt any
		if newSess.ClosedAt != "" {
			closedAt = newSess.ClosedAt
		}
		if err := tx.QueryRow(ctx,
			`INSERT INTO sessions (session_id, status, constitution_id, constitution_ver, active_mods,
			                     started_at, last_heartbeat_at, closed_at, parent_session_id,
			                     resurrected_from, notes, operator, project_id, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			 RETURNING id`,
			newSess.SessionID, newSess.Status, newSess.ConstitutionID, newSess.ConstitutionVer,
			newSess.ActiveMods, newSess.StartedAt, newSess.LastHeartbeatAt,
			closedAt,
			newSess.ParentSessionID, newSess.ResurrectedFrom, newSess.Notes,
			newSess.Operator, activeProject,
			newSess.StartedAt, /* created_at proxy = started_at for resurrected sessions */
		).Scan(&newID); err != nil {
			return err
		}
		newSess.ID = newID
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "sessions",
			Actor:           wc.Actor,
			SessionID:       newSess.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "resurrect",
			CreatedAt:       now,
		}, "")
	})
	if err != nil {
		return nil, err
	}
	return newSess, nil
}

func (s *Store) ListSessions(ctx context.Context, limit int) ([]session.Session, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.activeProject // capture before locking
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, session_id, status, constitution_id, constitution_ver, active_mods,
		        operator, started_at, closed_at, last_heartbeat_at,
		        parent_session_id, resurrected_from, notes
		 FROM sessions WHERE project_id = $1 ORDER BY id DESC LIMIT $2`, activeProject, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []session.Session{}
	for rows.Next() {
		var sess session.Session
		var closedAt, heartbeat, parent, rescFrom, notes *string
		if err := rows.Scan(&sess.ID, &sess.SessionID, &sess.Status, &sess.ConstitutionID, &sess.ConstitutionVer, &sess.ActiveMods,
			&sess.Operator, &sess.StartedAt, &closedAt, &heartbeat, &parent, &rescFrom, &notes); err != nil {
			return nil, err
		}
		if closedAt != nil {
			sess.ClosedAt = *closedAt
		}
		if heartbeat != nil {
			sess.LastHeartbeatAt = *heartbeat
		}
		if parent != nil {
			sess.ParentSessionID = *parent
		}
		if rescFrom != nil {
			sess.ResurrectedFrom = *rescFrom
		}
		if notes != nil {
			sess.Notes = *notes
		}
		out = append(out, sess)
	}
	return out, nil
}

// ListStaleSessions — sweeper query (Wave 5E.iii, INV-9). Returns
// sessions whose last_heartbeat_at is strictly older than cutoff AND
// whose status is in the given set. Mirrors the SQLite impl.
func (s *Store) ListStaleSessions(ctx context.Context, statuses []string, cutoff time.Time, limit int) ([]session.Session, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		return nil, nil
	}
	activeProject := s.activeProject
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, session_id, status, constitution_id, constitution_ver, active_mods,
		        operator, started_at, closed_at, last_heartbeat_at,
		        parent_session_id, resurrected_from, notes
		 FROM sessions
		 WHERE project_id = $1
		   AND status = ANY($2)
		   AND last_heartbeat_at IS NOT NULL
		   AND last_heartbeat_at < $3
		 ORDER BY last_heartbeat_at ASC
		 LIMIT $4`, activeProject, statuses, cutoff.UTC().Format(time.RFC3339Nano), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []session.Session{}
	for rows.Next() {
		var sess session.Session
		var closedAt, heartbeat, parent, rescFrom, notes *string
		if err := rows.Scan(&sess.ID, &sess.SessionID, &sess.Status, &sess.ConstitutionID, &sess.ConstitutionVer, &sess.ActiveMods,
			&sess.Operator, &sess.StartedAt, &closedAt, &heartbeat, &parent, &rescFrom, &notes); err != nil {
			return nil, err
		}
		if closedAt != nil {
			sess.ClosedAt = *closedAt
		}
		if heartbeat != nil {
			sess.LastHeartbeatAt = *heartbeat
		}
		if parent != nil {
			sess.ParentSessionID = *parent
		}
		if rescFrom != nil {
			sess.ResurrectedFrom = *rescFrom
		}
		if notes != nil {
			sess.Notes = *notes
		}
		out = append(out, sess)
	}
	return out, nil
}

// PromoteSessionStatus — postgres mirror of the sqlite impl (Wave 5E.iii,
// INV-9). Same contract: open → idle (sweeper demotes a stale live
// session), idle → open (re-activate after a stray idle). Anything else
// returns ErrInvalidState. Emits write_audit with session_event='promote'.
func (s *Store) PromoteSessionStatus(ctx context.Context, wc store.WriteContext, sessionID, newStatus string) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	activeProject := s.activeProject
	var currentStatus string
	var rowID int64
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`SELECT id, status FROM sessions WHERE session_id = $1 AND project_id = $2`,
			sessionID, activeProject).Scan(&rowID, &currentStatus); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return store.ErrNotFound
			}
			return err
		}
		if !isValidPromote(currentStatus, newStatus) {
			return fmt.Errorf("%w: cannot promote %s -> %s", store.ErrInvalidState, currentStatus, newStatus)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sessions SET status = $1 WHERE session_id = $2 AND project_id = $3`,
			newStatus, sessionID, activeProject); err != nil {
			return err
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "sessions",
			RowID:           rowID,
			Actor:           wc.Actor,
			SessionID:       sessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "promote",
			CreatedAt:       time.Now().UTC().Format(time.RFC3339Nano),
		}, "")
	})
	return err
}

// isValidPromote — mirror of the sqlite impl. See
// internal/store/sqlite/store.go for the rationale; the drivers are
// separate packages so this can't be shared.
func isValidPromote(current, next string) bool {
	switch current {
	case string(session.StatusOpen):
		return next == string(session.StatusIdle)
	case string(session.StatusIdle):
		return next == string(session.StatusOpen)
	}
	return false
}

// ----- research (SaveRun + Recall + research status) -----

func (s *Store) SaveRun(ctx context.Context, wc store.WriteContext, run *research.ResearchRun) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return 0, projErr
	}
	if run.CreatedAt == "" {
		run.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var runID int64
	err = tx.QueryRow(ctx,
		`INSERT INTO research_runs (session_id, query, intent, backend_used, backends_tried,
		                           took_ms, confidence_avg, items_count, errors, created_at, project_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
		 RETURNING id`,
		nullStr(run.SessionID), run.Query, run.Intent, nullStr(run.BackendUsed), jsonMarshal(run.BackendsTried),
		run.TookMs, run.ConfidenceAvg, len(run.Items), jsonMarshal(run.Errors), run.CreatedAt, projectID).Scan(&runID)
	if err != nil {
		return 0, err
	}
	run.ID = runID
	for i := range run.Items {
		item := &run.Items[i]
		if item.CreatedAt == "" {
			item.CreatedAt = run.CreatedAt
		}
		item.RunID = runID
		payload := item.Title + "\x00" + item.Snippet + "\x00" + item.Raw
		if err := s.canary.ValidatePayload(payload); err != nil {
			return 0, err
		}
		hash := safety.HashPayload(payload)
		canaryPresent := !s.canary.Active().IsZero() && s.canary.Active().Match(payload)
		var itemID int64
		err := tx.QueryRow(ctx,
			`INSERT INTO research_items (run_id, title, url, snippet, source, confidence,
			                            freshness_at, lang, raw, actor, write_path, content_sha256, created_at, project_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
			 RETURNING id`,
			runID, item.Title, nullStr(item.URL), nullStr(item.Snippet), item.Source, item.Confidence,
			nullStr(item.FreshnessAt), nullStr(item.Lang), nullStr(item.Raw), wc.Actor, wc.WritePath, hash, item.CreatedAt, projectID).Scan(&itemID)
		if err != nil {
			return 0, err
		}
		item.ID = itemID
		if _, err := tx.Exec(ctx,
			`INSERT INTO write_audit (table_name, row_id, actor, session_id, write_path,
			                           content_sha256, canary_present, constitution_id, constitution_ver, session_event, created_at, project_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
			"research_items", itemID, wc.Actor, run.SessionID, wc.WritePath, hash, canaryPresent, wc.ConstitutionID, wc.ConstitutionVer, wc.SessionEvent, item.CreatedAt, projectID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO write_audit (table_name, row_id, actor, session_id, write_path,
		                           constitution_id, constitution_ver, session_event, created_at, project_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		"research_runs", runID, wc.Actor, run.SessionID, wc.WritePath, wc.ConstitutionID, wc.ConstitutionVer, wc.SessionEvent, run.CreatedAt, projectID); err != nil {
		return 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return runID, nil
}

func (s *Store) GetRun(ctx context.Context, id int64) (*research.ResearchRun, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.activeProject // capture before locking
	var run research.ResearchRun
	var btJSON, errsJSON, sessionID, backendUsed *string
	err := s.pool.QueryRow(ctx,
		`SELECT id, session_id, query, intent, backend_used, backends_tried,
		        took_ms, confidence_avg, errors, created_at
		 FROM research_runs WHERE id = $1 AND project_id = $2`, id, activeProject).Scan(
		&run.ID, &sessionID, &run.Query, &run.Intent, &backendUsed, &btJSON,
		&run.TookMs, &run.ConfidenceAvg, &errsJSON, &run.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if sessionID != nil {
		run.SessionID = *sessionID
	}
	if backendUsed != nil {
		run.BackendUsed = *backendUsed
	}
	if btJSON != nil {
		_ = jsonUnmarshal([]byte(*btJSON), &run.BackendsTried)
	}
	if errsJSON != nil {
		_ = jsonUnmarshal([]byte(*errsJSON), &run.Errors)
	}
	return &run, nil
}

func (s *Store) ListRuns(ctx context.Context, intent string, limit int) ([]research.ResearchRun, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.activeProject // capture before locking
	if limit <= 0 {
		limit = 50
	}
	q := `SELECT id, session_id, query, intent, backend_used, backends_tried,
	             took_ms, confidence_avg, errors, created_at
	      FROM research_runs WHERE project_id = $1`
	args := []any{activeProject}
	if intent != "" {
		q += ` AND intent = $` + intToStr(len(args)+1)
		args = append(args, intent)
	}
	q += ` ORDER BY id DESC LIMIT $` + intToStr(len(args)+1)
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []research.ResearchRun{}
	for rows.Next() {
		var run research.ResearchRun
		var btJSON, errsJSON, sessionID, backendUsed *string
		if err := rows.Scan(&run.ID, &sessionID, &run.Query, &run.Intent, &backendUsed, &btJSON,
			&run.TookMs, &run.ConfidenceAvg, &errsJSON, &run.CreatedAt); err != nil {
			return nil, err
		}
		if sessionID != nil {
			run.SessionID = *sessionID
		}
		if backendUsed != nil {
			run.BackendUsed = *backendUsed
		}
		if btJSON != nil {
			_ = jsonUnmarshal([]byte(*btJSON), &run.BackendsTried)
		}
		if errsJSON != nil {
			_ = jsonUnmarshal([]byte(*errsJSON), &run.Errors)
		}
		out = append(out, run)
	}
	return out, nil
}

func (s *Store) Recall(ctx context.Context, opts research.RecallOptions) ([]research.Item, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.activeProject // capture before locking
	if opts.Limit <= 0 {
		opts.Limit = 20
	}
	q := strings.TrimSpace(opts.Query)
	if q == "" {
		return nil, nil
	}
	like := "%" + strings.ToLower(q) + "%"
	sqlStr := `SELECT i.id, i.run_id, i.title, i.url, i.snippet, i.source,
	                  i.confidence, i.freshness_at, i.lang, i.raw, i.created_at
	           FROM research_items i
	           JOIN research_runs r ON r.id = i.run_id
	           WHERE i.project_id = $1 AND r.project_id = $1
	             AND (LOWER(i.title) LIKE $2 OR LOWER(i.snippet) LIKE $2 OR LOWER(i.source) LIKE $2)`
	args := []any{activeProject, like}
	if opts.Intent != "" {
		args = append(args, opts.Intent)
		sqlStr += ` AND r.intent = $` + intToStr(len(args))
	}
	if opts.Source != "" {
		args = append(args, opts.Source)
		sqlStr += ` AND i.source = $` + intToStr(len(args))
	}
	if opts.SessionScope == research.SessionScopeSelf && opts.SessionID != "" {
		args = append(args, opts.SessionID)
		sqlStr += ` AND r.session_id = $` + intToStr(len(args))
	}
	args = append(args, opts.Limit)
	sqlStr += ` ORDER BY i.id DESC LIMIT $` + intToStr(len(args))
	rows, err := s.pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []research.Item{}
	for rows.Next() {
		var it research.Item
		var urlNS, snippetNS, freshNS, langNS, rawNS, createdNS *string
		var conf *float32
		if err := rows.Scan(&it.ID, &it.RunID, &it.Title, &urlNS, &snippetNS, &it.Source,
			&conf, &freshNS, &langNS, &rawNS, &createdNS); err != nil {
			return nil, err
		}
		if urlNS != nil {
			it.URL = *urlNS
		}
		if snippetNS != nil {
			it.Snippet = *snippetNS
		}
		if conf != nil {
			it.Confidence = *conf
		}
		if freshNS != nil {
			it.FreshnessAt = *freshNS
		}
		if langNS != nil {
			it.Lang = *langNS
		}
		if rawNS != nil {
			it.Raw = *rawNS
		}
		if createdNS != nil {
			it.CreatedAt = *createdNS
		}
		out = append(out, it)
	}
	return out, nil
}

func (s *Store) ListItems(ctx context.Context, runID int64, source string, limit int) ([]research.Item, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.activeProject // capture before locking
	if limit <= 0 {
		limit = 50
	}
	q := `SELECT id, run_id, title, url, snippet, source, confidence,
	             freshness_at, lang, raw, created_at
	      FROM research_items WHERE project_id = $1`
	args := []any{activeProject}
	if runID > 0 {
		args = append(args, runID)
		q += ` AND run_id = $` + intToStr(len(args))
	}
	if source != "" {
		args = append(args, source)
		q += ` AND source = $` + intToStr(len(args))
	}
	args = append(args, limit)
	q += ` ORDER BY id DESC LIMIT $` + intToStr(len(args))
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []research.Item{}
	for rows.Next() {
		var it research.Item
		var urlNS, snippetNS, freshNS, langNS, rawNS *string
		var conf *float32
		if err := rows.Scan(&it.ID, &it.RunID, &it.Title, &urlNS, &snippetNS, &it.Source,
			&conf, &freshNS, &langNS, &rawNS, &it.CreatedAt); err != nil {
			return nil, err
		}
		if urlNS != nil {
			it.URL = *urlNS
		}
		if snippetNS != nil {
			it.Snippet = *snippetNS
		}
		if conf != nil {
			it.Confidence = *conf
		}
		if freshNS != nil {
			it.FreshnessAt = *freshNS
		}
		if langNS != nil {
			it.Lang = *langNS
		}
		if rawNS != nil {
			it.Raw = *rawNS
		}
		out = append(out, it)
	}
	return out, nil
}

// CountItemsForProject — Wave 5E.v. Mirror of the sqlite impl.
// Replaces the SessionClose N+1 query with a single indexed COUNT.
// See internal/store/sqlite/store.go for the rationale.
func (s *Store) CountItemsForProject(ctx context.Context, projectID string) (int, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	activeProject := s.activeProject
	if projectID == "" {
		projectID = activeProject
	}
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM research_items WHERE project_id = $1`,
		projectID).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, nil
}

// CountRunsForProject — Wave 5E.v. Mirror of the sqlite impl.
func (s *Store) CountRunsForProject(ctx context.Context, projectID string) (int, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	activeProject := s.activeProject
	if projectID == "" {
		projectID = activeProject
	}
	var n int
	err := s.pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM research_runs WHERE project_id = $1`,
		projectID).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n, nil
}

func (s *Store) LinkResearch(ctx context.Context, wc store.WriteContext, link *research.Link) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return projErr
	}
	if link.CreatedAt == "" {
		link.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		var id int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO research_links (research_item_id, target_type, target_id, note, source, confidence, created_at, project_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			 RETURNING id`,
			link.ResearchItemID, link.TargetType, link.TargetID, nullStr(link.Note), nullStr(link.Source), link.Confidence, link.CreatedAt, projectID,
		).Scan(&id); err != nil {
			return err
		}
		link.ID = id
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "research_links",
			RowID:           id,
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       link.CreatedAt,
		}, "")
	})
}

// ResearchStatus is GLOBAL by design — same rationale as Store.Stats
// (operator observability; aggregate counts; no project filter). See
// spec 171 T4g / T5.
func (s *Store) ResearchStatus(ctx context.Context) (*research.Status, error) {
	st := &research.Status{IntentHistogram: map[string]int{}, SourceHistogram: map[string]int{}}
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM research_runs`).Scan(&st.RunsTotal); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM research_items`).Scan(&st.ItemsTotal); err != nil {
		return nil, err
	}
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM research_links`).Scan(&st.LinksTotal); err != nil {
		return nil, err
	}
	return st, nil
}

// ----- stubs (same shape as SQLite) -----

func (s *Store) SaveSpec(ctx context.Context, wc store.WriteContext, sp *vibeflow.Spec) (int64, error) {
	return 0, notImpl("SaveSpec")
}
func (s *Store) GetSpec(ctx context.Context, id int64) (*vibeflow.Spec, error) {
	return nil, notImpl("GetSpec")
}
func (s *Store) UpdateSpec(ctx context.Context, wc store.WriteContext, id int64, sp *vibeflow.Spec) error {
	return notImpl("UpdateSpec")
}
func (s *Store) DeleteSpec(ctx context.Context, wc store.WriteContext, id int64) error {
	return notImpl("DeleteSpec")
}
func (s *Store) ListSpecs(ctx context.Context, f vibeflow.SpecListFilters) ([]vibeflow.Spec, error) {
	return nil, notImpl("ListSpecs")
}

// SPEC-194: the plan. Same posture as the spec methods above —
// the Postgres driver is configured-but-unused on this host (the
// production store is SQLite), so these are stubs that keep the
// interface satisfied.
//
// They are NOT half-implementations on purpose: a method that stored
// the plan but did not charge the budget atomically would be worse
// than one that refuses, because the caller would believe the budget
// was enforced. notImpl says "this driver does not do plans", which
// is TRUE.
//
// The migration that adds the columns (v35, plan_columns) IS present
// in this driver, so porting the four methods is a mechanical port of
// the SQLite ones with the usual dialect differences ($1 placeholders,
// pgx.Tx, TIMESTAMP WITH TIME ZONE).
func (s *Store) SavePlan(ctx context.Context, wc store.WriteContext, specID int64, row *vibeflow.PlanRow) error {
	return notImpl("SavePlan")
}
func (s *Store) GetPlan(ctx context.Context, specID int64) (*vibeflow.PlanRow, error) {
	return nil, notImpl("GetPlan")
}
func (s *Store) GetOpenPlan(ctx context.Context, sessionID string) (*vibeflow.PlanRow, error) {
	return nil, notImpl("GetOpenPlan")
}
func (s *Store) ChargePlanCall(ctx context.Context, wc store.WriteContext, specID int64, judgeCall bool) (*vibeflow.PlanRow, error) {
	return nil, notImpl("ChargePlanCall")
}
func (s *Store) SaveBrandGuide(ctx context.Context, wc store.WriteContext, b *vibeflow.BrandGuide) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return projErr
	}
	if b.CreatedAt == "" {
		b.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	b.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		// ON CONFLICT on (project_id, brand_id) — UNIQUE constraint
		// created by migration v34 (mirrors SQLite v7 project_namespace
		// + spec 171 T4f: brand_id reusable across projects).
		_, err := tx.Exec(ctx,
			`INSERT INTO vibe_brands (brand_id, voice_json, visual_json, narrative_json,
			                          compliance_json, created_at, updated_at, project_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			 ON CONFLICT (project_id, brand_id) DO UPDATE SET
			   voice_json = EXCLUDED.voice_json,
			   visual_json = EXCLUDED.visual_json,
			   narrative_json = EXCLUDED.narrative_json,
			   compliance_json = EXCLUDED.compliance_json,
			   updated_at = EXCLUDED.updated_at`,
			b.BrandID, nullStr(b.Voice), nullStr(b.Visual), nullStr(b.Narrative), nullStr(b.Compliance),
			b.CreatedAt, b.UpdatedAt, projectID)
		if err != nil {
			return err
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vibe_brands",
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       b.UpdatedAt,
			Notes:           "brand_id=" + b.BrandID + " project_id=" + projectID,
		}, "")
	})
}

func (s *Store) GetBrandGuide(ctx context.Context, brandID string) (*vibeflow.BrandGuide, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.ActiveProject()
	var b vibeflow.BrandGuide
	var voice, visual, narrative, compliance, updatedAt *string
	err := s.pool.QueryRow(ctx,
		`SELECT brand_id, COALESCE(voice_json, ''), COALESCE(visual_json, ''),
		        COALESCE(narrative_json, ''), COALESCE(compliance_json, ''),
		        created_at, COALESCE(updated_at, '')
		   FROM vibe_brands
		  WHERE brand_id = $1 AND project_id = $2`, brandID, activeProject).Scan(
		&b.BrandID, &voice, &visual, &narrative, &compliance, &b.CreatedAt, &updatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if voice != nil {
		b.Voice = *voice
	}
	if visual != nil {
		b.Visual = *visual
	}
	if narrative != nil {
		b.Narrative = *narrative
	}
	if compliance != nil {
		b.Compliance = *compliance
	}
	if updatedAt != nil {
		b.UpdatedAt = *updatedAt
	}
	return &b, nil
}

func (s *Store) DeleteBrandGuide(ctx context.Context, wc store.WriteContext, brandID string) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	activeProject := s.ActiveProject()
	// Path-safety: reject brand_id with characters that could escape
	// into other SQL or filesystem paths (mirror of sqlite/store.go:1891).
	if strings.ContainsAny(brandID, "/\\\x00\n\r") {
		return fmt.Errorf("%w: brand_id contains invalid characters", store.ErrInvalidArgument)
	}
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		res, err := tx.Exec(ctx,
			`DELETE FROM vibe_brands WHERE brand_id = $1 AND project_id = $2`,
			brandID, activeProject)
		if err != nil {
			return err
		}
		if n := res.RowsAffected(); n == 0 {
			return store.ErrNotFound
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vibe_brands",
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       time.Now().UTC().Format(time.RFC3339Nano),
			Notes:           "brand_id=" + brandID + " project_id=" + activeProject,
		}, "")
	})
}

func (s *Store) ListBrandGuides(ctx context.Context, limit int) ([]vibeflow.BrandGuide, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.ActiveProject()
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx,
		`SELECT brand_id, COALESCE(voice_json, ''), COALESCE(visual_json, ''),
		        COALESCE(narrative_json, ''), COALESCE(compliance_json, ''),
		        created_at, COALESCE(updated_at, '')
		   FROM vibe_brands
		  WHERE project_id = $1
		  ORDER BY updated_at DESC, brand_id ASC
		  LIMIT $2`, activeProject, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []vibeflow.BrandGuide{}
	for rows.Next() {
		var b vibeflow.BrandGuide
		var voice, visual, narrative, compliance, updatedAt *string
		if err := rows.Scan(&b.BrandID, &voice, &visual, &narrative, &compliance, &b.CreatedAt, &updatedAt); err != nil {
			return nil, err
		}
		if voice != nil {
			b.Voice = *voice
		}
		if visual != nil {
			b.Visual = *visual
		}
		if narrative != nil {
			b.Narrative = *narrative
		}
		if compliance != nil {
			b.Compliance = *compliance
		}
		if updatedAt != nil {
			b.UpdatedAt = *updatedAt
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (s *Store) SaveComplianceRule(ctx context.Context, wc store.WriteContext, r *vibeflow.ComplianceRule) error {
	return notImpl("SaveComplianceRule")
}
func (s *Store) GetComplianceRule(ctx context.Context, jurisdiction string) (*vibeflow.ComplianceRule, error) {
	return nil, notImpl("GetComplianceRule")
}
func (s *Store) ListComplianceRules(ctx context.Context, limit int) ([]vibeflow.ComplianceRule, error) {
	return nil, notImpl("ListComplianceRules")
}
func (s *Store) SaveArtifact(ctx context.Context, wc store.WriteContext, a *vibeflow.Artifact) (int64, error) {
	return 0, notImpl("SaveArtifact")
}
func (s *Store) GetArtifact(ctx context.Context, id int64) (*vibeflow.Artifact, error) {
	return nil, notImpl("GetArtifact")
}
func (s *Store) UpdateArtifact(ctx context.Context, wc store.WriteContext, id int64, u *vibeflow.ArtifactUpdate) error {
	return notImpl("UpdateArtifact")
}
func (s *Store) DeleteArtifact(ctx context.Context, wc store.WriteContext, id int64) error {
	return notImpl("DeleteArtifact")
}
func (s *Store) ListArtifacts(ctx context.Context, f vibeflow.ArtifactListFilters) ([]vibeflow.Artifact, error) {
	return nil, notImpl("ListArtifacts")
}
func (s *Store) SetArtifactValidation(ctx context.Context, wc store.WriteContext, id int64, status string) error {
	return notImpl("SetArtifactValidation")
}
func (s *Store) SaveDriftReport(ctx context.Context, wc store.WriteContext, d *vibeflow.DriftReport) (int64, error) {
	return 0, notImpl("SaveDriftReport")
}
func (s *Store) VerifyDriftChain(ctx context.Context, wc store.WriteContext) (merkle.VerifyResult, error) {
	return merkle.VerifyResult{}, notImpl("VerifyDriftChain")
}
func (s *Store) UpdateDriftReportVerdict(ctx context.Context, wc store.WriteContext, driftID int64, verdict, judgeReasoning string) error {
	return notImpl("UpdateDriftReportVerdict")
}
func (s *Store) LatestDriftForArtifact(ctx context.Context, artifactID int64) (*vibeflow.DriftReport, error) {
	return nil, notImpl("LatestDriftForArtifact")
}
func (s *Store) ListDriftReports(ctx context.Context, artifactID int64, verdict string, limit int) ([]vibeflow.DriftReport, error) {
	return nil, notImpl("ListDriftReports")
}
func (s *Store) SaveSDDEvaluation(ctx context.Context, wc store.WriteContext, e *ssd.SDDEvaluation) (int64, error) {
	return 0, notImpl("SaveSDDEvaluation")
}
func (s *Store) LatestSDDEvaluation(ctx context.Context, evalType, targetType, targetID string) (*ssd.SDDEvaluation, error) {
	return nil, notImpl("LatestSDDEvaluation")
}
func (s *Store) ListSDDEvaluations(ctx context.Context, f ssd.ListFilters) ([]ssd.SDDEvaluation, error) {
	return nil, notImpl("ListSDDEvaluations")
}
func (s *Store) SaveConstitution(ctx context.Context, wc store.WriteContext, c *constitution.Constitution) error {
	if c.CreatedAt == "" {
		c.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	if c.ActivatedAt == "" {
		c.ActivatedAt = c.CreatedAt
	}
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO constitutions (constitution_id, version, label, source, file_path,
			                           parsed_json, sha256, enabled, created_at, activated_at,
			                           last_verified_at, last_verified_sha256)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, NULL, NULL)
			 ON CONFLICT (constitution_id, version) DO UPDATE SET
			   label = EXCLUDED.label,
			   source = EXCLUDED.source,
			   file_path = EXCLUDED.file_path,
			   parsed_json = EXCLUDED.parsed_json,
			   sha256 = EXCLUDED.sha256,
			   enabled = EXCLUDED.enabled,
			   activated_at = EXCLUDED.activated_at`,
			c.ConstitutionID, c.Version, nullStr(c.Label), c.Source, c.FilePath,
			c.ParsedJSON, c.SHA256, c.Enabled, c.CreatedAt, c.ActivatedAt)
		if err != nil {
			return err
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "constitutions",
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  c.ConstitutionID,
			ConstitutionVer: c.Version,
			CreatedAt:       c.CreatedAt,
			Notes:           "constitution_id=" + c.ConstitutionID + "@" + c.Version + " (global)",
		}, "")
	})
}

func (s *Store) GetConstitution(ctx context.Context, constitutionID, version string) (*constitution.Constitution, error) {
	// Empty version = "latest enabled". Mirror of sqlite/store.go:2896
	// (DARK-MEM-019): without this branch the WHERE version='' never
	// matches and ActiveConstitution falls through to defaults.
	var query string
	var args []any
	if version == "" {
		query = `SELECT id, constitution_id, version, COALESCE(label, ''),
		                source, file_path, parsed_json, sha256,
		                enabled, created_at, COALESCE(activated_at, '')
		           FROM constitutions
		          WHERE constitution_id = $1 AND enabled = TRUE
		          ORDER BY activated_at DESC NULLS LAST, version DESC
		          LIMIT 1`
		args = []any{constitutionID}
	} else {
		query = `SELECT id, constitution_id, version, COALESCE(label, ''),
		                source, file_path, parsed_json, sha256,
		                enabled, created_at, COALESCE(activated_at, '')
		           FROM constitutions
		          WHERE constitution_id = $1 AND version = $2`
		args = []any{constitutionID, version}
	}
	var c constitution.Constitution
	err := s.pool.QueryRow(ctx, query, args...).Scan(
		&c.ID, &c.ConstitutionID, &c.Version, &c.Label, &c.Source, &c.FilePath,
		&c.ParsedJSON, &c.SHA256, &c.Enabled, &c.CreatedAt, &c.ActivatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &c, nil
}

func (s *Store) ListConstitutions(ctx context.Context, limit int) ([]constitution.Constitution, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, constitution_id, version, COALESCE(label, ''),
		        source, file_path, parsed_json, sha256,
		        enabled, created_at, COALESCE(activated_at, '')
		   FROM constitutions
		  ORDER BY activated_at DESC NULLS LAST, version DESC
		  LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []constitution.Constitution{}
	for rows.Next() {
		var c constitution.Constitution
		if err := rows.Scan(&c.ID, &c.ConstitutionID, &c.Version, &c.Label, &c.Source, &c.FilePath,
			&c.ParsedJSON, &c.SHA256, &c.Enabled, &c.CreatedAt, &c.ActivatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *Store) VerifyConstitutionHash(ctx context.Context, constitutionID, sha256Hash string) (bool, error) {
	var stored *string
	err := s.pool.QueryRow(ctx,
		`SELECT sha256 FROM constitutions WHERE constitution_id = $1 ORDER BY version DESC LIMIT 1`, constitutionID).Scan(&stored)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if stored == nil {
		return false, nil
	}
	return *stored == sha256Hash, nil
}
func (s *Store) SaveMod(ctx context.Context, wc store.WriteContext, m *mods.Mod) error {
	if m.CreatedAt == "" {
		m.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	m.UpdatedAt = now
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO mods (mod_id, name, version, source, manifest_json, sha256,
			                 risk_class, target_scope, requires_tor, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			 ON CONFLICT (mod_id) DO UPDATE SET
			   name = EXCLUDED.name,
			   version = EXCLUDED.version,
			   source = EXCLUDED.source,
			   manifest_json = EXCLUDED.manifest_json,
			   sha256 = EXCLUDED.sha256,
			   risk_class = EXCLUDED.risk_class,
			   target_scope = EXCLUDED.target_scope,
			   requires_tor = EXCLUDED.requires_tor,
			   updated_at = EXCLUDED.updated_at`,
			m.ModID, m.Name, m.Version, m.Source, m.ManifestJSON, m.SHA256,
			nullStr(m.RiskClass), nullStr(m.TargetScope), m.RequiresTor, m.CreatedAt, m.UpdatedAt)
		if err != nil {
			return err
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "mods",
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       m.UpdatedAt,
			Notes:           "mod_id=" + m.ModID + " (global catalog)",
		}, "")
	})
}

func (s *Store) GetMod(ctx context.Context, modID string) (*mods.Mod, error) {
	// mods catalog is global (spec 171 T4f). Same shape as sqlite/store.go:3056
	// but no project filter — mods are reusable across projects.
	var m mods.Mod
	var riskClass, targetScope, updatedAt *string
	err := s.pool.QueryRow(ctx,
		`SELECT id, mod_id, name, version, source, manifest_json, sha256,
		        COALESCE(risk_class, ''), COALESCE(target_scope, ''),
		        requires_tor, created_at, COALESCE(updated_at, '')
		   FROM mods WHERE mod_id = $1`, modID).Scan(
		&m.ID, &m.ModID, &m.Name, &m.Version, &m.Source, &m.ManifestJSON, &m.SHA256,
		&riskClass, &targetScope, &m.RequiresTor, &m.CreatedAt, &updatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if riskClass != nil {
		m.RiskClass = *riskClass
	}
	if targetScope != nil {
		m.TargetScope = *targetScope
	}
	if updatedAt != nil {
		m.UpdatedAt = *updatedAt
	}
	return &m, nil
}

func (s *Store) ListMods(ctx context.Context, limit int) ([]mods.Mod, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, mod_id, name, version, source, manifest_json, sha256,
		        COALESCE(risk_class, ''), COALESCE(target_scope, ''),
		        requires_tor, created_at, COALESCE(updated_at, '')
		   FROM mods
		  ORDER BY updated_at DESC, mod_id ASC
		  LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []mods.Mod{}
	for rows.Next() {
		var m mods.Mod
		var riskClass, targetScope, updatedAt *string
		if err := rows.Scan(&m.ID, &m.ModID, &m.Name, &m.Version, &m.Source, &m.ManifestJSON, &m.SHA256,
			&riskClass, &targetScope, &m.RequiresTor, &m.CreatedAt, &updatedAt); err != nil {
			return nil, err
		}
		if riskClass != nil {
			m.RiskClass = *riskClass
		}
		if targetScope != nil {
			m.TargetScope = *targetScope
		}
		if updatedAt != nil {
			m.UpdatedAt = *updatedAt
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) RecordModLoad(ctx context.Context, wc store.WriteContext, load *mods.ModLoad) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	projectID := s.activeProject
	if load.LoadedAt == "" {
		load.LoadedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	var id int64
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		// project_id column added in migration v7 (idempotent via IF
		// NOT EXISTS). Default 'default' matches the column default.
		var insertedID int64
		err := tx.QueryRow(ctx,
			`INSERT INTO mod_loads (mod_id, session_id, loaded_at, duration_ms,
			                       capabilities_count, error, constitution_id, project_id)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			 RETURNING id`,
			load.ModID, nullStr(load.SessionID), load.LoadedAt, load.DurationMs,
			load.CapabilitiesCount, nullStr(load.Error), nullStr(load.ConstitutionID), projectID).Scan(&insertedID)
		if err != nil {
			return err
		}
		id = insertedID
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "mod_loads",
			RowID:           insertedID,
			Actor:           wc.Actor,
			SessionID:       load.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  load.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       load.LoadedAt,
			Notes:           "mod_id=" + load.ModID + " project_id=" + projectID,
		}, "")
	})
	return id, err
}

func (s *Store) ListModLoads(ctx context.Context, modID string, limit int) ([]mods.ModLoad, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.ActiveProject()
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, mod_id, COALESCE(session_id, ''), loaded_at, duration_ms,
		        capabilities_count, COALESCE(error, ''), COALESCE(constitution_id, '')
		   FROM mod_loads
		  WHERE mod_id = $1 AND project_id = $2
		  ORDER BY loaded_at DESC
		  LIMIT $3`, modID, activeProject, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []mods.ModLoad{}
	for rows.Next() {
		var ml mods.ModLoad
		if err := rows.Scan(&ml.ID, &ml.ModID, &ml.SessionID, &ml.LoadedAt, &ml.DurationMs,
			&ml.CapabilitiesCount, &ml.Error, &ml.ConstitutionID); err != nil {
			return nil, err
		}
		out = append(out, ml)
	}
	return out, rows.Err()
}
func (s *Store) Vacuum(ctx context.Context, policy store.VacuumPolicy) (store.VacuumStats, error) {
	stats := store.VacuumStats{Duration: time.Now().UTC().Format(time.RFC3339Nano)}
	if !policy.DryRun {
		// VACUUM is sqlite-specific; postgres uses VACUUM FULL or REINDEX.
		// The exact statement is exposed by the admin tool, not hard-coded here.
		if _, err := s.pool.Exec(ctx, `VACUUM`); err != nil {
			return stats, err
		}
	}
	return stats, nil
}

// ----- projects (INV-7) -----

func (s *Store) CreateProject(ctx context.Context, p *project.Project) error {
	if p == nil || p.ProjectID == "" || p.DisplayName == "" {
		return fmt.Errorf("%w: project_id and display_name required", store.ErrInvalidArgument)
	}
	if err := p.NLIConfig.Validate(); err != nil && !errors.Is(err, project.ErrNLIConfigInvalid) {
		return fmt.Errorf("%w: %v", store.ErrInvalidArgument, err)
	}
	if p.CreatedAt == "" {
		p.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	// v2.4.1: default_agent_id added (column from migration v20).
	// NULLIF($10, '') maps empty string -> NULL so the COALESCE
	// below preserves the existing value on idempotent re-create.
	defaultAgent := p.DefaultAgentID
	// v2.20.0 T07: nli_config_json (migration v28). NULLIF($11, '')
	// mirrors the default_agent_id pattern — empty string means
	// "don't change" on idempotent replay.
	var nliJSON any
	if p.NLIConfig != nil && p.NLIConfig.Enabled {
		b, err := json.Marshal(p.NLIConfig)
		if err != nil {
			return fmt.Errorf("%w: nli_config_json marshal: %v", store.ErrInvalidArgument, err)
		}
		nliJSON = string(b)
	} else {
		nliJSON = ""
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO projects (project_id, display_name, description, constitution_id, constitution_ver, created_at, archived_at, parent_project_id, drift_strictness, default_agent_id, nli_config_json)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NULLIF($10, ''), NULLIF($11, ''))
		 ON CONFLICT(project_id) DO UPDATE SET
		   display_name = EXCLUDED.display_name,
		   description = EXCLUDED.description,
		   constitution_id = EXCLUDED.constitution_id,
		   constitution_ver = EXCLUDED.constitution_ver,
		   parent_project_id = EXCLUDED.parent_project_id,
		   drift_strictness = EXCLUDED.drift_strictness,
		   default_agent_id = COALESCE(EXCLUDED.default_agent_id, projects.default_agent_id),
		   nli_config_json = COALESCE(NULLIF(EXCLUDED.nli_config_json, ''), projects.nli_config_json),
		   archived_at = NULL`,
		p.ProjectID, p.DisplayName, p.Description, p.ConstitutionID, p.ConstitutionVer,
		p.CreatedAt, p.ArchivedAt, p.ParentProjectID, driftStrictnessOrDefault(p.DriftStrictness), defaultAgent, nliJSON)
	if err != nil {
		return err
	}
	// Seed a 'default' project if first project.
	if p.ProjectID != "default" {
		var n int
		_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM projects WHERE project_id = 'default'`).Scan(&n)
		if n == 0 {
			_, _ = s.pool.Exec(ctx,
				`INSERT INTO projects (project_id, display_name, created_at) VALUES ('default', 'Default Project', $1)
				 ON CONFLICT(project_id) DO NOTHING`,
				time.Now().UTC().Format(time.RFC3339Nano))
		}
	}
	return nil
}

// GetProject returns the project with NLIConfig auth tokens redacted.
// See store.Store.GetProject for why the store is the redaction boundary.
func (s *Store) GetProject(ctx context.Context, projectID string) (*project.Project, error) {
	p, err := s.GetProjectRaw(ctx, projectID)
	if err != nil || p == nil {
		return p, err
	}
	p.NLIConfig = p.NLIConfig.Redacted()
	return p, nil
}

// GetProjectRaw returns the project with auth tokens intact.
// Sealed exception -- see store.Store.GetProjectRaw.
func (s *Store) GetProjectRaw(ctx context.Context, projectID string) (*project.Project, error) {
	var p project.Project
	var desc, consID, consVer, archived, parent, drift, defaultAgent, nliJSON *string
	err := s.pool.QueryRow(ctx,
		`SELECT id, project_id, display_name, description, constitution_id, constitution_ver, created_at, archived_at, parent_project_id, drift_strictness, default_agent_id, nli_config_json
		 FROM projects WHERE project_id = $1`, projectID).Scan(
		&p.ID, &p.ProjectID, &p.DisplayName, &desc, &consID, &consVer, &p.CreatedAt, &archived, &parent, &drift, &defaultAgent, &nliJSON)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	if desc != nil {
		p.Description = *desc
	}
	if consID != nil {
		p.ConstitutionID = *consID
	}
	if consVer != nil {
		p.ConstitutionVer = *consVer
	}
	if archived != nil {
		p.ArchivedAt = *archived
	}
	if parent != nil {
		p.ParentProjectID = *parent
	}
	if drift != nil {
		p.DriftStrictness = *drift
	}
	if defaultAgent != nil {
		p.DefaultAgentID = *defaultAgent
	}
	// T-405 (v4.0.0-alpha.27-pre-1): parse nli_config_json. Parse failures
	// are logged + treated as no-config (graceful degradation). AuthToken
	// is RETAINED on read — internal callers (orchestration NLIProvider
	// build, llm_provider_probe) need the bearer. Tool result paths
	// MUST call NLIConfig.Redacted() themselves before serializing.
	if nliJSON != nil && *nliJSON != "" {
		var cfg project.NLIConfig
		if err := json.Unmarshal([]byte(*nliJSON), &cfg); err != nil {
			fmt.Fprintf(os.Stderr, "dark-memory: projects[%s].nli_config_json parse failed: %v\n", projectID, err)
		} else {
			// GetProjectRaw: the credential is returned on purpose.
			// See store.Store.GetProjectRaw for the allowed call sites.
			p.NLIConfig = &cfg
		}
	}
	return &p, nil
}

func (s *Store) ListProjects(ctx context.Context, limit int) ([]project.Project, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.pool.Query(ctx,
		`SELECT id, project_id, display_name, description, constitution_id, constitution_ver, created_at, archived_at, parent_project_id, drift_strictness, default_agent_id, nli_config_json
		 FROM projects
		 WHERE archived_at IS NULL
		 ORDER BY created_at DESC, project_id ASC
		 LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []project.Project{}
	for rows.Next() {
		var p project.Project
		var desc, consID, consVer, archived, parent, drift, defaultAgent, nliJSON *string
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.DisplayName, &desc, &consID, &consVer, &p.CreatedAt, &archived, &parent, &drift, &defaultAgent, &nliJSON); err != nil {
			return nil, err
		}
		if desc != nil {
			p.Description = *desc
		}
		if consID != nil {
			p.ConstitutionID = *consID
		}
		if consVer != nil {
			p.ConstitutionVer = *consVer
		}
		if archived != nil {
			p.ArchivedAt = *archived
		}
		if parent != nil {
			p.ParentProjectID = *parent
		}
		if drift != nil {
			p.DriftStrictness = *drift
		}
		if defaultAgent != nil {
			p.DefaultAgentID = *defaultAgent
		}
		// T-405 (v4.0.0-alpha.27-pre-1): see GetProject above. ListProjects
		// returns full NLIConfig (with token); tool layer redacts at
		// the result boundary.
		if nliJSON != nil && *nliJSON != "" {
			var cfg project.NLIConfig
			if err := json.Unmarshal([]byte(*nliJSON), &cfg); err != nil {
				fmt.Fprintf(os.Stderr, "dark-memory: projects[%s].nli_config_json parse failed: %v\n", p.ProjectID, err)
			} else {
				// Phase 21 (operator decision, option C): redact in the
				// store. See the sqlite twin for why the old comment
				// ("project_list etc. redact at the result boundary") was
				// false: no such tool exists.
				p.NLIConfig = cfg.Redacted()
			}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) ArchiveProject(ctx context.Context, projectID string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tag, err := s.pool.Exec(ctx,
		`UPDATE projects SET archived_at = COALESCE(archived_at, $1) WHERE project_id = $2`, now, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return store.ErrNotFound
	}
	return nil
}
func (s *Store) Stats(ctx context.Context) (*store.Stats, error) {
	out := &store.Stats{Driver: s.DriverName(), Open: true}
	rows, err := s.pool.Query(ctx,
		`SELECT table_name FROM information_schema.tables WHERE table_schema = 'public'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		_ = rows.Scan(&name)
		out.Tables = append(out.Tables, name)
	}
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(MAX(version),0) FROM schema_migrations`).Scan(&out.SchemaVersion)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM research_runs`).Scan(&out.RunsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM research_items`).Scan(&out.ItemsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM research_links`).Scan(&out.LinksTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM vibe_specs`).Scan(&out.SpecsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM vibe_artifacts`).Scan(&out.ArtifactsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM vibe_drift_reports`).Scan(&out.DriftReportsTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM sdd_evaluations`).Scan(&out.SDDEvaluations)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM write_audit`).Scan(&out.WriteAuditTotal)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM sessions WHERE status IN ('open','idle')`).Scan(&out.SessionsActive)
	return out, nil
}

// ----- helpers -----

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// isExpired reports whether (RFC3339Nano spawnedAt + ttlSeconds) is
// before now. Returns true on parse errors (defensive: a row with bad
// data is treated as expired). Mirror of sqlite.store.isExpired so
// both drivers agree on TTL semantics for active_subagents. Postgres
// could compute this server-side via TIMESTAMP arithmetic but we keep
// the Go-side filter for cross-driver determinism.
func isExpired(spawnedAt string, ttlSeconds int) bool {
	t, err := time.Parse(time.RFC3339Nano, spawnedAt)
	if err != nil {
		return true
	}
	expiry := t.Add(time.Duration(ttlSeconds) * time.Second)
	return time.Now().UTC().After(expiry)
}

// driftStrictnessOrDefault (Wave 5X.3) normalizes the operator's
// DriftStrictness field for INSERT. Empty → "default" (the
// sentinel that means "use env"). Otherwise pass through.
func driftStrictnessOrDefault(s string) string {
	if s == "" {
		return "default"
	}
	return s
}

func jsonMarshal(v any) string {
	if v == nil {
		return ""
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func jsonUnmarshal(data []byte, v any) error {
	if len(data) == 0 {
		return nil
	}
	return json.Unmarshal(data, v)
}

func intToStr(n int) string { return strconv.Itoa(n) }

// ----- Atomic frames (Wave 5A.ii.a; vibe_frames table from v11) -----

// SaveFrame upserts a frame envelope by
// (project_id, session_id, scope_level, scope_id, frame_kind). The
// upsert target is the same tuple as the lookup key in GetFrame, so
// repeated saves overwrite the existing row in place. Writes a
// write_audit row in the SAME tx (INV-1: atomic audit).
//
// Postgres uses ON CONFLICT (...) DO UPDATE to atomically replace.
// (Sqlite degrades to "INSERT or UPDATE-most-recent" because v11's
// vibe_frames ships without a UNIQUE constraint; 5A.ii.b's cache
// layer will add a UNIQUE INDEX in v11b.)
func (s *Store) SaveFrame(ctx context.Context, wc store.WriteContext, env *atomic.FrameEnvelope) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	if env == nil {
		return 0, fmt.Errorf("postgres: SaveFrame: env is nil")
	}
	if env.SessionID == "" || env.Kind == "" || env.ScopeLevel == "" || env.ScopeID == "" {
		return 0, fmt.Errorf("postgres: SaveFrame: missing key fields (session_id=%q scope_level=%q scope_id=%q kind=%q)",
			env.SessionID, env.ScopeLevel, env.ScopeID, env.Kind)
	}
	if len(env.FrameJSON) == 0 {
		return 0, fmt.Errorf("postgres: SaveFrame: frame_json is empty")
	}
	if env.ComposedAt.IsZero() {
		env.ComposedAt = time.Now().UTC()
	}
	if env.CreatedAt.IsZero() {
		env.CreatedAt = time.Now().UTC()
	}
	shaHex := fmt.Sprintf("%x", env.ContentSHA256)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	var id int64
	// v13 polish: true UPSERT via INSERT ... ON CONFLICT ... RETURNING.
	// Requires the uq_vibe_frames_natural_key UNIQUE INDEX added in
	// migration v13. Replaces the previous SELECT-FOR-UPDATE +
	// UPDATE-or-INSERT pattern which was racy across multiple
	// connections (the SELECT-FOR-UPDATE only serializes within a
	// single tx; cross-connection writes for the same composite key
	// could still create duplicates).
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx,
			`INSERT INTO vibe_frames (project_id, session_id, scope_level, scope_id,
			                          frame_kind, composed_at, expires_at, frame_json,
			                          content_sha256, last_write_id, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
			 ON CONFLICT(project_id, session_id, scope_level, scope_id, frame_kind)
			 DO UPDATE SET
			   frame_json     = excluded.frame_json,
			   content_sha256 = excluded.content_sha256,
			   expires_at     = excluded.expires_at,
			   last_write_id  = excluded.last_write_id,
			   composed_at    = excluded.composed_at,
			   created_at     = excluded.created_at
			 RETURNING id`,
			s.activeProject, env.SessionID, env.ScopeLevel, env.ScopeID, env.Kind,
			env.ComposedAt.UTC().Format(time.RFC3339Nano),
			env.ExpiresAt.UTC().Format(time.RFC3339Nano),
			string(env.FrameJSON), shaHex, env.LastWriteID,
			env.CreatedAt.UTC().Format(time.RFC3339Nano),
		).Scan(&id)
		if err != nil {
			return err
		}
		env.ID = id
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vibe_frames",
			Actor:           wc.Actor,
			SessionID:       env.SessionID,
			WritePath:       "SaveFrame",
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "frame_upsert",
			CreatedAt:       now,
		}, "")
	})
	return id, err
}

// GetFrame returns the freshest non-expired frame matching the
// composite key within the active project. Returns (nil, nil) on
// cache miss.
//
// NOTE (Wave 5A.ii.a): pure persistence — no INV-5 integrity check
// happens here. The cache layer (Wave 5A.ii.b) is responsible for
// verifying content_sha256 on read and emitting the cache_mismatch
// audit breadcrumb. This wave exposes the bytes as persisted.
func (s *Store) GetFrame(ctx context.Context, sessionID string, scope atomic.ScopeLevel, scopeID string, kind atomic.FrameKind) (*atomic.FrameEnvelope, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if sessionID == "" || scope == "" || scopeID == "" || kind == "" {
		return nil, fmt.Errorf("postgres: GetFrame: missing key (session_id=%q scope=%q scope_id=%q kind=%q)",
			sessionID, scope, scopeID, kind)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	row := s.pool.QueryRow(ctx,
		`SELECT id, project_id, session_id, scope_level, scope_id, frame_kind,
		        composed_at, expires_at, frame_json, content_sha256, last_write_id, created_at
		 FROM vibe_frames
		 WHERE project_id = $1 AND session_id = $2 AND scope_level = $3
		   AND scope_id = $4 AND frame_kind = $5
		   AND expires_at > $6
		 ORDER BY composed_at DESC LIMIT 1`,
		s.activeProject, sessionID, scope, scopeID, kind, now)
	var env atomic.FrameEnvelope
	var frameJSON, shaHex string
	if err := row.Scan(
		&env.ID, &env.ProjectID, &env.SessionID, &env.ScopeLevel, &env.ScopeID, &env.Kind,
		&env.ComposedAt, &env.ExpiresAt, &frameJSON, &shaHex, &env.LastWriteID, &env.CreatedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	env.FrameJSON = []byte(frameJSON)
	if err := parseFrameSHA(shaHex, &env.ContentSHA256); err != nil {
		return nil, fmt.Errorf("postgres: GetFrame: parse content_sha256: %w", err)
	}
	return &env, nil
}

// ListFrames returns frames filtered by FrameListFilters. Expired rows
// are always excluded at the SQL layer. Newest-first. Limit <= 0 means
// no limit. INV-7: project_id is required.
func (s *Store) ListFrames(ctx context.Context, filter store.FrameListFilters) ([]atomic.FrameEnvelope, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if filter.ProjectID == "" {
		filter.ProjectID = s.activeProject
	}
	q := `SELECT id, project_id, session_id, scope_level, scope_id, frame_kind,
	             composed_at, expires_at, frame_json, content_sha256, last_write_id, created_at
	      FROM vibe_frames WHERE project_id = $1 AND expires_at > $2`
	args := []any{filter.ProjectID, time.Now().UTC().Format(time.RFC3339Nano)}
	if filter.SessionID != "" {
		q += fmt.Sprintf(" AND session_id = $%d", len(args))
		args = append(args, filter.SessionID)
	}
	if filter.ScopeLevel != "" {
		q += fmt.Sprintf(" AND scope_level = $%d", len(args))
		args = append(args, string(filter.ScopeLevel))
	}
	if filter.Kind != "" {
		q += fmt.Sprintf(" AND frame_kind = $%d", len(args))
		args = append(args, string(filter.Kind))
	}
	q += " ORDER BY composed_at DESC"
	if filter.Limit > 0 {
		q += fmt.Sprintf(" LIMIT $%d", len(args))
		args = append(args, filter.Limit)
	}
	rows, err := s.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []atomic.FrameEnvelope{}
	for rows.Next() {
		var env atomic.FrameEnvelope
		var frameJSON, shaHex string
		if err := rows.Scan(
			&env.ID, &env.ProjectID, &env.SessionID, &env.ScopeLevel, &env.ScopeID, &env.Kind,
			&env.ComposedAt, &env.ExpiresAt, &frameJSON, &shaHex, &env.LastWriteID, &env.CreatedAt,
		); err != nil {
			return nil, err
		}
		env.FrameJSON = []byte(frameJSON)
		if err := parseFrameSHA(shaHex, &env.ContentSHA256); err != nil {
			return nil, fmt.Errorf("postgres: ListFrames: parse content_sha256 row id=%d: %w", env.ID, err)
		}
		out = append(out, env)
	}
	return out, rows.Err()
}

// DeleteFrame removes a frame by id. Emits a write_audit row in the
// SAME tx (INV-1) using the SessionID from WriteContext. Returns
// store.ErrNotFound if the id doesn't exist.
func (s *Store) DeleteFrame(ctx context.Context, wc store.WriteContext, id int64) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	if id == 0 {
		return fmt.Errorf("postgres: DeleteFrame: id is 0")
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `DELETE FROM vibe_frames WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return store.ErrNotFound
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vibe_frames",
			Actor:           wc.Actor,
			SessionID:       wc.SessionID,
			WritePath:       "DeleteFrame",
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "frame_delete",
			CreatedAt:       now,
		}, "")
	})
}

// ----- Recall subscriptions (Wave 5A.ii.b.1; vibe_recall_subscriptions) -----

// SaveRecallSubscription inserts-or-updates a subscription row keyed by
// (session_id, scope_level, scope_id). v11 has a UNIQUE constraint on
// this triple so we use ON CONFLICT ... DO UPDATE for a true atomic
// upsert. Returns the row id.
func (s *Store) SaveRecallSubscription(ctx context.Context, wc store.WriteContext, sub *store.RecallSubscription) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	if sub == nil {
		return 0, fmt.Errorf("postgres: SaveRecallSubscription: sub is nil")
	}
	if sub.SessionID == "" || sub.ScopeLevel == "" || sub.ScopeID == "" {
		return 0, fmt.Errorf("postgres: SaveRecallSubscription: missing key fields (session_id=%q scope_level=%q scope_id=%q)",
			sub.SessionID, sub.ScopeLevel, sub.ScopeID)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	sub.CreatedAt = now
	sub.UpdatedAt = now
	var id int64
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx,
			`INSERT INTO vibe_recall_subscriptions (project_id, session_id, scope_level, scope_id,
			                                        last_seen_token, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)
			 ON CONFLICT (session_id, scope_level, scope_id) DO UPDATE
			 SET last_seen_token = EXCLUDED.last_seen_token,
			     updated_at = EXCLUDED.updated_at
			 RETURNING id`,
			s.activeProject, sub.SessionID, sub.ScopeLevel, sub.ScopeID,
			sub.LastSeenToken, sub.CreatedAt, sub.UpdatedAt,
		).Scan(&id)
		if err != nil {
			return err
		}
		sub.ID = id
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vibe_recall_subscriptions",
			Actor:           wc.Actor,
			SessionID:       sub.SessionID,
			WritePath:       "SaveRecallSubscription",
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "subscription_upsert",
			CreatedAt:       now,
		}, "")
	})
	return id, err
}

// GetRecallSubscription returns the row matching the natural key, or
// (nil, nil) if not found. INV-7: filtered by active project.
func (s *Store) GetRecallSubscription(ctx context.Context, sessionID string, scope atomic.ScopeLevel, scopeID string) (*store.RecallSubscription, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if sessionID == "" || scope == "" || scopeID == "" {
		return nil, fmt.Errorf("postgres: GetRecallSubscription: missing key (session_id=%q scope=%q scope_id=%q)",
			sessionID, scope, scopeID)
	}
	row := s.pool.QueryRow(ctx,
		`SELECT id, project_id, session_id, scope_level, scope_id, last_seen_token, created_at, updated_at
		 FROM vibe_recall_subscriptions
		 WHERE project_id = $1 AND session_id = $2 AND scope_level = $3 AND scope_id = $4`,
		s.activeProject, sessionID, scope, scopeID)
	var sub store.RecallSubscription
	if err := row.Scan(&sub.ID, &sub.ProjectID, &sub.SessionID, &sub.ScopeLevel, &sub.ScopeID,
		&sub.LastSeenToken, &sub.CreatedAt, &sub.UpdatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &sub, nil
}

// UpdateRecallSubscriptionLastSeenToken advances the cursor. Returns
// store.ErrNotFound if no subscription exists for the key.
func (s *Store) UpdateRecallSubscriptionLastSeenToken(ctx context.Context, wc store.WriteContext, sessionID string, scope atomic.ScopeLevel, scopeID string, newToken int64) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	if sessionID == "" || scope == "" || scopeID == "" {
		return fmt.Errorf("postgres: UpdateRecallSubscriptionLastSeenToken: missing key (session_id=%q scope=%q scope_id=%q)",
			sessionID, scope, scopeID)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	return s.runInTx(ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE vibe_recall_subscriptions
			 SET last_seen_token = $1, updated_at = $2
			 WHERE project_id = $3 AND session_id = $4 AND scope_level = $5 AND scope_id = $6`,
			newToken, now, s.activeProject, sessionID, scope, scopeID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return store.ErrNotFound
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vibe_recall_subscriptions",
			Actor:           wc.Actor,
			SessionID:       sessionID,
			WritePath:       "UpdateRecallSubscriptionLastSeenToken",
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			SessionEvent:    "subscription_cursor_advance",
			CreatedAt:       now,
		}, "")
	})
}

// parseFrameSHA parses a hex-encoded SHA-256 string into a [32]byte
// array. Postgres-side mirror of sqlite.parseSHA.
func parseFrameSHA(s string, out *[32]byte) error {
	if len(s) != 64 {
		return fmt.Errorf("sha256: expected 64 hex chars, got %d", len(s))
	}
	for i := 0; i < 32; i++ {
		hi, err := unhexPG(s[2*i])
		if err != nil {
			return fmt.Errorf("sha256: byte %d high: %w", i, err)
		}
		lo, err := unhexPG(s[2*i+1])
		if err != nil {
			return fmt.Errorf("sha256: byte %d low: %w", i, err)
		}
		out[i] = (hi << 4) | lo
	}
	return nil
}

func unhexPG(c byte) (byte, error) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', nil
	case 'a' <= c && c <= 'f':
		return c - 'a' + 10, nil
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, nil
	default:
		return 0, fmt.Errorf("not hex: %q", c)
	}
}

// ----- VLP state (atomic spec 2.3 VLPPersistence) -----

// SaveVLPState upserts a per-session VLP state row using ON CONFLICT
// DO UPDATE (Postgres UPSERT syntax). The composite ON CONFLICT target
// (project_id, session_id) matches the UNIQUE INDEX idx_vlp_state_project_session
// (INV-7: per-project uniqueness — see migration v9 in postgres/ddl.go).
//
// Uses RETURNING id (Postgres-native) to get a reliable row id on both
// INSERT and UPDATE branches without a follow-up SELECT.
//
// Wraps UPSERT + write_audit in a single pgx transaction so INV-1 is
// enforced atomically: either both rows land or neither does.
func (s *Store) SaveVLPState(ctx context.Context, wc store.WriteContext, row *store.VLPStateRow) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	return s.saveVLPStateTx(ctx, wc, row, "")
}

// SaveVLPStateWithTransition is the atomic combo (mirror of sqlite).
// See sqlite.SaveVLPStateWithTransition for full semantics.
func (s *Store) SaveVLPStateWithTransition(ctx context.Context, wc store.WriteContext, row *store.VLPStateRow, transitionNotes string) (int64, error) {
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	return s.saveVLPStateTx(ctx, wc, row, transitionNotes)
}

// saveVLPStateTx is the shared implementation for SaveVLPState and
// SaveVLPStateWithTransition. transitionNotes empty = skip transition-level
// audit. Postgres impl uses pgx.Tx via s.runInTx.
func (s *Store) saveVLPStateTx(ctx context.Context, wc store.WriteContext, row *store.VLPStateRow, transitionNotes string) (int64, error) {
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return 0, projErr
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if row.CreatedAt == "" {
		row.CreatedAt = now
	}
	row.UpdatedAt = now

	var id int64
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `
			INSERT INTO vlp_state (session_id, state, last_event, last_verdict, turn_count,
			                      minset_current, constitution_id, constitution_ver,
			                      created_at, updated_at, project_id, open_spec_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
			ON CONFLICT (project_id, session_id) DO UPDATE SET
				state             = EXCLUDED.state,
				last_event        = EXCLUDED.last_event,
				last_verdict      = EXCLUDED.last_verdict,
				turn_count        = EXCLUDED.turn_count,
				minset_current    = EXCLUDED.minset_current,
				constitution_id   = EXCLUDED.constitution_id,
				constitution_ver  = EXCLUDED.constitution_ver,
				updated_at        = EXCLUDED.updated_at,
				open_spec_id      = EXCLUDED.open_spec_id
			RETURNING id`,
			row.SessionID, row.State, row.LastEvent, row.LastVerdict, row.TurnCount,
			row.MinsetCurrent, row.ConstitutionID, row.ConstitutionVer,
			row.CreatedAt, row.UpdatedAt, projectID, row.OpenSpecID,
		).Scan(&id); err != nil {
			return fmt.Errorf("vlp_state: upsert: %w", err)
		}

		// Row-level audit row in the same tx (INV-1).
		if wc.WritePath == "" {
			wc.WritePath = "SaveVLPState"
		}
		if err := s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "vlp_state",
			RowID:           id,
			Actor:           wc.Actor,
			SessionID:       row.SessionID,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       now,
		}, ""); err != nil {
			return fmt.Errorf("vlp_state: audit (row-level): %w", err)
		}

		// Transition-level audit (spec 2.4).
		if transitionNotes != "" {
			if err := s.recordWriteTx(ctx, tx, audit.WriteEvent{
				TableName:       "vlp_state",
				RowID:           id,
				Actor:           wc.Actor,
				SessionID:       row.SessionID,
				WritePath:       "vlp.transition",
				ConstitutionID:  wc.ConstitutionID,
				ConstitutionVer: wc.ConstitutionVer,
				Notes:           transitionNotes,
				CreatedAt:       now,
			}, ""); err != nil {
				return fmt.Errorf("vlp_state: audit (transition-level): %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	row.ID = id
	row.ProjectID = projectID
	return id, nil
}

// GetVLPState returns the row for sessionID, or nil if not found.
// Filtered by active project (INV-7).
func (s *Store) GetVLPState(ctx context.Context, sessionID string) (*store.VLPStateRow, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.ActiveProject()
	var (
		id          int64
		sid         string
		state       int
		lastEvent   *string
		lastVerdict *string
		turnCount   int
		minset      *string
		consID      *string
		consVer     *string
		createdAt   string
		updatedAt   string
		projectID   string
		openSpecID  int64
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, session_id, state, last_event, last_verdict, turn_count,
		       minset_current, constitution_id, constitution_ver,
		       created_at, updated_at, project_id, open_spec_id
		FROM vlp_state WHERE session_id = $1 AND project_id = $2`,
		sessionID, activeProject).Scan(&id, &sid, &state, &lastEvent, &lastVerdict,
		&turnCount, &minset, &consID, &consVer, &createdAt, &updatedAt, &projectID, &openSpecID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	r := &store.VLPStateRow{
		ID:         id,
		SessionID:  sid,
		State:      state,
		TurnCount:  turnCount,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
		ProjectID:  projectID,
		OpenSpecID: openSpecID,
	}
	if lastEvent != nil {
		r.LastEvent = *lastEvent
	}
	if lastVerdict != nil {
		r.LastVerdict = *lastVerdict
	}
	if minset != nil {
		r.MinsetCurrent = *minset
	}
	if consID != nil {
		r.ConstitutionID = *consID
	}
	if consVer != nil {
		r.ConstitutionVer = *consVer
	}
	return r, nil
}

// SetOpenSpecID records which vibe_specs row the session is working
// on, touching ONE column.
//
// Same contract and same reason as the sqlite one: it is an UPDATE
// and not a SaveVLPState upsert, so it cannot clobber the VLP state
// machine. It returns false (and no error) when there is no
// vlp_state row for the session.
func (s *Store) SetOpenSpecID(ctx context.Context, wc store.WriteContext, sessionID string, specID int64) (bool, error) {
	if err := s.requireProject(); err != nil {
		return false, err
	}
	if strings.TrimSpace(sessionID) == "" || specID <= 0 {
		return false, nil
	}
	projectID, err := s.resolveWriteProject(ctx, wc)
	if err != nil {
		return false, err
	}
	if projectID == "" {
		return false, nil
	}
	res, err := s.pool.Exec(ctx,
		`UPDATE vlp_state SET open_spec_id = $1, updated_at = $2
		 WHERE session_id = $3 AND project_id = $4`,
		specID, time.Now().UTC().Format(time.RFC3339Nano), sessionID, projectID)
	if err != nil {
		return false, fmt.Errorf("postgres: set_open_spec_id: %w", err)
	}
	return res.RowsAffected() > 0, nil
}

// ListVLPStates returns rows filtered by stateFilter (NUMERIC — the int
// value of internal/vlp.State; empty = all states), newest-first. Limit
// <= 0 means no limit.
//
// Callers should pass the numeric form ("2", "3", etc.) — name strings
// like "drafting_spec" are NOT resolved here (resolving would require
// importing internal/vlp, which is forbidden to break a cycle). The
// internal/vlp.Persistence wrapper accepts the State enum and converts
// to numeric before calling this method.
func (s *Store) ListVLPStates(ctx context.Context, stateFilter string, limit int) ([]store.VLPStateRow, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	activeProject := s.ActiveProject()

	// Effective limit for SQL push-down. 0 → no LIMIT clause (caller owns
	// result-set size; same as the public contract).
	effectiveLimit := 0
	if limit > 0 {
		effectiveLimit = limit
	}

	var rows pgx.Rows
	var err error
	if stateFilter == "" {
		if effectiveLimit > 0 {
			rows, err = s.pool.Query(ctx, `
				SELECT id, session_id, state, last_event, last_verdict, turn_count,
				       minset_current, constitution_id, constitution_ver,
				       created_at, updated_at, project_id
				FROM vlp_state WHERE project_id = $1
				ORDER BY updated_at DESC LIMIT $2`, activeProject, effectiveLimit)
		} else {
			rows, err = s.pool.Query(ctx, `
				SELECT id, session_id, state, last_event, last_verdict, turn_count,
				       minset_current, constitution_id, constitution_ver,
				       created_at, updated_at, project_id
				FROM vlp_state WHERE project_id = $1
				ORDER BY updated_at DESC`, activeProject)
		}
	} else {
		if effectiveLimit > 0 {
			rows, err = s.pool.Query(ctx, `
				SELECT id, session_id, state, last_event, last_verdict, turn_count,
				       minset_current, constitution_id, constitution_ver,
				       created_at, updated_at, project_id
				FROM vlp_state WHERE project_id = $1 AND state = $2
				ORDER BY updated_at DESC LIMIT $3`, activeProject, stateFilter, effectiveLimit)
		} else {
			rows, err = s.pool.Query(ctx, `
				SELECT id, session_id, state, last_event, last_verdict, turn_count,
				       minset_current, constitution_id, constitution_ver,
				       created_at, updated_at, project_id
				FROM vlp_state WHERE project_id = $1 AND state = $2
				ORDER BY updated_at DESC`, activeProject, stateFilter)
		}
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]store.VLPStateRow, 0, effectiveLimit)
	for rows.Next() {
		var (
			id          int64
			sid         string
			state       int
			lastEvent   *string
			lastVerdict *string
			turnCount   int
			minset      *string
			consID      *string
			consVer     *string
			createdAt   string
			updatedAt   string
			projectID   string
		)
		if err := rows.Scan(&id, &sid, &state, &lastEvent, &lastVerdict,
			&turnCount, &minset, &consID, &consVer, &createdAt, &updatedAt, &projectID); err != nil {
			return nil, err
		}
		r := store.VLPStateRow{
			ID:        id,
			SessionID: sid,
			State:     state,
			TurnCount: turnCount,
			CreatedAt: createdAt,
			UpdatedAt: updatedAt,
			ProjectID: projectID,
		}
		if lastEvent != nil {
			r.LastEvent = *lastEvent
		}
		if lastVerdict != nil {
			r.LastVerdict = *lastVerdict
		}
		if minset != nil {
			r.MinsetCurrent = *minset
		}
		if consID != nil {
			r.ConstitutionID = *consID
		}
		if consVer != nil {
			r.ConstitutionVer = *consVer
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func notImpl(name string) error {
	return fmt.Errorf("%w: %s", store.ErrNotConfigured, name)
}

// SetActiveSession / GetActiveSession / ClearActiveSession (v17).
// The Postgres driver is configured-but-unused on this host
// (production runs SQLite per dark.db). Stubs here match the Store
// interface so the rest of the package compiles. Activate by
// porting the SQLite implementations (which use the same SQL
// statements, modulo TIMESTAMP WITH TIME ZONE for the second
// column).
func (s *Store) SetActiveSession(ctx context.Context, projectID, sessionID string) error {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("postgres: SetActiveSession: projectID and sessionID required")
	}
	if err := s.requireProject(); err != nil {
		return err
	}
	activeProject := s.ActiveProject()

	// Verify the project exists (defense vs concurrent ArchiveProject).
	p, err := s.GetProject(ctx, projectID)
	if err != nil {
		return err
	}
	if p == nil {
		return fmt.Errorf("%w: project_id=%s", store.ErrProjectNotFound, projectID)
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.pool.Exec(ctx,
		`UPDATE projects SET active_session_id = $1, active_session_set_at = $2 WHERE project_id = $3`,
		sessionID, now, projectID)
	if err != nil {
		return err
	}
	if n := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: project_id=%s", store.ErrProjectNotFound, projectID)
	}

	// Best-effort audit row (INV-1). Same "log + carry on" policy as
	// SQLite — failing the audit must not fail the pointer flip.
	_ = s.recordWrite(ctx, audit.WriteEvent{
		Actor:           activeProject,
		ProjectID:       projectID,
		WritePath:       "SetActiveSession",
		SessionID:       sessionID,
		ConstitutionID:  "",
		ConstitutionVer: "",
		CreatedAt:       now,
	}, "")
	return nil
}

func (s *Store) GetActiveSession(ctx context.Context, projectID string) (string, error) {
	if strings.TrimSpace(projectID) == "" {
		return "", nil
	}
	if err := s.requireProject(); err != nil {
		return "", err
	}
	var active *string
	err := s.pool.QueryRow(ctx,
		`SELECT active_session_id FROM projects WHERE project_id = $1`, projectID).Scan(&active)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", nil
		}
		return "", err
	}
	if active == nil {
		return "", nil
	}
	return *active, nil
}

func (s *Store) ClearActiveSession(ctx context.Context, projectID, expectedSessionID string) error {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(expectedSessionID) == "" {
		return fmt.Errorf("postgres: ClearActiveSession: projectID and expectedSessionID required")
	}
	if err := s.requireProject(); err != nil {
		return err
	}
	activeProject := s.ActiveProject()
	now := time.Now().UTC().Format(time.RFC3339Nano)

	res, err := s.pool.Exec(ctx,
		`UPDATE projects SET active_session_id = NULL, active_session_set_at = NULL
		   WHERE project_id = $1 AND active_session_id = $2`,
		projectID, expectedSessionID)
	if err != nil {
		return err
	}
	n := res.RowsAffected()
	if n > 0 {
		// CAS matched — emit audit (INV-1). Stale CAS (n == 0) is
		// silently skipped: the newer session is the live one and
		// shouldn't be double-counted (mirror of SQLite at
		// sqlite/store.go:4312).
		_ = s.recordWrite(ctx, audit.WriteEvent{
			Actor:           activeProject,
			ProjectID:       projectID,
			WritePath:       "ClearActiveSession",
			SessionID:       expectedSessionID,
			ConstitutionID:  "",
			ConstitutionVer: "",
			CreatedAt:       now,
		}, "")
	}
	return nil
}

// --- Agent memory (v2.1.0) --------------------------------------------
//
// Postgres path is research-only on this host (the factory in factory.go
// does not wire DARK_DB_DRIVER=postgres). The migration v18 lands the
// table; the FTS-equivalent (tsvector + GIN) is a follow-up. Until the
// driver is enabled and the FTS path lands, the six agent_memory methods
// below return store.ErrNotConfigured via notImpl so the interface is
// satisfied without silently dropping calls.

func (s *Store) SaveAgentMemory(ctx context.Context, wc store.WriteContext, m *agentmemory.AgentMemory) (int64, error) {
	return 0, notImpl("SaveAgentMemory")
}

func (s *Store) GetAgentMemory(ctx context.Context, id int64) (*agentmemory.AgentMemory, error) {
	return nil, notImpl("GetAgentMemory")
}

// GetAgentMemoryInProject is the project-scoped read (SPEC-203). The
// Postgres agent_memory backplane is not built yet (see the
// notImpl siblings), so this is the same stub.
func (s *Store) GetAgentMemoryInProject(ctx context.Context, id int64, projectID string) (*agentmemory.AgentMemory, error) {
	return nil, notImpl("GetAgentMemoryInProject")
}

func (s *Store) UpdateAgentMemory(ctx context.Context, wc store.WriteContext, id int64, u *agentmemory.AgentMemoryUpdate) (*agentmemory.AgentMemory, error) {
	return nil, notImpl("UpdateAgentMemory")
}

func (s *Store) ArchiveAgentMemory(ctx context.Context, wc store.WriteContext, id int64) error {
	return notImpl("ArchiveAgentMemory")
}

func (s *Store) ListAgentMemory(ctx context.Context, f agentmemory.AgentMemoryListFilters) ([]agentmemory.AgentMemory, error) {
	return nil, notImpl("ListAgentMemory")
}

func (s *Store) SearchAgentMemory(ctx context.Context, f agentmemory.SearchFilters) ([]agentmemory.SearchHit, error) {
	return nil, notImpl("SearchAgentMemory")
}

// v2.8.0-alpha — active_subagents. Postgres driver does not yet
// implement agent_memory at all (see F50 tsvector+GIN backlog).
// These stubs satisfy the Store interface so the build compiles
// and harness wiring is complete; the runtime path will return
// notImpl until the Postgres backplane is built out.
func (s *Store) SetActiveSubagent(ctx context.Context, wc store.WriteContext, row *store.ActiveSubagent) (int64, error) {
	if row == nil {
		return 0, fmt.Errorf("postgres: SetActiveSubagent: nil row")
	}
	if strings.TrimSpace(row.SubagentID) == "" {
		return 0, fmt.Errorf("postgres: SetActiveSubagent: subagent_id required")
	}
	if strings.TrimSpace(row.Operator) == "" {
		return 0, fmt.Errorf("postgres: SetActiveSubagent: operator required")
	}
	if err := s.requireProject(); err != nil {
		return 0, err
	}
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return 0, projErr
	}
	ttl := row.TTLSeconds
	if ttl <= 0 {
		ttl = 3600
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)

	var id int64
	err := s.runInTx(ctx, func(tx pgx.Tx) error {
		// ON CONFLICT on the composite PK refreshes spawned_at +
		// parent_agent_id + ttl_seconds. The id column (BIGSERIAL
		// UNIQUE from migration v33) auto-fills on insert and stays
		// the same on conflict-update. RETURNING id hands the int64
		// the Store contract demands back to the caller.
		if err := tx.QueryRow(ctx,
			`INSERT INTO active_subagents (project_id, operator, subagent_id, parent_agent_id,
			                               spawned_at, ttl_seconds)
			 VALUES ($1, $2, $3, $4, $5, $6)
			 ON CONFLICT (project_id, operator, subagent_id) DO UPDATE SET
			   parent_agent_id = EXCLUDED.parent_agent_id,
			   spawned_at = EXCLUDED.spawned_at,
			   ttl_seconds = EXCLUDED.ttl_seconds
			 RETURNING id`,
			projectID, row.Operator, row.SubagentID, row.ParentAgentID,
			now, ttl).Scan(&id); err != nil {
			return fmt.Errorf("active_subagents: upsert: %w", err)
		}

		if wc.WritePath == "" {
			wc.WritePath = "SetActiveSubagent"
		}
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "active_subagents",
			RowID:           id,
			ProjectID:       projectID,
			Actor:           wc.Actor,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       now,
		}, "")
	})
	if err != nil {
		return 0, err
	}

	row.ID = id
	row.ProjectID = projectID
	row.SpawnedAt = now
	row.TTLSeconds = ttl
	return id, nil
}

func (s *Store) GetActiveSubagent(ctx context.Context, operator string) (*store.ActiveSubagent, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(operator) == "" {
		return nil, nil
	}
	activeProject := s.ActiveProject()

	// spawned_at is a clock reading with finite granularity, so two
	// bindings can share it; the monotonic id breaks the tie towards
	// the newest write instead of leaving the order to the planner.
	rows, err := s.pool.Query(ctx,
		`SELECT id, project_id, operator, subagent_id, parent_agent_id,
		        spawned_at, ttl_seconds
		   FROM active_subagents
		  WHERE project_id = $1 AND operator = $2
		  ORDER BY spawned_at DESC, id DESC
		  LIMIT 1`, activeProject, operator)
	if err != nil {
		return nil, fmt.Errorf("active_subagents: get: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, nil
	}

	var row store.ActiveSubagent
	var spawnedAt time.Time
	var ttl int
	if err := rows.Scan(&row.ID, &row.ProjectID, &row.Operator, &row.SubagentID,
		&row.ParentAgentID, &spawnedAt, &ttl); err != nil {
		return nil, fmt.Errorf("active_subagents: scan: %w", err)
	}
	// spawned_at is TIMESTAMP WITH TIME ZONE on Postgres; rendered as
	// RFC3339Nano in the Go struct (json contract preserved).
	row.SpawnedAt = spawnedAt.UTC().Format(time.RFC3339Nano)
	row.TTLSeconds = ttl

	// TTL filter (Go-side; defense-in-depth if sweeper missed one).
	if isExpired(row.SpawnedAt, row.TTLSeconds) {
		return nil, nil
	}
	return &row, nil
}

// ListActiveSubagents returns every live (non-expired) subagent
// binding for (project_id, operator), newest first. Unlike
// GetActiveSubagent (LIMIT 1), this enumerates ALL of them so the
// operator can discover orphaned bindings left open by a finished
// delegation.
//
// Expired rows are filtered out Go-side (same defense-in-depth as
// GetActiveSubagent): if the sweeper has not run yet, an expired
// binding is still reported as dead.
func (s *Store) ListActiveSubagents(ctx context.Context, operator string) ([]store.ActiveSubagent, error) {
	if err := s.requireProject(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(operator) == "" {
		return nil, nil
	}
	activeProject := s.ActiveProject()

	// id DESC is the tie-break: spawned_at can repeat within one clock
	// tick, and "newest first" must not depend on physical row order.
	rows, err := s.pool.Query(ctx,
		`SELECT id, project_id, operator, subagent_id, parent_agent_id,
		        spawned_at, ttl_seconds
		   FROM active_subagents
		  WHERE project_id = $1 AND operator = $2
		  ORDER BY spawned_at DESC, id DESC`, activeProject, operator)
	if err != nil {
		return nil, fmt.Errorf("active_subagents: list: %w", err)
	}
	defer rows.Close()

	var out []store.ActiveSubagent
	for rows.Next() {
		var row store.ActiveSubagent
		var spawnedAt time.Time
		var ttl int
		if err := rows.Scan(&row.ID, &row.ProjectID, &row.Operator, &row.SubagentID,
			&row.ParentAgentID, &spawnedAt, &ttl); err != nil {
			return nil, fmt.Errorf("active_subagents: scan: %w", err)
		}
		// spawned_at is TIMESTAMP WITH TIME ZONE on Postgres; rendered
		// as RFC3339Nano in the Go struct (json contract preserved).
		row.SpawnedAt = spawnedAt.UTC().Format(time.RFC3339Nano)
		row.TTLSeconds = ttl

		if isExpired(row.SpawnedAt, row.TTLSeconds) {
			continue
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("active_subagents: list rows: %w", err)
	}
	return out, nil
}

func (s *Store) ClearActiveSubagent(ctx context.Context, wc store.WriteContext, operator, subagentID string) error {
	if err := s.requireProject(); err != nil {
		return err
	}
	if strings.TrimSpace(operator) == "" {
		return fmt.Errorf("postgres: ClearActiveSubagent: operator required")
	}
	if strings.TrimSpace(subagentID) == "" {
		return fmt.Errorf("postgres: ClearActiveSubagent: subagent_id required")
	}
	projectID, projErr := s.resolveWriteProject(ctx, wc)
	if projErr != nil {
		return projErr
	}

	return s.runInTx(ctx, func(tx pgx.Tx) error {
		var rowID int64
		var parentAgentID string
		err := tx.QueryRow(ctx,
			`SELECT id, parent_agent_id
			   FROM active_subagents
			  WHERE project_id = $1 AND operator = $2 AND subagent_id = $3`,
			projectID, operator, subagentID,
		).Scan(&rowID, &parentAgentID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return store.ErrNotFound
			}
			return fmt.Errorf("active_subagents: lookup: %w", err)
		}

		res, err := tx.Exec(ctx,
			`DELETE FROM active_subagents
			  WHERE project_id = $1 AND operator = $2 AND subagent_id = $3`,
			projectID, operator, subagentID)
		if err != nil {
			return fmt.Errorf("active_subagents: delete: %w", err)
		}
		if n := res.RowsAffected(); n == 0 {
			return store.ErrNotFound
		}

		if wc.WritePath == "" {
			wc.WritePath = "ClearActiveSubagent"
		}
		now := time.Now().UTC().Format(time.RFC3339Nano)
		return s.recordWriteTx(ctx, tx, audit.WriteEvent{
			TableName:       "active_subagents",
			RowID:           rowID,
			ProjectID:       projectID,
			Actor:           wc.Actor,
			WritePath:       wc.WritePath,
			ConstitutionID:  wc.ConstitutionID,
			ConstitutionVer: wc.ConstitutionVer,
			CreatedAt:       now,
		}, "")
	})
}

func (s *Store) SweepExpiredSubagents(ctx context.Context) (int64, error) {
	// Postgres advantage over SQLite: spawned_at is TIMESTAMP WITH TIME
	// ZONE, so the date math is naturally server-side. Bulk-delete with
	// RETURNING id, then emit one write_audit row per deleted id
	// (matching SQLite's per-row audit semantics from
	// sqlite/store.go:5540).
	rows, err := s.pool.Query(ctx,
		`DELETE FROM active_subagents
		  WHERE spawned_at + make_interval(secs => ttl_seconds) < NOW()
		  RETURNING id, project_id, operator, subagent_id`)
	if err != nil {
		return 0, fmt.Errorf("active_subagents: sweep: %w", err)
	}
	defer rows.Close()

	type deletedRow struct {
		id      int64
		project string
		oper    string
		sub     string
	}
	var cands []deletedRow
	for rows.Next() {
		var c deletedRow
		if err := rows.Scan(&c.id, &c.project, &c.oper, &c.sub); err != nil {
			rows.Close()
			return 0, fmt.Errorf("active_subagents: sweep-scan: %w", err)
		}
		cands = append(cands, c)
	}
	if err := rows.Err(); err != nil {
		return 0, fmt.Errorf("active_subagents: sweep-rows: %w", err)
	}

	var deletedCount int64
	for _, c := range cands {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		if err := s.recordWrite(ctx, audit.WriteEvent{
			TableName: "active_subagents",
			RowID:     c.id,
			ProjectID: c.project,
			Actor:     "system/sweeper",
			WritePath: "SweepExpiredSubagents",
			CreatedAt: now,
		}, ""); err != nil {
			// Mirror SQLite: best-effort, log + carry on. The sweep
			// already deleted the row (committed), so don't fail the
			// whole sweep on one audit error.
			_ = err
		}
		deletedCount++
	}
	return deletedCount, nil
}

// --- Error Observatory (spec 757, Wave 5D, migration v25) -------------
//
// Postgres driver is research-only on this host (the factory in
// factory.go does not wire DARK_DB_DRIVER=postgres). The migration
// v25 lands the table; the five methods below return
// store.ErrNotConfigured via notImpl so the interface is satisfied
// without silently dropping calls. Port the SQLite implementations
// (same SQL, BOOLEAN instead of INTEGER for resolved) when the
// Postgres backplane is built out.

func (s *Store) SaveErrorEvent(ctx context.Context, e *errorobs.ErrorEvent) error {
	return notImpl("SaveErrorEvent")
}

func (s *Store) ListErrorEvents(ctx context.Context, f errorobs.ErrorListFilters) ([]errorobs.ErrorEvent, error) {
	return nil, notImpl("ListErrorEvents")
}

func (s *Store) GetErrorEvent(ctx context.Context, id int64) (*errorobs.ErrorEvent, error) {
	return nil, notImpl("GetErrorEvent")
}

func (s *Store) ResolveErrorEvent(ctx context.Context, wc store.WriteContext, id int64, note string) error {
	return notImpl("ResolveErrorEvent")
}

// GetErrorEventCrossProject returns one row by id ignoring the
// active project. Admin-elevation READ path (see internal/store/store.go
// for the contract; SQLite impl honors it, Postgres stub for now).
func (s *Store) GetErrorEventCrossProject(ctx context.Context, id int64) (*errorobs.ErrorEvent, error) {
	return nil, notImpl("GetErrorEventCrossProject")
}

// ResolveErrorEventCrossProject marks a cluster resolved across the
// project boundary. Admin-elevation WRITE path; emits an audit row
// with wc.Actor distinguishing admin vs override modes.
func (s *Store) ResolveErrorEventCrossProject(ctx context.Context, wc store.WriteContext, id int64, note string) error {
	return notImpl("ResolveErrorEventCrossProject")
}

func (s *Store) ErrorSummary(ctx context.Context, hours int) (*errorobs.ErrorSummary, error) {
	return nil, notImpl("ErrorSummary")
}
