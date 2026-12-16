// Package orchestration -- project_judge_client_test.go
//
// ONE provider resolution: every generic LLM-backed tool must call the
// same provider binding the drift judge uses (provider_id judge-*, the
// keyring credential and the endpoint resolved against it), never a
// second chain that can point somewhere else.
package orchestration

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dark-agents/dark-memory-mcp/internal/llm"
	"github.com/dark-agents/dark-memory-mcp/internal/v4alpha/judge/v4judge"
)

// captureChatServer records the request it received and answers with a
// Chat Completions body whose content is `answer`.
func captureChatServer(t *testing.T, answer string, seen *http.Request, body *[]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			*seen = *r
		}
		if body != nil {
			*body, _ = io.ReadAll(r.Body)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":` + mustQuote(answer) + `}}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func mustQuote(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestProjectJudgeClient_CallsBoundEndpointWithItsCredential(t *testing.T) {
	var seen http.Request
	var body []byte
	srv := captureChatServer(t, "respuesta-del-modelo", &seen, &body)

	// No catalog provider behind the id -> the configured endpoint is
	// kept verbatim (the operator's deployment).
	cfg := v4judge.ProviderConfig{
		ProviderID: "judge-stub-local",
		Endpoint:   srv.URL + "/v1/chat/completions",
		AuthToken:  "tok-local-test",
		ModelRev:   "modelo-de-prueba",
	}
	c := NewProjectJudgeClient(cfg)

	out, err := c.Judge(context.Background(), llm.JudgeRequest{
		EvalType:     "mindset_compose",
		Content:      "contenido-del-artefacto",
		SystemPrompt: "eres el sistema",
	})
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if seen.URL.Path != "/v1/chat/completions" {
		t.Errorf("path: got %q", seen.URL.Path)
	}
	if got := seen.Header.Get("Authorization"); got != "Bearer tok-local-test" {
		t.Errorf("authorization: got %q", got)
	}
	var payload struct {
		Model    string              `json:"model"`
		Messages []map[string]string `json:"messages"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if payload.Model != "modelo-de-prueba" {
		t.Errorf("model: got %q", payload.Model)
	}
	if len(payload.Messages) != 2 || payload.Messages[0]["role"] != "system" {
		t.Errorf("messages: got %v", payload.Messages)
	}
	if !strings.Contains(payload.Messages[len(payload.Messages)-1]["content"], "contenido-del-artefacto") {
		t.Errorf("user message lost the content: %q", payload.Messages[len(payload.Messages)-1]["content"])
	}
	if out.VerdictJSON != "respuesta-del-modelo" || out.Provider != "judge-stub-local" || out.Model != "modelo-de-prueba" {
		t.Errorf("response: %+v", out)
	}
}

func TestProjectJudgeClient_HTTPErrorDoesNotLeakTheCredential(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid api key"}`))
	}))
	t.Cleanup(srv.Close)
	c := NewProjectJudgeClient(v4judge.ProviderConfig{
		ProviderID: "judge-stub-local",
		Endpoint:   srv.URL + "/v1/chat/completions",
		AuthToken:  "tok-secreto-123",
	})
	_, err := c.Judge(context.Background(), llm.JudgeRequest{EvalType: "mindset_compose", Content: "x"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "http 401") {
		t.Errorf("error should carry the status: %v", err)
	}
	if strings.Contains(err.Error(), "tok-secreto-123") {
		t.Errorf("the credential leaked into the error: %v", err)
	}
}

// The selector must pick the project binding (what the judge uses), not
// the legacy env/catalog chain.
func TestEnsureLLMSelector_UsesProjectBinding(t *testing.T) {
	srv := captureChatServer(t, "ok", nil, nil)
	judgeCredentialStore(t, map[string]string{"judge-stub-test": "sk-test-key"})
	orch := judgeTestOrchestrator(t, judgeProjectWithConfig("judge-stub-test", srv.URL+"/v1/chat/completions"))

	sel := orch.ensureLLMSelector()
	client, err := sel.Select(context.Background(), "mindset_compose")
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	if got := client.Name(); got != "judge-stub-test" {
		t.Errorf("selector picked %q, want the project binding", got)
	}
	if _, err := client.Judge(context.Background(), llm.JudgeRequest{EvalType: "mindset_compose", Content: "x"}); err != nil {
		t.Errorf("bound client should reach the captured server: %v", err)
	}
}

func TestJudge_UsesProjectBinding(t *testing.T) {
	srv := captureChatServer(t, `{"verdict":"aligned","confidence":0.9,"reasoning":"cumple"}`, nil, nil)
	judgeCredentialStore(t, map[string]string{"judge-stub-test": "sk-test-key"})
	orch := judgeTestOrchestrator(t, judgeProjectWithConfig("judge-stub-test", srv.URL+"/v1/chat/completions"))

	out, err := orch.Judge(context.Background(), JudgeInput{
		EvalType:   "pii_detect",
		TargetType: "text",
		TargetID:   "binding-e2e",
		Content:    "sin datos personales",
	})
	if err != nil {
		t.Fatalf("Judge: %v", err)
	}
	if !strings.Contains(out.VerdictJSON, "aligned") {
		t.Errorf("verdict should come from the bound provider: %q", out.VerdictJSON)
	}
}

func TestEnsureLLMSelector_NoBindingKeepsTheLegacyChain(t *testing.T) {
	proj := judgeProjectWithConfig("judge-stub-test", "http://127.0.0.1:1/v1/chat/completions")
	proj.NLIConfig = nil // no judge-* binding at all
	orch := judgeTestOrchestrator(t, proj)
	if got := orch.ensureLLMSelector().ProviderFor("mindset_compose"); got == "judge-stub-test" {
		t.Errorf("without a binding the selector must not use a project client, got %q", got)
	}
}

func TestEnsureLLMSelector_BindingWithoutCredentialFailsLoud(t *testing.T) {
	judgeCredentialStore(t, map[string]string{}) // empty keyring
	t.Setenv("MINIMAX_API_KEY", "")              // and no env-var compatibility key
	t.Setenv("MINIMAX_API_KEY_CN", "")
	orch := judgeTestOrchestrator(t, judgeProjectWithConfig("judge-minimax", "https://api.minimax.io/v1/chat/completions"))
	client, err := orch.ensureLLMSelector().Select(context.Background(), "mindset_compose")
	if err != nil {
		t.Fatalf("Select: %v", err)
	}
	_, jerr := client.Judge(context.Background(), llm.JudgeRequest{EvalType: "mindset_compose", Content: "x"})
	if jerr == nil {
		t.Fatal("expected the missing credential to surface")
	}
	if !strings.Contains(jerr.Error(), "llm_key_add") {
		t.Errorf("error should say how to fix it: %v", jerr)
	}
}
