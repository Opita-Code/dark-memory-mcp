package orchestration

// ProjectJudgeClient is the LLM client for every generic LLM-backed tool
// (mindset composition, pattern-level evals, delegation). It calls the
// SAME provider binding the drift judge uses: provider_id judge-*, the
// credential from the OS keyring, and the endpoint resolved against that
// credential by v4judge.ResolveEndpoint.
//
// Why this exists: the legacy selector resolved the provider from env
// vars and the catalog default endpoint. On a machine whose judge works
// through the project binding, every other LLM tool could still 401
// against a different endpoint -- two resolutions, one working and one
// broken, is a split brain. There is ONE resolution now; this client is
// its generic protocol (OpenAI-compatible Chat Completions).

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/dark-agents/dark-memory-mcp/internal/llm"
	"github.com/dark-agents/dark-memory-mcp/internal/v4alpha/judge/v4judge"
)

// httpDoer is the narrow HTTP surface the client needs; *http.Client
// satisfies it and tests inject a stub.
type httpDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// ProjectJudgeClient implements llm.JudgeClient over the project's judge
// provider binding.
type ProjectJudgeClient struct {
	cfg v4judge.ProviderConfig
	hc  httpDoer

	resolveOnce sync.Once
	endpoint    string
	resolveErr  error
}

// NewProjectJudgeClient returns a client for cfg. The endpoint is NOT
// resolved here (resolution may probe the network); it is resolved once,
// lazily, on the first Judge call, and the outcome is memoized -- a
// failed first resolution (e.g. a canceled context) is reported on every
// later call instead of being retried silently.
func NewProjectJudgeClient(cfg v4judge.ProviderConfig) *ProjectJudgeClient {
	return &ProjectJudgeClient{cfg: cfg, hc: http.DefaultClient}
}

// WithHTTPClient injects the HTTP transport (tests).
func (c *ProjectJudgeClient) WithHTTPClient(hc httpDoer) *ProjectJudgeClient {
	c.hc = hc
	return c
}

// Name is the bound provider id (e.g. "judge-minimax").
func (c *ProjectJudgeClient) Name() string { return c.cfg.ProviderID }

// errorClient is the selector entry when the project binds a judge
// provider that cannot be used: the failure surfaces on the Judge call
// instead of silently falling back to a DIFFERENT provider (the split
// brain ProjectJudgeClient removes).
type errorClient struct{ err error }

func (e errorClient) Name() string { return "project_judge_unavailable" }

func (e errorClient) Judge(ctx context.Context, req llm.JudgeRequest) (*llm.JudgeResponse, error) {
	return nil, e.err
}

func (c *ProjectJudgeClient) endpointFor(ctx context.Context) (string, error) {
	c.resolveOnce.Do(func() {
		c.endpoint, c.resolveErr = v4judge.ResolveEndpoint(ctx, c.cfg)
	})
	if c.resolveErr != nil {
		return "", c.resolveErr
	}
	return c.endpoint, nil
}

// Judge performs one Chat Completions call against the bound provider.
func (c *ProjectJudgeClient) Judge(ctx context.Context, req llm.JudgeRequest) (*llm.JudgeResponse, error) {
	endpoint, err := c.endpointFor(ctx)
	if err != nil {
		return nil, fmt.Errorf("project judge: resolve endpoint: %w", err)
	}
	if endpoint == "" {
		return nil, fmt.Errorf("project judge: %s has no endpoint", c.cfg.ProviderID)
	}

	system := req.SystemPrompt
	if system == "" {
		system = defaultSystemForEval(req.EvalType)
		if req.VibeCase != "" {
			if rubric := rubricPromptFor(req.VibeCase, req.EvalType); rubric != "" {
				system += "\n\n" + rubric
			}
		}
	}
	// Caller hint > binding model. Omit when unset so the provider uses
	// its server-side default.
	model := req.Model
	if model == "" {
		model = c.cfg.ModelRev
	}

	messages := []map[string]string{{"role": "user", "content": req.ComposeUserContent()}}
	if system != "" {
		messages = append([]map[string]string{{"role": "system", "content": system}}, messages...)
	}
	body := map[string]any{"messages": messages}
	if model != "" {
		body["model"] = model
	}
	bodyBytes, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("project judge: marshal request: %w", err)
	}

	timeout := judgeTimeoutForEval(req.EvalType)
	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("project judge: build request: %w", err)
	}
	httpReq.Header.Set("content-type", "application/json")
	if c.cfg.AuthToken != "" {
		httpReq.Header.Set("authorization", "Bearer "+c.cfg.AuthToken)
	}
	resp, err := c.hc.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("project judge: http: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("project judge: read body: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		// The credential is never echoed back.
		return nil, fmt.Errorf("project judge: %s returned http %d: %s", c.cfg.ProviderID, resp.StatusCode, truncateForErr(string(raw), 200))
	}

	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("project judge: parse response: %w", err)
	}
	if len(parsed.Choices) == 0 || strings.TrimSpace(parsed.Choices[0].Message.Content) == "" {
		return nil, fmt.Errorf("project judge: empty completion from %s", c.cfg.ProviderID)
	}
	return &llm.JudgeResponse{
		VerdictJSON: parsed.Choices[0].Message.Content,
		Model:       model,
		Provider:    c.cfg.ProviderID,
	}, nil
}
