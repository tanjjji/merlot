package main

import (
	"testing"

	"github.com/tanjjji/merlot/internal/provider/anthropic"
	"github.com/tanjjji/merlot/internal/provider/google"
	"github.com/tanjjji/merlot/internal/provider/openaicompat"
)

func TestBuild(t *testing.T) {
	cases := []struct {
		api   string
		check func(any) bool
	}{
		{"anthropic", func(p any) bool { _, ok := p.(*anthropic.Adapter); return ok }},
		{"openai", func(p any) bool { _, ok := p.(*openaicompat.Adapter); return ok }},
		{"google", func(p any) bool { _, ok := p.(*google.Adapter); return ok }},
	}
	for _, tc := range cases {
		t.Run(tc.api, func(t *testing.T) {
			p, err := build(target{api: tc.api, baseURL: "http://example", model: "m"})
			if err != nil {
				t.Fatal(err)
			}
			if !tc.check(p) {
				t.Errorf("unexpected adapter %T", p)
			}
		})
	}

	if _, err := build(target{api: "other", baseURL: "http://example", model: "m"}); err == nil {
		t.Error("expected an error for an unknown api")
	}
}

func setEnv(t *testing.T, kind, baseURL, model string) {
	t.Helper()
	t.Setenv("MODEL_PROVIDER", kind)
	t.Setenv("MODEL_BASE_URL", baseURL)
	t.Setenv("MODEL_API_KEY", "")
	t.Setenv("MODEL_NAME", model)
}

func TestEnvTarget(t *testing.T) {
	t.Run("unset", func(t *testing.T) {
		setEnv(t, "", "", "")
		got, err := envTarget()
		if err != nil || got != nil {
			t.Errorf("got %+v, %v; want nil, nil", got, err)
		}
	})

	t.Run("set", func(t *testing.T) {
		setEnv(t, "openai", "http://example/v1", "some-model")
		got, err := envTarget()
		if err != nil {
			t.Fatal(err)
		}
		if got.provider != "env" || got.api != "openai" || got.model != "some-model" {
			t.Errorf("unexpected target %+v", got)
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
			setEnv(t, tc.kind, tc.baseURL, tc.model)
			if _, err := envTarget(); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
