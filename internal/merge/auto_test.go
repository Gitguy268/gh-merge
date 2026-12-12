package merge_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gitguy268/gh-merge/internal/fakegh"
	"github.com/Gitguy268/gh-merge/internal/merge"
)

func runAuto(t *testing.T, ctx context.Context, s *fakegh.Server, o merge.Options) ([]merge.Result, error) {
	t.Helper()
	o.Auto = true
	o.Limit = 100
	items, errs := merge.Plan(s, repos(t, s), o)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	var report merge.Report
	err := merge.RunAuto(ctx, s, items, o, func(c merge.Doer) ([]merge.Repo, error) { return merge.OwnerRepos(c, "me") }, &report)
	return report.Results, err
}

func TestAutoRebaseAndUnknown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		s := server()
		p := &fakegh.PR{Repo: "me/app", Number: 1, Mergeable: "CONFLICTING", Author: "dependabot"}
		s.PRs = []*fakegh.PR{p, {Repo: "me/app", Number: 2, Author: "someone", Mergeable: "CONFLICTING"}}
		s.Before = func(q string, _ map[string]any) error {
			if time.Since(start) == time.Minute && len(s.Comments) == 1 && p.Mergeable == "CONFLICTING" {
				p.Mergeable = "MERGEABLE"
				p.HeadOID = "rebased"
				p.UnknownReads = 1
				s.PRs[1].Mergeable = "MERGEABLE"
			}
			return nil
		}
		rs, err := runAuto(t, t.Context(), s, merge.Options{RebaseDependabot: true})
		if err != nil || time.Since(start) != time.Minute || len(s.Comments) != 1 || len(s.Merged) != 2 || merge.Count(rs).Merged != 2 || len(rs) != 2 {
			t.Fatalf("elapsed %s, comments %v, results %+v, %v", time.Since(start), s.Comments, rs, err)
		}
	})
}

func TestAutoQueueAndIdleReset(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		s := server()
		p := &fakegh.PR{Repo: "me/app", Number: 1, MergeState: "BLOCKED"}
		s.PRs = []*fakegh.PR{p, {Repo: "me/app", Number: 2, Queued: true}, {Repo: "me/app", Number: 3, Draft: true}}
		s.Before = func(q string, _ map[string]any) error {
			if p.Queued && time.Since(start) >= 9*time.Minute {
				p.State = "MERGED"
			}
			return nil
		}
		var log []string
		rs, err := runAuto(t, t.Context(), s, merge.Options{DeleteBranch: true, Status: func(msg string) { log = append(log, msg) }})
		totals := merge.Count(rs)
		if err != nil || time.Since(start) != 19*time.Minute || len(s.Auto) != 1 || len(s.Deleted) != 1 || len(s.Merged) != 0 || len(rs) != 3 || totals.Merged != 1 || totals.AutoMerge != 1 || totals.Skipped != 1 || !merge.Unmerged(rs) || !strings.Contains(log[0], "2 remaining. Retrying in 30s") || !strings.Contains(log[len(log)-1], "10m without a merge") {
			t.Fatalf("elapsed %s, auto %v deleted %v, results %+v, %v\n%v", time.Since(start), s.Auto, s.Deleted, rs, err, log)
		}
	})
}

func TestAutoInterrupt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		start := time.Now()
		time.AfterFunc(time.Second, cancel)
		s := server()
		s.PRs = []*fakegh.PR{{Repo: "me/app", Number: 1, Author: "dependabot", Mergeable: "CONFLICTING"}}
		rs, err := runAuto(t, ctx, s, merge.Options{})
		if !errors.Is(err, context.Canceled) || time.Since(start) != time.Second || len(s.Comments) != 0 || len(rs) != 1 || rs[0].Reason != "merge conflict" {
			t.Fatalf("elapsed %s, %v, %+v", time.Since(start), err, rs)
		}
	})
}
