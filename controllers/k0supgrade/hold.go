package k0supgrade

import (
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/capstan-operator/capstan"
	"github.com/capstan-operator/capstan/date"

	"github.com/capstan-operator/k0s-upgrader/api/v1alpha1"
)

func hold(r *operator.Request, upgrade *v1alpha1.K0sUpgrade) *operator.Result {
	if upgrade.Spec.Paused {
		setProgressing(upgrade, metav1.ConditionFalse, "Paused", "the upgrade is paused")

		return operator.NotReady("Paused", "the upgrade is paused")
	}

	if upgrade.Spec.Window == nil {
		return nil
	}

	wait, err := untilWindow(upgrade.Spec.Window, date.Now(r))
	if err != nil {
		setProgressing(upgrade, metav1.ConditionFalse, "InvalidWindow", err.Error())

		return operator.NotReady("InvalidWindow", "%s", err)
	}
	if wait == 0 {
		return nil
	}

	setProgressing(upgrade, metav1.ConditionFalse, "WaitingForWindow", "the window opens in "+wait.String())

	return operator.NotReady("WaitingForWindow", "the window opens in %s", wait).RequeueAfter(wait)
}

func untilWindow(window *v1alpha1.Window, now time.Time) (time.Duration, error) {
	zone := window.TimeZone
	if zone == "" {
		zone = "UTC"
	}
	location, err := time.LoadLocation(zone)
	if err != nil {
		return 0, fmt.Errorf("time zone %q: %w", zone, err)
	}
	clock, err := time.ParseInLocation("15:04", window.Start, location)
	if err != nil {
		return 0, fmt.Errorf("start %q: %w", window.Start, err)
	}
	length, err := time.ParseDuration(window.Duration)
	if err != nil || length <= 0 || length > 24*time.Hour {
		return 0, fmt.Errorf("duration %q must be above 0 and at most 24h", window.Duration)
	}

	local := now.In(location)
	opening := func(dayOffset int) time.Time {
		return time.Date(local.Year(), local.Month(), local.Day()+dayOffset, clock.Hour(), clock.Minute(), 0, 0, location)
	}

	for _, offset := range []int{-1, 0} {
		if start := opening(offset); !local.Before(start) && local.Before(start.Add(length)) {
			return 0, nil
		}
	}
	if next := opening(0); local.Before(next) {
		return next.Sub(local), nil
	}

	return opening(1).Sub(local), nil
}
