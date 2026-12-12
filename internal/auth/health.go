// SPDX-License-Identifier: AGPL-3.0-only

package auth

import (
	"encoding/json"
	"strconv"
	"time"
)

type poolCounts struct {
	Total   int `json:"total"`
	Limited int `json:"limited"`
}

type health struct {
	Sessions struct {
		poolCounts
		OAuth  poolCounts `json:"oauth"`
		Cookie poolCounts `json:"cookie"`
		Guest  struct {
			poolCounts
			PendingRotation int `json:"pendingRotation"`
			PoolSize        int `json:"poolSize"`
		} `json:"guest"`
		Oldest  string `json:"oldest"`
		Newest  string `json:"newest"`
		Average string `json:"average"`
	} `json:"sessions"`
	Requests struct {
		Total int            `json:"total"`
		APIs  map[string]int `json:"apis"`
	} `json:"requests"`
}

func formatEpoch(sec int64) string {
	return time.Unix(sec, 0).Format("2006-01-02T15:04:05-07:00")
}

// HealthJSON counts requests in the current rate limit windows for /.health.
func HealthJSON() []byte {
	var h health
	h.Requests.APIs = make(map[string]int)
	limited := make(map[int64]bool)
	now := now()
	oldest, newest, average := now, int64(0), int64(0)
	countRequests := func(s *Session, prefix string) {
		for api, rl := range s.apis {
			if rl.Reset >= now {
				n := rl.Limit - rl.Remaining
				h.Requests.APIs[prefix+api] += n
				h.Requests.Total += n
			}
		}
	}

	// Snapshot the counters under the pool lock. Format and encode outside it.
	mu.Lock()
	pools := &h.Sessions
	pools.Total = len(sessionPool)
	for _, s := range sessionPool {
		created := ((s.ID >> 22) + 1288834974657) / 1000
		oldest = min(oldest, created)
		newest = max(newest, created)
		average += created

		pool := &pools.OAuth
		if s.Kind == Cookie {
			pool = &pools.Cookie
		}
		pool.Total++
		if s.limited {
			limited[s.ID] = true
			pool.Limited++
		}
		countRequests(s, "")
	}

	pools.Guest.Total = len(guestPool)
	pools.Guest.PoolSize = guestPoolSize
	for _, s := range guestPool {
		if s.limited {
			pools.Guest.Limited++
		}
		if needsRotation(s) {
			pools.Guest.PendingRotation++
		}
		countRequests(s, "guest:")
	}
	mu.Unlock()

	pools.Limited = len(limited)
	if pools.Total > 0 {
		average /= int64(pools.Total)
	} else {
		oldest = 0
	}
	pools.Oldest = formatEpoch(oldest)
	pools.Newest = formatEpoch(newest)
	pools.Average = formatEpoch(average)
	out, _ := json.Marshal(h)
	return out
}

// DebugJSON includes only masked IDs, counters and rate limits. Never
// serialize Session itself because it contains credentials.
func DebugJSON() []byte {
	type limit struct {
		Remaining int   `json:"remaining"`
		Reset     int64 `json:"reset"`
	}
	now := now()
	snapshot := func(s *Session) map[string]any {
		apis := make(map[string]limit, len(s.apis))
		for api, rl := range s.apis {
			if rl.Reset > now {
				apis[api] = limit{rl.Remaining, rl.Reset}
			}
		}
		entry := map[string]any{"kind": s.Kind.String(), "apis": apis, "pending": s.pending}
		if s.limited {
			entry["limited"] = true
		}
		return entry
	}

	mu.Lock()
	list := make(map[string]any, len(sessionPool)+len(guestPool))
	for i, s := range sessionPool {
		id := strconv.FormatInt(s.ID, 10)
		if len(id) > 4 {
			id = "..." + id[len(id)-4:]
		}
		entry := snapshot(s)
		entry["userId"] = id
		if s.suspended {
			entry["suspended"] = true
		}
		list["acct-"+strconv.Itoa(i)] = entry
	}
	for i, s := range guestPool {
		entry := snapshot(s)
		entry["requests"] = s.guestReqs
		entry["ageSeconds"] = now - s.guestCreated
		entry["needsRotation"] = needsRotation(s)
		list["guest-"+strconv.Itoa(i)] = entry
	}
	mu.Unlock()
	out, _ := json.Marshal(list)
	return out
}
