// Package claudeconf reads the facts Claude Code already records locally, so
// the status line does not have to ask anyone for them. Nothing here writes,
// and nothing here reaches the network (§4).
package claudeconf

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// RenewalDays reports how many days until the subscription renews, or nil when
// the answer is not knowable. Claude subscriptions renew on the monthly
// anniversary of signup, which Claude Code records in ~/.claude.json.
//
// This reader is uncached; the cache service arrives with the other external
// readers.
func RenewalDays(home string, now time.Time) *int {
	if home == "" {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		return nil
	}
	var doc struct {
		OAuthAccount struct {
			SubscriptionCreatedAt string `json:"subscriptionCreatedAt"`
		} `json:"oauthAccount"`
	}
	if json.Unmarshal(b, &doc) != nil || doc.OAuthAccount.SubscriptionCreatedAt == "" {
		return nil
	}
	// An offset is required: a timestamp without one cannot be compared to a
	// real instant without inventing a timezone.
	start, err := time.Parse(time.RFC3339, doc.OAuthAccount.SubscriptionCreatedAt)
	if err != nil {
		return nil
	}

	now = now.UTC()
	next := nextAnniversary(start.UTC(), now)
	seconds := int64(next.Sub(now).Seconds())
	days := int(ceilDiv(seconds, 86400))
	if days < 0 {
		days = 0
	}
	return &days
}

// nextAnniversary is the first monthly anniversary of start strictly after
// now.
func nextAnniversary(start, now time.Time) time.Time {
	y, m := now.Year(), now.Month()
	var next time.Time
	for i := 0; i < 2; i++ {
		next = onDayOfMonth(start, y, m)
		if next.After(now) {
			break
		}
		if m == time.December {
			y, m = y+1, time.January
		} else {
			m++
		}
	}
	return next
}

// onDayOfMonth places start's day-of-month and time into (y, m). A signup on
// the 31st has no anniversary in February, so it falls back to the 28th rather
// than spilling into the next month.
func onDayOfMonth(start time.Time, y int, m time.Month) time.Time {
	day := start.Day()
	if day > daysIn(y, m) {
		day = 28
	}
	return time.Date(y, m, day, start.Hour(), start.Minute(), start.Second(),
		start.Nanosecond(), time.UTC)
}

func daysIn(y int, m time.Month) int {
	return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func ceilDiv(a, b int64) int64 {
	q := a / b
	if a%b != 0 && (a > 0) == (b > 0) {
		q++
	}
	return q
}
