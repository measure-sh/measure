package cleanup

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
)

// sqlf's Close is not idempotent. It nils the statement buffer then hands it
// to bytebufferpool, so a second Close faults on the nil buffer. Closing a
// statement both with a defer & explicitly on an error branch is exactly that
// double Close, since a defer inside a loop body does not run per iteration,
// it piles up & fires at function return.
func TestNoDeferredAndExplicitClose(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "cleanup.go", nil, 0)
	if err != nil {
		t.Fatalf("failed to parse cleanup.go: %v", err)
	}

	var funcs int

	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}

		funcs++

		deferred := map[string]bool{}
		explicit := map[string]bool{}

		ast.Inspect(fn.Body, func(n ast.Node) bool {
			// a defer inside a nested func literal has its own scope
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}

			switch stmt := n.(type) {
			case *ast.DeferStmt:
				if name, ok := closeTarget(stmt.Call); ok {
					deferred[name] = true
				}
			case *ast.ExprStmt:
				call, ok := stmt.X.(*ast.CallExpr)
				if !ok {
					return true
				}
				if name, ok := closeTarget(call); ok {
					explicit[name] = true
				}
			}

			return true
		})

		for name := range deferred {
			if explicit[name] {
				t.Errorf("%s: %s is closed by both a defer & an explicit call, sqlf Close is not idempotent", fn.Name.Name, name)
			}
		}
	}

	if funcs == 0 {
		t.Fatal("found no functions in cleanup.go, the check is not looking at what it thinks it is")
	}
}

// closeTarget returns the receiver name of an x.Close() call.
func closeTarget(call *ast.CallExpr) (name string, ok bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Close" {
		return "", false
	}

	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}

	return ident.Name, true
}

type fakeS3 struct {
	calls [][]string
	out   *s3.DeleteObjectsOutput
	err   error
}

func (f *fakeS3) DeleteObjects(ctx context.Context, in *s3.DeleteObjectsInput, _ ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error) {
	var keys []string
	for _, o := range in.Delete.Objects {
		keys = append(keys, aws.ToString(o.Key))
	}
	f.calls = append(f.calls, keys)
	if f.err != nil {
		return nil, f.err
	}
	if f.out != nil {
		return f.out, nil
	}
	return &s3.DeleteObjectsOutput{}, nil
}

func makeKeys(n int) []string {
	keys := make([]string, n)
	for i := range keys {
		keys[i] = fmt.Sprintf("k%d", i)
	}
	return keys
}

func TestDeleteS3Attachments(t *testing.T) {
	transportErr := errors.New("boom")
	perKey := &s3.DeleteObjectsOutput{Errors: []types.Error{{Key: aws.String("k0"), Code: aws.String("AccessDenied")}}}

	tests := []struct {
		name      string
		keys      int
		fake      *fakeS3
		wantSizes []int
		wantErrs  []error
	}{
		{"no keys sends nothing", 0, &fakeS3{}, nil, nil},
		{"2500 keys in 3 batches", 2500, &fakeS3{}, []int{1000, 1000, 500}, nil},
		{"per-key errors fail", 10, &fakeS3{out: perKey}, []int{10}, []error{ErrAttachmentDeleteFailure}},
		{"transport error stops later batches", 2500, &fakeS3{err: transportErr}, []int{1000}, []error{ErrAttachmentDeleteFailure, transportErr}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := deleteS3Attachments(context.Background(), tt.fake, "b", makeKeys(tt.keys))

			if len(tt.wantErrs) == 0 && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, want := range tt.wantErrs {
				if !errors.Is(err, want) {
					t.Fatalf("error = %v, want wrapping %v", err, want)
				}
			}
			var sizes []int
			for _, c := range tt.fake.calls {
				sizes = append(sizes, len(c))
			}
			if !slices.Equal(sizes, tt.wantSizes) {
				t.Fatalf("batch sizes = %v, want %v", sizes, tt.wantSizes)
			}
		})
	}
}

func TestEventWindows(t *testing.T) {
	d := func(day, hour int) time.Time { return time.Date(2026, 1, day, hour, 0, 0, 0, time.UTC) }
	epoch := time.Unix(0, 0).UTC()

	tests := []struct {
		name      string
		days      []time.Time
		threshold time.Time
		want      []eventWindow
	}{
		{"empty", nil, d(5, 10), nil},
		{"single day before threshold day", []time.Time{d(2, 0)}, d(5, 10), []eventWindow{{d(2, 0), d(3, 0)}}},
		{"threshold day only", []time.Time{d(5, 0)}, d(5, 10), []eventWindow{{d(5, 0), d(5, 10)}}},
		{"threshold at midnight", []time.Time{d(4, 0)}, d(5, 0), []eventWindow{{d(4, 0), d(5, 0)}}},
		{"gaps between days", []time.Time{epoch, d(3, 0), d(5, 0)}, d(5, 10), []eventWindow{
			{epoch, epoch.AddDate(0, 0, 1)}, {d(3, 0), d(4, 0)}, {d(5, 0), d(5, 10)},
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := eventWindows(tt.days, tt.threshold)
			equal := func(a, b eventWindow) bool { return a.start.Equal(b.start) && a.end.Equal(b.end) }
			if !slices.EqualFunc(got, tt.want, equal) {
				t.Fatalf("eventWindows = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStepMessage(t *testing.T) {
	if got, want := stepMessage("spans", 0), "Successfully deleted stale spans"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if got, want := stepMessage("spans", 3), "Failed to fully delete stale spans: 3 failures happened"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func testKeys(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("k%d", i)
	}
	return out
}

func TestDeleteKeysConcurrently(t *testing.T) {
	tests := []struct {
		name  string
		keys  []string
		limit int
	}{
		{"no keys", nil, 4},
		{"all succeed", testKeys(50), 4},
		{"limit above key count", testKeys(3), 16},
		{"limit zero still runs", testKeys(5), 0},
		{"negative limit still runs", testKeys(5), -1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			calls := map[string]int{}
			del := func(ctx context.Context, key string) error {
				mu.Lock()
				calls[key]++
				mu.Unlock()
				return nil
			}

			failed, first, skipped := deleteKeysConcurrently(context.Background(), tt.keys, tt.limit, del)

			if failed != 0 || first != "" || skipped != 0 {
				t.Fatalf("got %d, %q, %d want 0, \"\", 0", failed, first, skipped)
			}
			if len(calls) != len(tt.keys) {
				t.Fatalf("%d distinct keys called, want %d", len(calls), len(tt.keys))
			}
			for k, n := range calls {
				if n != 1 {
					t.Fatalf("key %q called %d times", k, n)
				}
			}
		})
	}
}

func TestDeleteKeysConcurrentlyStopsAtFirstFailure(t *testing.T) {
	var called []string
	del := func(ctx context.Context, key string) error {
		called = append(called, key)
		if key == "k3" || key == "k5" {
			return errors.New("boom")
		}
		return nil
	}

	failed, first, skipped := deleteKeysConcurrently(context.Background(), testKeys(10), 1, del)

	if failed != 1 || first != "k3" || skipped != 6 {
		t.Fatalf("got %d, %q, %d want 1, k3, 6", failed, first, skipped)
	}
	if !slices.Equal(called, []string{"k0", "k1", "k2", "k3"}) {
		t.Fatalf("called %v", called)
	}
}

func TestDeleteKeysConcurrentlyRecoversPanic(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{"error value", errors.New("boom")},
		{"string value", "boom"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var called []string
			del := func(ctx context.Context, key string) error {
				called = append(called, key)
				if key == "k2" {
					panic(tt.value)
				}
				return nil
			}

			failed, first, skipped := deleteKeysConcurrently(context.Background(), testKeys(6), 1, del)

			if failed != 1 || first != "k2" || skipped != 3 {
				t.Fatalf("got %d, %q, %d want 1, k2, 3", failed, first, skipped)
			}
			if !slices.Equal(called, []string{"k0", "k1", "k2"}) {
				t.Fatalf("called %v", called)
			}
		})
	}
}

func TestCallDeleteWrapsPanic(t *testing.T) {
	err := callDelete(context.Background(), "k", func(context.Context, string) error { panic("boom") })

	if !errors.Is(err, ErrDeletePanic) || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("got %v", err)
	}
}

func TestDeleteKeysConcurrentlyAbortsInFlight(t *testing.T) {
	const limit = 4
	var calls atomic.Int32
	entered := make(chan struct{}, limit)
	allEntered := make(chan struct{})
	del := func(ctx context.Context, key string) error {
		calls.Add(1)
		entered <- struct{}{}
		<-allEntered
		if key == "k1" {
			return errors.New("boom")
		}
		<-ctx.Done()
		return ctx.Err()
	}

	go func() {
		for range limit {
			<-entered
		}
		close(allEntered)
	}()
	failed, first, skipped := deleteKeysConcurrently(context.Background(), testKeys(12), limit, del)

	if failed != 1 || first != "k1" || skipped != 11 {
		t.Fatalf("got %d, %q, %d want 1, k1, 11", failed, first, skipped)
	}
	if n := calls.Load(); n != limit {
		t.Fatalf("%d calls, want %d", n, limit)
	}
}

func TestDeleteKeysConcurrentlyRespectsLimit(t *testing.T) {
	const limit = 4
	keys := testKeys(40)

	var inFlight, peak atomic.Int32
	entered := make(chan struct{}, len(keys))
	release := make(chan struct{})
	del := func(ctx context.Context, key string) error {
		n := inFlight.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		entered <- struct{}{}
		<-release
		inFlight.Add(-1)
		return nil
	}

	done := make(chan struct{})
	go func() {
		deleteKeysConcurrently(context.Background(), keys, limit, del)
		close(done)
	}()

	// the first limit calls block on release, so the pool is saturated
	for range limit {
		<-entered
	}
	close(release)
	<-done

	if got := peak.Load(); got != limit {
		t.Fatalf("peak in flight = %d, want %d", got, limit)
	}
}

func TestGroupByThreshold(t *testing.T) {
	early := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	late := early.AddDate(0, 0, 60)
	team1, team2 := uuid.New(), uuid.New()
	app := func(team uuid.UUID, th time.Time) AppRetention {
		return AppRetention{TeamID: team.String(), AppID: uuid.NewString(), Threshold: th}
	}
	a1, a2, a3, a4 := app(team1, late), app(team1, late), app(team2, late), app(team1, early)
	bad := AppRetention{TeamID: team1.String(), AppID: "nope", Threshold: late}

	tests := []struct {
		name       string
		in         []AppRetention
		size       int
		thresholds []time.Time
		apps       []int
		teams      []int
	}{
		{"equal merge, team dedupe", []AppRetention{a1, a2, a3}, 10, []time.Time{late}, []int{3}, []int{2}},
		{"distinct split, sorted", []AppRetention{a1, a4}, 10, []time.Time{early, late}, []int{1, 1}, []int{1, 1}},
		{"chunk at limit", []AppRetention{a1, a2, a3}, 2, []time.Time{late, late}, []int{2, 1}, []int{1, 1}},
		{"bad uuid skipped", []AppRetention{a1, bad}, 10, []time.Time{late}, []int{1}, []int{1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			groups := groupByThresholdChunked(tt.in, tt.size)
			if len(groups) != len(tt.thresholds) {
				t.Fatalf("groups = %d, want %d", len(groups), len(tt.thresholds))
			}
			for i, g := range groups {
				if !g.Threshold.Equal(tt.thresholds[i]) || len(g.AppIDs) != tt.apps[i] || len(g.TeamIDs) != tt.teams[i] {
					t.Fatalf("group %d = %v apps %d teams %d, want %v apps %d teams %d", i, g.Threshold, len(g.AppIDs), len(g.TeamIDs), tt.thresholds[i], tt.apps[i], tt.teams[i])
				}
			}
		})
	}
}
