package main

import (
	"testing"

	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/google"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
)

func setConfig(t *testing.T, kind, baseURL, model string) {
	t.Helper()
	t.Setenv("MODEL_PROVIDER", kind)
	t.Setenv("MODEL_BASE_URL", baseURL)
	t.Setenv("MODEL_API_KEY", "")
	t.Setenv("MODEL_NAME", model)
}

func TestBuildProvider(t *testing.T) {
	t.Run("anthropic", func(t *testing.T) {
		setConfig(t, "anthropic", "http://example", "some-model")
		p, err := buildProvider()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := p.(*anthropic.Adapter); !ok {
			t.Errorf("got %T, want *anthropic.Adapter", p)
		}
	})

	t.Run("openai", func(t *testing.T) {
		setConfig(t, "openai", "http://example/v1", "some-model")
		p, err := buildProvider()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := p.(*openaicompat.Adapter); !ok {
			t.Errorf("got %T, want *openaicompat.Adapter", p)
		}
	})

	t.Run("google", func(t *testing.T) {
		setConfig(t, "google", "http://example/v1beta", "some-model")
		p, err := buildProvider()
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := p.(*google.Adapter); !ok {
			t.Errorf("got %T, want *google.Adapter", p)
		}
	})

	failures := []struct {
		name, kind, baseURL, model string
	}{
		{"unknown provider", "other", "http://example", "some-model"},
		{"empty provider", "", "http://example", "some-model"},
		{"missing base url", "anthropic", "", "some-model"},
		{"missing model", "openai", "http://example/v1", ""},
	}
	for _, tc := range failures {
		t.Run(tc.name, func(t *testing.T) {
			setConfig(t, tc.kind, tc.baseURL, tc.model)
			if _, err := buildProvider(); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
