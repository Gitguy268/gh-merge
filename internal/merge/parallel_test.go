package merge_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gitguy268/gh-merge/internal/fakegh"
	"github.com/Gitguy268/gh-merge/internal/merge"
	"github.com/cli/go-gh/v2/pkg/api"
)

// slow makes every request take a second and records how many overlap.
type slow struct {
	merge.Doer
	mu              sync.Mutex
	now, most, sent int
}

func (d *slow) Do(q string, vars map[string]any, out any) error {
	d.mu.Lock()
	d.sent++
	d.now++
	d.most = max(d.most, d.now)
	d.mu.Unlock()
	time.Sleep(time.Second)
	defer func() { d.mu.Lock(); d.now--; d.mu.Unlock() }()
	return d.Doer.Do(q, vars, out)
}

func manyRepos(repos, prs int) *fakegh.Server {
	s := &fakegh.Server{Login: "me"}
	for r := range repos {
		name := fmt.Sprintf("r%03d", r)
		s.Repos = append(s.Repos, &fakegh.Repo{Owner: "me", Name: name, Squash: true})
		for n := 1; n <= prs; n++ {
			s.PRs = append(s.PRs, &fakegh.PR{Repo: "me/" + name, Number: n})
		}
	}
	return s
}

func plan(t *testing.T, s *fakegh.Server, o merge.Options) []merge.Item {
	t.Helper()
	rs, err := merge.OwnerRepos(s, "me")
	if err != nil {
		t.Fatal(err)
	}
	items, errs := merge.Plan(s, rs, o)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	return items
}

func TestReposMergeInParallelAndPRsInOrder(t *testing.T) {
	for _, auto := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			s := manyRepos(20, 3)
			o, _ := opts()
			o.Auto = auto
			d := &slow{Doer: s}
			busy := false
			o.Progress = func(merge.Result) {
				if busy {
					t.Error("Progress called twice at once")
				}
				busy = true
				runtime.Gosched() // not Sleep: synctest's clock stands still while others wait for a lock
				busy = false
			}
			items := plan(t, s, o)
			start := time.Now()
			var rs []merge.Result
			if auto {
				var report merge.Report
				err := merge.RunAuto(t.Context(), d, items, o, func(c merge.Doer) ([]merge.Repo, error) { return merge.OwnerRepos(c, "me") }, &report)
				if err != nil {
					t.Fatal(err)
				}
				rs = report.Results
			} else {
				rs = merge.Execute(d, items, o)
			}
			// One at a time this takes at least 100 seconds.
			if took := time.Since(start); d.most != 8 || took > 25*time.Second {
				t.Errorf("auto %v: %d requests at once, want 8; took %s", auto, d.most, took)
			}
			for i, r := range rs {
				if want := fmt.Sprintf("me/r%03d", i/3); r.Repo != want || r.Number != i%3+1 || r.Action != merge.ActMerged {
					t.Fatalf("auto %v: result %d = %+v, want %s#%d merged", auto, i, r, want, i%3+1)
				}
			}
			last := map[string]int{}
			for _, m := range s.Merged {
				repo, rest, _ := strings.Cut(m, "#")
				var n int
				fmt.Sscan(rest, &n)
				if n != last[repo]+1 {
					t.Fatalf("auto %v: %s merged after #%d", auto, m, last[repo])
				}
				last[repo] = n
			}
			if len(rs) != 60 || len(s.Merged) != 60 {
				t.Errorf("auto %v: %d results, %d merged", auto, len(rs), len(s.Merged))
			}
		})
	}
}

func TestRateLimitStopsEveryRepo(t *testing.T) {
	limits := map[string]error{
		"primary":    &api.GraphQLError{Errors: []api.GraphQLErrorItem{{Type: "RATE_LIMITED", Message: "API limit"}}},
		"secondary":  &api.HTTPError{StatusCode: 403, Message: "You have exceeded a secondary rate limit"},
		"http 429":   &api.HTTPError{StatusCode: 429},
		"abuse text": &api.GraphQLError{Errors: []api.GraphQLErrorItem{{Message: "was submitted too quickly"}}},
	}
	for name, limit := range limits {
		for _, auto := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s auto=%v", name, auto), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					s := manyRepos(20, 2)
					o, _ := opts()
					o.Auto = auto
					items := plan(t, s, o)
					s.Before = func(q string, _ map[string]any) error {
						if strings.HasPrefix(q, "mutation") && len(s.Merged) == 5 {
							return limit
						}
						return nil
					}
					d := &slow{Doer: s}
					var rs []merge.Result
					if auto {
						var report merge.Report
						if err := merge.RunAuto(t.Context(), d, items, o, nil, &report); !errors.Is(err, limit) {
							t.Fatalf("err = %v", err)
						}
						rs = report.Results
					} else {
						rs = merge.Execute(d, items, o)
					}
					left := 0
					for _, r := range rs {
						if r.Action == merge.ActSkipped && r.Reason == "not attempted: rate limited" {
							left++
						}
					}
					totals := merge.Count(rs)
					// Only the 8 requests already on their way may still arrive.
					if totals.Merged != 5 || totals.Failed == 0 || totals.Failed > 8 || left != 40-5-totals.Failed || d.sent > 24 || !merge.Unmerged(rs) {
						t.Errorf("%+v, %d not attempted, %d requests", totals, left, d.sent)
					}
				})
			})
		}
	}
}

func TestSinglePassGoesOnAfterOtherErrors(t *testing.T) {
	s := manyRepos(3, 1)
	s.PRs[0].MergeError = "Required review missing"
	o, _ := opts()
	items := plan(t, s, o)
	s.Before = func(q string, vars map[string]any) error {
		if vars["id"] == "PR_me/r001_1" {
			return errors.New("connection reset")
		}
		return nil
	}
	if got := actions(merge.Execute(s, items, o)); !reflect.DeepEqual(got, []string{merge.ActFailed, merge.ActFailed, merge.ActMerged}) {
		t.Errorf("actions = %v", got)
	}
}

func TestInterruptReportsMergesInFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := manyRepos(20, 1)
		o, _ := opts()
		o.Auto = true
		items := plan(t, s, o)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(1500*time.Millisecond, cancel) // re-read done, merges under way
		var report merge.Report
		err := merge.RunAuto(ctx, &slow{Doer: s}, items, o, nil, &report)
		if got := merge.Count(report.Results); !errors.Is(err, context.Canceled) || len(s.Merged) != 8 || got.Merged != 8 || got.Skipped != 12 {
			t.Errorf("%v, merged %d, report %+v", err, len(s.Merged), got)
		}
	})
}

func TestOwnerReposFromBothEnds(t *testing.T) {
	for _, n := range []int{1, 100, 101, 160, 200, 250, 401} {
		s := manyRepos(n, 0)
		rs, err := merge.OwnerRepos(s, "me")
		var got, want []string
		for _, r := range rs {
			got = append(got, r.Name)
		}
		for _, r := range s.Repos {
			want = append(want, r.Name)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%d repos: got %d, %v", n, len(got), err)
		}
	}
}
