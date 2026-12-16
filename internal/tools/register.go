// Package tools — register.go: the single entry point that wires all
// canonical tools into the Registry. Called from
// internal/server/server.go's RegisterAll path, and from tests that
// want a pre-populated registry.
package tools

import (
	"errors"
	"fmt"
	"os"

	"github.com/dark-agents/dark-memory-mcp/internal/audit"
	"github.com/dark-agents/dark-memory-mcp/internal/orchestration"
	"github.com/dark-agents/dark-memory-mcp/internal/policy"
	"github.com/dark-agents/dark-memory-mcp/internal/recall"
	"github.com/dark-agents/dark-memory-mcp/internal/store"
	"github.com/dark-agents/dark-memory-mcp/internal/vlp"
)

// OAuthRegistrar, when non-nil, registers the OAUTH namespace tools
// (judge_options, oauth_connect, oauth_status, oauth_disconnect)
// into the registry. Set by the cmd sub-module boot
// (cmd/dark-mem-mcp/legacy_main.go) before RegisterAllWithDeps,
// because the parent module cannot import the cmd sub-module where
// the OAuth router lives (Go layering: parent → child only).
// The closure captures the boot-time OAuth router; RegisterAllWithDeps
// invokes it in canonical position (right after VIBE). Nil-safe:
// when nil (unit tests, alternate binaries), registration is skipped
// and the completeness check at the end of RegisterAllWithDeps fails
// loudly — serving 74 tools while advertising 78 would be a silent
// lie (R14), so fail-closed at boot is the correct behavior.
var OAuthRegistrar func(*Registry)

// RegisterAll wires all canonical dark_memory_* tools into the
// registry, in the canonical order (spec 164, bridge.4 + spec 193
// Layer 6). Safe to call once per Registry; subsequent calls are
// no-ops if the tools are already registered.
//
// Deprecated signature: RegisterAll(reg, orch, st, safety). Still
// works (calls RegisterAllWithDeps with delegateBackend=nil).
// Production wiring at cmd/dark-mem-mcp/legacy_main.go now uses
// RegisterAllWithDeps to pass the v4alpha delegate_intent deps.
//
// The split into per-namespace Register* functions lets tests pull
// in a subset (e.g. only the JUDGE tools for an eval-pipeline test).
// The canonical surface is the union of canonicalNamespaces (see
// registry.go) + the armed-mode extras (L7-REDTEAM, +3 tools when
// DARK_REDTEAM=armed — registered as "extras" below and emitted
// after the canonical set in tools/list). The count is derived from
// canonicalNamespaces, never hardcoded.
//
// 5A.ii.b.2.c: bumped from 28 → 29 (added dark_memory_recall).
// v2.6.0: bumped from 35 → 38 (added dark_memory_agent_bootstrap,
// dark_memory_agent_recommend_companions, dark_memory_agent_detect_environment
// in the new AGENT_BOOTSTRAP namespace, slotted between RESEARCH
// and VIBE per the canonical-order contract).
//
// 5A.ii.b.2.c.1 (v2.0.1): returns the FrameSource singleton so the
// caller can wire it into the gate (server.GateMiddleware). Both the
// recall tool and the gate now share the same CachedSource instance;
// per-call construction is gone.
func RegisterAll(reg *Registry, orch *orchestration.Orchestrator, st store.Store, safety *store.SafetyHolder) (policy.FrameSource, error) {
	return RegisterAllWithDeps(reg, orch, st, safety, nil)
}

// RegisterAllWithDeps is the full-signature variant of RegisterAll.
// delegateBackend carries the v4alpha delegate_intent dependencies
// (LLMClient, ExtractCache, Memories). When delegateBackend is nil,
// the v4alpha backend short-circuits to needs_human with alternatives[].
//
// Phase 9 alpha.20 Chunk 8.1: the v3 binary's legacy_main.go calls
// this with the wired v4alpha deps so dark_memory_delegate_intent
// runs the v4alpha DECIDE→EXTRACT→MIND→CURATE pipeline. Tests that
// don't need EXTRACT can pass nil (the v4alpha path then surfaces
// needs_human — which is the safe default per Phase 8 e2e critical
// finding #1 row 2327: never silently downgrade to v2).
func RegisterAllWithDeps(reg *Registry, orch *orchestration.Orchestrator, st store.Store, safety *store.SafetyHolder, delegateBackend *DelegateIntentBackend) (policy.FrameSource, error) {
	if reg == nil {
		return nil, fmt.Errorf("tools: RegisterAll: nil registry")
	}
	if orch == nil {
		return nil, fmt.Errorf("tools: RegisterAll: nil orchestrator")
	}
	if st == nil {
		return nil, fmt.Errorf("tools: RegisterAll: nil store")
	}

	// PROJECT (1) — v1.2.0. Must come before SESSION so that
	// project_create is registered before session_start is reachable
	// in tools/list (matches the canonical order at index 0).
	RegisterProject(reg, orch, st)
	// SESSION (7) — v2.13.0: +session_heartbeat, +session_recover,
	// +session_resurrect (OPITA-007). Heartbeat lets harnesses refresh
	// last_heartbeat_at explicitly (root-cause fix for the sweeper
	// closing active sessions during long reasoning pauses); recover +
	// resurrect give harnesses the INV-8 recovery path so a session
	// lost to the sweeper can be found and resumed with its context.
	RegisterSession(reg, orch, st)
	// RESEARCH (3)
	RegisterResearch(reg, orch, st)
	// AGENT_BOOTSTRAP (3) — v2.6.0. The 3 self-bootstrap tools:
	// agent_bootstrap (returns bootstrap resource content by surface),
	// agent_recommend_companions (detects harness + recommends missing
	// companion MCPs), agent_detect_environment (returns what the MCP
	// can infer about the runtime). Pure functions over the embedded
	// bootstrap fs + the global clientInfo store; no Store or
	// Orchestrator needed. Positioned between RESEARCH and VIBE so
	// any spec work can call them first.
	RegisterAgentBootstrap(reg)
	// VIBE (4)
	RegisterVibe(reg, orch, st)
	// PLAN (3) is registered at the END of RegisterAll (after
	// REDTEAM): RegisterPlan builds its BM25 ranker corpus from the
	// registry as it exists at call time, so registering it here —
	// right after VIBE, as it was — silently limited the corpus to
	// the namespaces registered above (19 tools, no agent_memory):
	// a plan that intends to write memory could never see
	// agent_memory_save among its candidates, and no intent wording
	// could fix that. Measured 2026-12-16 against the v4.0.0 binary;
	// the manual test env registered in the opposite order and
	// masked it.
	// OAUTH (4) — Phase 23 Sesión 6 (Tier 0 self-auth) + Sesión 8
	// binary-activation fix (2026-10-14). The OAuth tools live in
	// the cmd sub-module (cmd/dark-mem-mcp/internal/oauth) which
	// the parent module cannot import (Go layering: parent → child
	// only). The cmd boot supplies a registrar closure via the
	// OAuthRegistrar hook before calling RegisterAllWithDeps; it
	// runs here, in canonical position, before the completeness
	// check at the end of this function. Without the hook (tests,
	// alternate binaries), the check fails loudly at boot instead
	// of serving a registry that silently lacks judge_options —
	// that fail-closed behavior is intentional (R12 spirit).
	if OAuthRegistrar != nil {
		OAuthRegistrar(reg)
	}
	// CONTEXT (4) — read-only, no orchestrator needed (orchestrator
	// only used for write paths). 5A.ii.b.2.c adds `recall` (29th tool).
	RegisterContext(reg, nil, st)
	// AGENT_MEMORY (6) — v2.1.0 (Mem0-aligned data plane). All six
	// tools go through the orchestrator (write paths: save/update/
	// archive; read paths: list/get/recall). Positioned between CONTEXT
	// and MINDSET per spec D-12 / BRIDGE_AND_COEXISTENCE.md §3.
	RegisterAgentMemory(reg, orch, st)
	// Phase 9 alpha.20 Chunk 8.4: prograph_query lives in AGENT_MEMORY
	// (semantic sibling of agent_memory_recall — both are recall-shape
	// tools). ADR-015 2-layer entity extraction BFS. RegisterPrograph
	// returns an error only for nil reg/st; both are checked at boot.
	if err := RegisterPrograph(reg, st); err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: RegisterPrograph: %w", err)
	}
	// Phase 9 alpha.20 Chunk 8.7: mark_superseded + recall_bitemporal
	// also sit in AGENT_MEMORY (sibling of prograph_query — all three
	// are alpha.20 recall-shape tools). ADR-014 lite bitemporal:
	// supersession transitions + as-of time-travel query. Both tools
	// unconditionally registered (canonical surface requirement,
	// mirrors Chunk 8.4 + 8.5 conventions).
	if err := RegisterBitemporal(reg, st); err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: RegisterBitemporal: %w", err)
	}
	// MINDSET (1) — v2.7.0-alpha. Procedural composition with
	// judge-validated subagent system prompts. Uses agent_memory
	// rows as TTL cache (kind=context, tags=mindset-cache, expires_at
	// honored in orchestrator). Composition + validation both go
	// through the Judge orchestrator (eval_type=mindset_compose +
	// eval_type=mindset_quality) for full audit trail.
	RegisterMindset(reg, orch, st)
	// DELEGATION (1) — Phase 9 alpha.20 Chunk 8.1: routed via
	// RegisterDelegationWithBackend. Backend = v4alpha (default) or
	// v2 (DARK_DELEGATION_BACKEND=v2). When delegateBackend is nil
	// AND backend=v4alpha, the adapter falls back to needs_human
	// with alternatives[] (does NOT silently downgrade to v2 — the
	// operator sees the failure mode and can pick fallback-plan).
	// Chunk 7.1 (EXTRACT) + Chunk 7.2 (CURATE subagent_register)
	// from alpha.19 are now reachable through the v3 MCP surface.
	RegisterDelegationWithBackend(reg, orch, st, delegateBackend)
	// LLM_CONFIG (4) — v2.20.0 (spec 1188 T7). llm_key_add /
	// llm_key_list / llm_key_remove / llm_provider_status. Pure
	// operators over the OS keystore + health registry + failover
	// chain. Registered after DELEGATION and before JUDGE (the
	// consumer of these providers). Needs no Store or Orchestrator
	// directly — it uses orchestration.DefaultKeyStore() and
	// DefaultFailoverClient() singletons at call time.
	RegisterLLMConfig(reg)
	// LLM_BIND (2) — Phase 14 T-303 (2026-10-06). llm_provider_bind
	// persists to the active project's NLIConfig JSON blob;
	// llm_provider_probe sends a tiny /v1/chat/completions
	// connectivity probe (system='reply with pong'). No LLM call is
	// made by either tool — both are pure operators over persisted
	// state + HTTP probe traffic. Registered right after LLM_CONFIG
	// (its keystore sister) and before JUDGE (the consumer of the
	// bindings). Advances the canonical surface from 71 tools / 19
	// namespaces to 73 tools / 20 namespaces.
	llmBindCanonicalStore = st
	RegisterLLMBind(reg)
	// EMBEDDER (1) — v2.9.0-alpha PR-2. Hybrid retrieval consent gate.
	// The handler casts st to an embedder-introspector interface so
	// stores without the embedder field still register the tool with
	// a no-embedder fallback (status="ask" — correct: no embedder →
	// ask the user). Per row 164 §3, the tool surfaces the verbatim
	// prompt text the harness's LLM should display to the operator
	// when dark-memory boots without a detected provider.
	RegisterEmbedderSetup(reg, st)
	// 5A.ii.b.2.c.1 (v2.0.1): construct the FrameSource ONCE at boot
	// and share it between the recall tool and the Gate (server.Gate).
	// Pre-2.0.1, recall built a fresh CachedSource per invocation; that
	// worked because the cache was stateless, but it paid the cost of
	// composing a fresh StoreSource each time (one Store.GetVLPState +
	// one Store.ListSDDEvaluations + one Store.GetConstitution per call).
	// The singleton construction moves those three reads to boot, so
	// per-call cost is one GetFrame (or cache hit).
	src, err := recall.NewSingleton(st, safety, nil)
	if err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: recall.NewSingleton: %w", err)
	}
	RegisterRecall(reg, st, safety, src)
	// JUDGE (4) — v2.17.0: +judge_list_personas (spec 1155) for
	// enumerating the registered persona registry. The 4 tools are
	// judge, consensus, judgment_history, judge_list_personas.
	RegisterJudge(reg, orch, st)
	// POLICY (2)
	RegisterPolicy(reg, orch, st)
	// OBSERVABILITY (4-6) — v1.3.0 grew from 3 to 4 with health_ping;
	// v4.0.0-alpha.20 (Chunk 8.5) grew from 4 to 6 with audit_export
	// + audit_verify (ADR-016 + ADR-018). The audit tools are
	// registered when DARK_AUDIT_HMAC_KEY is set; otherwise they're
	// silently skipped (legacy behavior for operators who don't care
	// about audit chain verification). The keyring is constructed
	// here from the env var so callers don't need to thread it through.
	auditKr, _ := audit.KeyringFromEnv(os.Getenv("DARK_AUDIT_HMAC_KEY"))
	if len(auditKr.IDs()) > 0 {
		RegisterObservabilityWithKeyring(reg, orch, st, auditKr)
	} else {
		RegisterObservability(reg, orch, st)
	}
	// ERROR_OBS (4) — v2.11.0 (spec 757, Wave 5D). Error Observatory
	// backlog + triage: error_list, error_get, error_summary,
	// error_resolve. Store-bound (no orchestrator — the Store exposes
	// the CRUD contract directly). Positioned right after
	// OBSERVABILITY because it IS observability — the durable error
	// plane that the other observability tools surface.
	RegisterErrorObservatory(reg, st)

	// EVENTS (2) — v4.0.0-alpha.23 (Phase 12 T-105, 2026-10-04).
	// event_log (filterable list) + event_replay (tree expansion by
	// root_event_id). Read-only observability over the polymorphic
	// events table (schema v32, single table for modifications +
	// progress). Positioned right after ERROR_OBS as another
	// observability surface (events IS observability — the
	// forensic audit log). Both tools are nil-orchestrator;
	// Store-bound (the events table is the data layer).
	RegisterEventsTools(reg, st)
	// ADMIN (3) — read-only or schema-only, no orchestrator needed.
	RegisterAdmin(reg, nil, st)

	// L6-VLP (1) — DMAP v1.1 spec 193. Construct the VLP UseCase from
	// the Store at boot time: Persistence + Auditor + UseCase are all
	// pure composition over Store (no extra config required). If any
	// construction step fails, fail boot rather than silently disabling
	// the L6 wire tool.
	persistence, err := vlp.NewPersistence(st)
	if err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: vlp.NewPersistence: %w", err)
	}
	auditor, err := vlp.NewAuditor(st)
	if err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: vlp.NewAuditor: %w", err)
	}
	uc, err := vlp.NewUseCase(persistence, auditor)
	if err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: vlp.NewUseCase: %w", err)
	}
	// v2.13.0 (spec 952 T1): wire the VLP UseCase into the
	// Orchestrator so PublishVibe / VibeSpec / SessionStart
	// auto-emit VLP events and keep the vibe-loop state in sync
	// with data-plane operations. Best-effort: the orch layer
	// handles nil uc gracefully (no-op on VLP events).
	orch.WithVLP(uc)
	RegisterVLP(reg, uc)

	// JUDGE_UTIL (7) — v4.0.0-alpha.22 (Phase 11 T-402, 2026-10-03).
	// The 7 deterministic primitives (T5 normalizer, override validator,
	// pattern catalog, Ed25519 verify, SHA-256 verify, W3C trace
	// generator, trace validator) that complement the LLM-backed judge
	// pipeline. Previously only reachable through the v4alpha MCP
	// server (DARK_MEM_BRIDGE=v4alpha); now wired into v3 single-binary
	// mode. Closes OD7 tests (d) + (i) from "partial" to PASS.
	// Pure functions — no Store, no Orchestrator, no audit row emitted.
	RegisterJudgeUtil(reg)

	// L7-REDTEAM (3) — armed-mode optional. RegisterRedTeam panics
	// / errors if DARK_REDTEAM != "armed", so the un-armed server
	// gets exactly the canonical surface (count derived from
	// canonicalToolOrder below; no hardcoded number) and the armed
	// server gets canonical + 3 redteam extras. The redteam tools are
	// NOT in the canonical order — they are namespace extras that
	// tools/list emits after the canonical set.
	redteamArmed := false
	if err := RegisterRedTeam(reg, st); err != nil {
		// ErrArmedRequired is the EXPECTED return when the operator
		// has not flipped DARK_REDTEAM=armed. Log it as info, not
		// as an error, so the un-armed boot is silent.
		if errors.Is(err, store.ErrArmedRequired) {
			// not armed — that's fine, surface stays canonical-only.
		} else {
			return nil, fmt.Errorf("tools: RegisterAll: RegisterRedTeam: %w", err)
		}
	} else {
		redteamArmed = true
	}

	// PLAN (3) — SPEC-194. Registered LAST, after every other
	// namespace (redteam included): RegisterPlan builds the BM25
	// ranker corpus from the registry as it exists at call time, and
	// the corpus must be the WHOLE canonical surface — a plan that
	// intends to write memory must be able to see agent_memory_save
	// among its candidates.
	if err := RegisterPlan(reg, orch); err != nil {
		return nil, fmt.Errorf("tools: RegisterAll: RegisterPlan: %w", err)
	}

	// v1.3.0: feed the runtime context that dark_memory_health_ping
	// reads into the package globals. The server config (name,
	// version, coexistence group, driver label, DSN path) is installed
	// by main.go via SetRuntimeContext() before RegisterAll runs.
	// Here we only compute the registry counts so health_ping can
	// report "how many tools am I advertising right now".
	SetRegistryCounts(
		len(reg.ListCanonical()),
		reg.CountExtras(),
		redteamArmed,
	)

	// Sanity check: registry must contain every canonical tool after
	// Register*. If a tool was forgotten, fail loudly at boot rather
	// than at request time. The expected count is len(canonicalToolOrder)
	// — derived, never hardcoded (historical bumps are documented in
	// registry.go's canonicalNamespaces comments).
	canonical := CanonicalOrder()
	for _, name := range canonical {
		if reg.Get(name) == nil {
			return nil, fmt.Errorf("tools: RegisterAll: missing tool %q (canonical order violation)", name)
		}
	}
	// Count is derived from the canonical order — never hardcoded — so
	// the guard can't drift when the surface grows.
	if got := len(reg.ListCanonical()); got != len(canonicalToolOrder) {
		return nil, fmt.Errorf("tools: RegisterAll: expected %d tools, got %d", len(canonicalToolOrder), got)
	}
	return src, nil
}
