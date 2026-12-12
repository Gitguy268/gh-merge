package merge

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"
)

const idleLimit = 10 * time.Minute

// Stop on transport, discovery and rate-limit errors. A refused mutation
// belongs to its PR and can be retried after GitHub's state changes.
type autoClient struct {
	Doer
	ctx context.Context
	err error
}

func (c *autoClient) Do(q string, vars map[string]any, out any) error {
	if c.err != nil {
		return c.err
	}
	if err := c.ctx.Err(); err != nil {
		c.err = err
		return err
	}
	var err error
	if client, ok := c.Doer.(*api.GraphQLClient); ok {
		err = client.DoWithContext(c.ctx, q, vars, out)
	} else {
		err = c.Doer.Do(q, vars, out)
	}
	if err == nil {
		return nil
	}
	var gql *api.GraphQLError
	if strings.HasPrefix(q, "mutation") && errors.As(err, &gql) {
		for _, e := range gql.Errors {
			if e.Type == "RATE_LIMITED" || strings.Contains(strings.ToLower(e.Message), "rate limit") || e.Type == "INTERNAL" {
				c.err = err
			}
		}
	} else {
		c.err = err
	}
	return err
}

// RunAuto keeps results in discovery order, replacing each PR's outcome
// in place. A disappearing PR may have merged, closed or lost a label.
func RunAuto(ctx context.Context, client Doer, items []Item, o Options, reload func(Doer) ([]Repo, error), report *Report) error {
	c := &autoClient{Doer: client, ctx: ctx}
	o.rebases = make(map[string]string)
	o.enabled = make(map[string]string)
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
				report.Results = append(report.Results, result(it, ActSkipped, "not attempted"))
			}
			listed[id] = true
		}
		remaining := 0
		for i, it := range tracked {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if expired() {
				return nil
			}
			prev := report.Results[i]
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
					return err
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
			if res.Action == ActMerged {
				productive = true
				deadline = time.Now().Add(idleLimit)
			} else if res.Action != ActSkipped || (res.Reason != "draft" && res.Reason != "already closed" && res.Reason != "no longer matches") {
				remaining++
			}
			report.Results[i] = res
			if o.Progress != nil && prev != res {
				o.Progress(res)
			}
			if c.err != nil {
				return c.err
			}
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
