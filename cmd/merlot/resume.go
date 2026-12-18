package main

import (
	"errors"
	"fmt"

	"github.com/tanjjji/merlot/internal/agent"
	"github.com/tanjjji/merlot/internal/session"
)

type resumed struct {
	notice   string
	warnings []string
	restored bool
}

func resumeSession(sw *switcher, sessions *session.Writer, root, workDir, id string) (resumed, error) {
	if sessions == nil {
		return resumed{}, errors.New("sessions are off in settings.json: set sessions.enabled to true to resume one")
	}

	var info session.Info
	if id == "" {
		latest, found, err := session.Latest(root, workDir)
		if err != nil {
			return resumed{}, err
		}
		if !found {
			return resumed{notice: "no saved session for this project yet: starting a new one"}, nil
		}
		info = latest
	} else {
		found, err := session.Find(root, workDir, id)
		if err != nil {
			return resumed{}, err
		}
		info = found
	}
	return restoreSession(sw, sessions, info)
}

func restoreSession(sw *switcher, sessions *session.Writer, info session.Info) (resumed, error) {
	t, err := session.Load(info.Path)
	if err != nil {
		return resumed{}, err
	}
	if t.Model.API != sw.active.api {
		return resumed{}, fmt.Errorf("session %s was recorded with api %s (%s/%s) but the active model %s/%s uses api %s: switch with /model to a model that uses api %s, then resume again",
			t.ID, t.Model.API, t.Model.Provider, t.Model.Name, sw.active.provider, sw.active.model, sw.active.api, t.Model.API)
	}

	if err := sessions.Continue(t); err != nil {
		return resumed{}, err
	}
	sessions.SetModel(sw.activeModel())
	closed := sw.agent.Restore(agent.Restored{
		Messages:          t.Messages,
		LastUsage:         t.LastUsage,
		LastUsageMessages: t.LastUsageMessages,
		SessionUsage:      t.SessionUsage,
	})

	warnings := t.Warnings
	if closed > 0 {
		warnings = append(warnings, fmt.Sprintf("session %s ended while %s running: marked as failed", t.ID, plural(closed, "tool call was", "tool calls were")))
	}
	return resumed{
		notice:   fmt.Sprintf("resumed session %s · %s", t.ID, plural(len(t.Messages), "message", "messages")),
		warnings: warnings,
		restored: true,
	}, nil
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
