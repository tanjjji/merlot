package main

import (
	"fmt"
	"os"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/config"
	"github.com/tanjjji/merlot/internal/provider"
	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/google"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
	"github.com/tanjjji/merlot/internal/session"
	"github.com/tanjjji/merlot/internal/tui"
)

type target struct {
	provider string
	model    string
	api      string
	baseURL  string
	key      string
	keyEnv   string
}

func build(t target) (provider.Provider, error) {
	switch t.api {
	case config.APIAnthropic:
		return &anthropic.Adapter{BaseURL: t.baseURL, APIKey: t.key, Model: t.model}, nil
	case config.APIOpenAI:
		return &openaicompat.Adapter{BaseURL: t.baseURL, APIKey: t.key, Model: t.model}, nil
	case config.APIGoogle:
		return &google.Adapter{BaseURL: t.baseURL, APIKey: t.key, Model: t.model}, nil
	default:
		return nil, fmt.Errorf("api must be %q, %q or %q, got %q", config.APIAnthropic, config.APIOpenAI, config.APIGoogle, t.api)
	}
}

func envTarget() (*target, error) {
	kind := os.Getenv("MODEL_PROVIDER")
	baseURL := os.Getenv("MODEL_BASE_URL")
	model := os.Getenv("MODEL_NAME")
	if kind == "" && baseURL == "" && model == "" {
		return nil, nil
	}

	if !config.ValidAPI(kind) {
		return nil, fmt.Errorf("MODEL_PROVIDER must be %q, %q or %q, got %q", config.APIAnthropic, config.APIOpenAI, config.APIGoogle, kind)
	}
	if baseURL == "" {
		return nil, fmt.Errorf("MODEL_BASE_URL is not set")
	}
	if model == "" {
		return nil, fmt.Errorf("MODEL_NAME is not set")
	}
	return &target{
		provider: config.ReservedProvider,
		model:    model,
		api:      kind,
		baseURL:  baseURL,
		key:      os.Getenv("MODEL_API_KEY"),
	}, nil
}

func entryTarget(e config.Entry) target {
	return target{
		provider: e.Provider,
		model:    e.Model,
		api:      e.API,
		baseURL:  e.BaseURL,
		key:      e.Key(),
		keyEnv:   e.APIKeyEnv,
	}
}

type switcher struct {
	agent       *agent.Agent
	catalog     config.Catalog
	env         *target
	catalogPath string
	statePath   string
	sessions    *session.Writer

	active target
}

func (s *switcher) Models() []tui.ModelEntry {
	var out []tui.ModelEntry
	if s.env != nil {
		out = append(out, tui.ModelEntry{
			Provider: s.env.provider,
			Model:    s.env.model,
			API:      s.env.api,
			Active:   s.isActive(s.env.provider, s.env.model),
		})
	}
	for _, e := range s.catalog.Entries() {
		out = append(out, tui.ModelEntry{
			Provider:   e.Provider,
			Model:      e.Model,
			API:        e.API,
			Active:     s.isActive(e.Provider, e.Model),
			MissingKey: e.MissingKey(),
		})
	}
	return out
}

func (s *switcher) isActive(provider, model string) bool {
	return s.active.provider == provider && s.active.model == model
}

func (s *switcher) resolve(provider, model string) (target, error) {
	if provider == config.ReservedProvider {
		if s.env == nil || s.env.model != model {
			return target{}, fmt.Errorf("unknown model %s/%s", provider, model)
		}
		return *s.env, nil
	}
	e, ok := s.catalog.Find(provider, model)
	if !ok {
		return target{}, fmt.Errorf("unknown model %s/%s", provider, model)
	}
	return entryTarget(e), nil
}

func (s *switcher) Use(provider, model string) (bool, error) {
	t, err := s.resolve(provider, model)
	if err != nil {
		return false, err
	}
	p, err := s.prepare(t)
	if err != nil {
		return false, err
	}
	if t.provider != config.ReservedProvider {
		if err := config.SaveState(s.statePath, config.State{Provider: t.provider, Model: t.model}); err != nil {
			return false, err
		}
	}
	return s.apply(t, p), nil
}

func (s *switcher) prepare(t target) (provider.Provider, error) {
	if t.keyEnv != "" && t.key == "" {
		return nil, fmt.Errorf("%s/%s needs an API key: %s is not set", t.provider, t.model, t.keyEnv)
	}
	p, err := build(t)
	if err != nil {
		return nil, fmt.Errorf("%s/%s: %w", t.provider, t.model, err)
	}
	return p, nil
}

func (s *switcher) apply(t target, p provider.Provider) bool {
	reset := s.active.api != "" && s.active.api != t.api
	if reset {
		s.agent.Reset()
		if s.sessions != nil {
			s.sessions.Rotate()
		}
	}
	s.agent.Provider = p
	s.active = t
	if s.sessions != nil {
		s.sessions.SetModel(s.activeModel())
	}
	return reset
}

func (s *switcher) activeModel() session.Model {
	return session.Model{Provider: s.active.provider, Name: s.active.model, API: s.active.api}
}

func (s *switcher) start(state config.State, hasState bool) (string, error) {
	t, notice, err := s.initial(state, hasState)
	if err != nil {
		return "", err
	}
	p, err := s.prepare(t)
	if err != nil {
		return "", err
	}
	s.apply(t, p)
	return notice, nil
}

func (s *switcher) initial(state config.State, hasState bool) (target, string, error) {
	if s.env != nil {
		return *s.env, "", nil
	}
	if hasState {
		if e, ok := s.catalog.Find(state.Provider, state.Model); ok {
			return entryTarget(e), "", nil
		}
	}

	entries := s.catalog.Entries()
	if len(entries) == 0 {
		return target{}, "", fmt.Errorf("no model configured: add one to %s or set MODEL_PROVIDER, MODEL_BASE_URL and MODEL_NAME", s.catalogPath)
	}
	t := entryTarget(entries[0])

	var notice string
	if hasState {
		notice = fmt.Sprintf("saved model %s/%s is no longer in models.json; using %s/%s", state.Provider, state.Model, t.provider, t.model)
	}
	return t, notice, nil
}
