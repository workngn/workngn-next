package publish

import "strconv"

// Count GitHub check runs and legacy commit statuses separately. Missing or
// changing pages invalidate the whole summary rather than reporting a pass.
func (w workspace) checks(commit string) Checks {
	var result Checks
	for _, kind := range []string{"check-runs?filter=latest&", "status?"} {
		seen := map[int64]bool{}
		total := -1
		for page := 1; page <= 50; page++ {
			var response struct {
				Total *int `json:"total_count"`
				SHA   string
				Runs  []struct {
					ID                 int64
					Head               string `json:"head_sha"`
					Status, Conclusion string
				} `json:"check_runs"`
				Statuses []struct {
					ID    int64
					State string
				}
			}
			endpoint := "/commits/" + commit + "/" + kind + "per_page=20&page=" + strconv.Itoa(page)
			if w.api("GET", endpoint, nil, &response) != nil || response.Total == nil {
				return Checks{}
			}
			if total < 0 {
				total = *response.Total
			}
			if total < 0 || total > 1000 || total != *response.Total {
				return Checks{}
			}
			count := min(20, total-len(seen))
			if kind == "status?" {
				if response.SHA != commit || response.Statuses == nil || len(response.Statuses) != count {
					return Checks{}
				}
				for _, s := range response.Statuses {
					if s.ID <= 0 || seen[s.ID] {
						return Checks{}
					}
					seen[s.ID] = true
					switch s.State {
					case "success", "pending", "failure", "error":
						result.count(s.State)
					default:
						return Checks{}
					}
				}
			} else {
				if response.Runs == nil || len(response.Runs) != count {
					return Checks{}
				}
				for _, run := range response.Runs {
					if run.Head != commit || run.ID <= 0 || seen[run.ID] {
						return Checks{}
					}
					seen[run.ID] = true
					switch run.Status {
					case "completed":
						if run.Conclusion == "" || run.Conclusion == "pending" {
							return Checks{}
						}
						result.count(run.Conclusion)
					case "queued", "in_progress", "waiting", "requested", "pending":
						if run.Conclusion != "" {
							return Checks{}
						}
						result.Pending++
					default:
						return Checks{}
					}
				}
			}
			if len(seen) == total {
				break
			}
		}
	}
	result.Known = true
	return result
}

func (c *Checks) count(state string) {
	switch state {
	case "success":
		c.Passed++
	case "failure", "error", "cancelled", "timed_out", "action_required", "startup_failure", "stale":
		c.Failed++
	case "pending":
		c.Pending++
	default:
		c.Other++
	}
}
