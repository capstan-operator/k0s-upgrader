package k0supgrade

import (
	"fmt"
	"strings"
	"time"

	"github.com/capstan-operator/k0s-upgrader/api/autopilot"
)

const stallAfter = 30 * time.Minute

func stallOf(plan *autopilot.Plan, now time.Time) string {
	nodes := planNodes(plan)
	var newest time.Time
	for _, node := range nodes {
		if node.LastUpdatedTimestamp.Time.After(newest) {
			newest = node.LastUpdatedTimestamp.Time
		}
	}
	if newest.IsZero() || now.Sub(newest) <= stallAfter {
		return ""
	}

	var waiting []string
	for _, node := range nodes {
		if node.State != signalCompleted {
			waiting = append(waiting, node.Name+" "+node.State)
		}
	}
	if len(waiting) == 0 {
		return ""
	}

	return fmt.Sprintf("no progress for %s: %s", shortDuration(now.Sub(newest)), strings.Join(waiting, ", "))
}

func shortDuration(d time.Duration) string {
	text := d.Round(time.Minute).String()
	text = strings.TrimSuffix(text, "0s")
	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}

	return text
}
