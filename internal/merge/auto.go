package merge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
)

const idleLimit = 10 * time.Minute

// runClient is shared by every worker of a run and stops them all: once it has
// an error, it sends nothing more. It stops on rate limits, transport and
// discovery errors. A refused mutation belongs to its PR and can be retried
// after GitHub's state changes.
type runClient struct {
	Doer
	ctx            context.Context
	onlyRateLimits bool // a single pass goes on after other errors
	mu             sync.Mutex
	err            error
}

// stopped returns the error that ended the run, or nil.
func (c *runClient) stopped() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = c.ctx.Err()
	}
	return c.err
}

func (c *runClient) stop(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
	}
}

func (c *runClient) Do(q string, vars map[string]any, out any) error {
	if err := c.stopped(); err != nil {
		return err
	}
	mutation := strings.HasPrefix(q, "mutation")
	ctx := c.ctx
	if mutation {
		// Ctrl+C must not hide the outcome of a change that is already sent.
		ctx = context.WithoutCancel(ctx)
	}
	var err error
	if client, ok := c.Doer.(*api.GraphQLClient); ok {
		err = client.DoWithContext(ctx, q, vars, out)
	} else {
		err = c.Doer.Do(q, vars, out)
	}
	if err != nil && (isRateLimit(err) || (!c.onlyRateLimits && !(mutation && refused(err)))) {
		c.stop(err)
	}
	return err
}

// refused reports whether GitHub answered and turned this one change down.
func refused(err error) bool {
	var gql *api.GraphQLError
	if !errors.As(err, &gql) {
		return false
	}
	for _, e := range gql.Errors {
		if e.Type == "INTERNAL" {
			return false
		}
	}
	return true
}

// isRateLimit recognises GitHub's primary and secondary rate limits. They come
// as HTTP 403 or 429, or as HTTP 200 with a GraphQL error.
func isRateLimit(err error) bool {
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode == http.StatusTooManyRequests {
		return true
	}
	var gql *api.GraphQLError
	if errors.As(err, &gql) {
		for _, e := range gql.Errors {
			if e.Type == "RATE_LIMITED" {
				return true
			}
		}
	}
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "rate limit") || strings.Contains(s, "submitted too quickly")
}

// RunAuto keeps results in discovery order, replacing each PR's outcome
// in place. A disappearing PR may have merged, closed or lost a label.
// Like Execute, each round handles repositories in parallel.
func RunAuto(ctx context.Context, client Doer, items []Item, o Options, reload func(Doer) ([]Repo, error), report *Report) error {
	c := &runClient{Doer: client, ctx: ctx}
	defer func() {
		if err := c.stopped(); err != nil && isRateLimit(err) {
			for i := range report.Results {
				if report.Results[i].Reason == notAttempted {
					report.Results[i].Reason += ": rate limited"
				}
			}
		}
	}()
	o.rebases, o.enabled = &notes{}, &notes{}
	index := map[string]int{}
	counts := map[string]int{}
	for _, name := range report.Repos {
		counts[name] = 0
	}
	var tracked []Item
	deadline := time.Now().Add(idleLimit)
	status := func(msg string) {
		if o.Status != nil {
			o.Status(msg)
		}
	}
	expired := func() bool {
		if time.Now().Before(deadline) {
			return false
		}
		status("Stopped after 10m without a merge.")
		return true
	}
	for {
		productive := false
		listed := map[string]bool{}
		for _, it := range items {
			id := it.PR.ID
			if i, ok := index[id]; ok {
				tracked[i] = it
			} else {
				name := it.Repo.FullName()
				if counts[name] >= o.Limit {
					continue
				}
				counts[name]++
				index[id] = len(tracked)
				tracked = append(tracked, it)
				report.Results = append(report.Results, result(it, ActSkipped, notAttempted))
			}
			listed[id] = true
		}
		remaining := 0
		timedOut := false
		var mu sync.Mutex // guards deadline and the variables of this round
		eachRepo(tracked, func(indexes []int) {
			for _, i := range indexes {
				it, prev := tracked[i], report.Results[i]
				mu.Lock()
				timedOut = timedOut || !time.Now().Before(deadline)
				halt := timedOut
				mu.Unlock()
				if halt || c.stopped() != nil {
					return
				}
				if prev.Action == ActMerged {
					continue
				}
				var res Result
				if listed[it.PR.ID] {
					res = executeOne(c, it, false, o)
				} else {
					if prev.Action == ActSkipped && (prev.Reason == "already closed" || prev.Reason == "no longer matches") {
						continue
					}
					p, err := GetPR(c, it.PR.ID)
					if err != nil {
						c.stop(err)
						return
					}
					it.PR = p
					switch p.State {
					case "MERGED":
						res = observedMerge(c, it, o)
					case "CLOSED":
						res = result(it, ActSkipped, "already closed")
					default:
						res = result(it, ActSkipped, "no longer matches")
					}
				}
				report.Results[i] = res
				mu.Lock()
				if res.Action == ActMerged {
					productive = true
					deadline = time.Now().Add(idleLimit)
				} else if res.Action != ActSkipped || (res.Reason != "draft" && res.Reason != "already closed" && res.Reason != "no longer matches") {
					remaining++
				}
				if o.Progress != nil && prev != res {
					o.Progress(res)
				}
				mu.Unlock()
			}
		})
		if err := c.stopped(); err != nil {
			return err
		}
		if timedOut && expired() {
			return nil
		}
		if !productive && remaining == 0 {
			return nil
		}
		if productive {
			status(fmt.Sprintf("%d remaining. Refreshing matching pull requests...", remaining))
		} else {
			if expired() {
				return nil
			}
			left := time.Until(deadline)
			wait := min(left, 30*time.Second)
			status(fmt.Sprintf("%d remaining. Retrying in %s (%s until timeout).", remaining, wait.Round(time.Second), left.Round(time.Second)))
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			if expired() {
				return nil
			}
		}
		repos, err := reload(c)
		if err != nil {
			return err
		}
		for _, r := range repos {
			if _, ok := counts[r.FullName()]; !ok {
				counts[r.FullName()] = 0
				report.Repos = append(report.Repos, r.FullName())
			}
		}
		items, report.Errors = Plan(c, repos, o)
		if len(report.Errors) > 0 {
			return errors.New(report.Errors[0].Error)
		}
	}
}
