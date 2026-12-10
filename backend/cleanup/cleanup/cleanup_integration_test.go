//go:build integration

package cleanup

import (
	"backend/cleanup/server"
	"backend/libs/objstore"
	"backend/testinfra"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/google/uuid"
)

var (
	th            *testinfra.TestHelper
	minioEndpoint string
)

func TestMain(m *testing.M) {
	ctx := context.Background()
	stack := testinfra.Start(ctx, testinfra.Services{Postgres: true, ClickHouse: true, Minio: true})
	th = testinfra.NewTestHelper(stack.PgPool, stack.ChConn, nil)
	minioEndpoint = stack.MinioEndpoint

	code := m.Run()

	stack.Cleanup()
	os.Exit(code)
}

// testApp is a seeded app with its retention threshold.
type testApp struct {
	retention AppRetention
	days      int
	now       time.Time
}

// setupEnv wires server.Server to the test containers & returns the bucket name.
func setupEnv(t *testing.T) (bucket string) {
	t.Helper()
	ctx := context.Background()
	th.CleanupAll(ctx, t)

	bucket = "b" + strings.ReplaceAll(uuid.NewString(), "-", "")[:20]
	server.Init(&server.ServerConfig{
		PG: server.PostgresConfig{DSN: th.PgPool.Config().ConnString()},
		CH: server.ClickhouseConfig{DSN: "clickhouse://unused:9000/unused"},
	})
	server.Server.PgPool = th.PgPool
	server.Server.ChPool = th.ChConn
	server.Server.Config = &server.ServerConfig{
		AttachmentsBucket:          bucket,
		AttachmentsBucketRegion:    "us-east-1",
		AttachmentsAccessKey:       testinfra.MinioUser,
		AttachmentsSecretAccessKey: testinfra.MinioPassword,
		AWSEndpoint:                minioEndpoint,
	}
	return bucket
}

// newApp seeds a team & an app whose threshold is days before now.
func newApp(t *testing.T, now time.Time, days int) testApp {
	t.Helper()
	ctx := context.Background()
	teamID, appID := uuid.NewString(), uuid.NewString()
	th.SeedTeam(ctx, t, teamID, "team-"+teamID[:8])
	th.SeedApp(ctx, t, appID, teamID, "app-"+appID[:8], days)
	threshold := now.UTC().AddDate(0, 0, -days)
	return testApp{AppRetention{TeamID: teamID, AppID: appID, Threshold: threshold}, days, now.UTC()}
}

// noonDaysAgo returns noon UTC of n days before now.
func noonDaysAgo(now time.Time, n int) time.Time {
	return now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -n).Add(12 * time.Hour)
}

// attachmentsJSON builds the attachments column value for keys.
func attachmentsJSON(keys ...string) string {
	items := make([]string, 0, len(keys))
	for _, k := range keys {
		items = append(items, fmt.Sprintf(`{"id":%q,"name":"n","type":"screenshot","key":%q,"location":"l"}`, uuid.NewString(), k))
	}
	return "[" + strings.Join(items, ",") + "]"
}

// eventAt returns a profile event carrying attachments at ts.
func eventAt(ts time.Time, attachments string) testinfra.EventRow {
	return testinfra.EventRow{Type: "profile", Timestamp: ts, ProfileAttachmentsJSON: attachments}
}

// seedObjects creates the bucket holding keys.
func seedObjects(t *testing.T, bucket string, keys ...string) {
	t.Helper()
	objects := map[string]testinfra.S3Object{}
	for _, k := range keys {
		objects[k] = testinfra.S3Object{Data: []byte("x")}
	}
	testinfra.SeedS3Bucket(context.Background(), t, minioEndpoint, bucket, objects)
}

// listKeys returns the sorted object keys in the bucket.
func listKeys(t *testing.T, bucket string) []string {
	t.Helper()
	client := objstore.CreateS3Client(context.Background(), testinfra.MinioUser, testinfra.MinioPassword, "us-east-1", minioEndpoint)
	out, err := client.ListObjectsV2(context.Background(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket)})
	if err != nil {
		t.Fatalf("list objects: %v", err)
	}
	var keys []string
	for _, o := range out.Contents {
		keys = append(keys, aws.ToString(o.Key))
	}
	slices.Sort(keys)
	return keys
}

// eventTimestamps returns the sorted timestamps of an app's events.
func eventTimestamps(t *testing.T, app testApp) []time.Time {
	t.Helper()
	rows, err := th.ChConn.Query(context.Background(),
		"SELECT timestamp FROM measure.events WHERE app_id = toUUID(?) ORDER BY timestamp", app.retention.AppID)
	if err != nil {
		t.Fatalf("query events: %v", err)
	}
	defer rows.Close()
	var out []time.Time
	for rows.Next() {
		var ts time.Time
		if err := rows.Scan(&ts); err != nil {
			t.Fatalf("scan: %v", err)
		}
		out = append(out, ts)
	}
	return out
}

// countStale returns how many of the app's events are older than its threshold.
func countStale(t *testing.T, app testApp) (stale int) {
	t.Helper()
	for _, ts := range eventTimestamps(t, app) {
		if ts.Before(app.retention.Threshold) {
			stale++
		}
	}
	return stale
}

func assertKeys(t *testing.T, bucket string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := listKeys(t, bucket); !slices.Equal(got, want) {
		t.Fatalf("objects = %v, want %v", got, want)
	}
}

func assertEvents(t *testing.T, app testApp, want int) {
	t.Helper()
	if got := len(eventTimestamps(t, app)); got != want {
		t.Fatalf("events = %d, want %d", got, want)
	}
}

// seedStaleAndFresh seeds 5 stale days & 2 fresh events each with an object & returns the keys.
func seedStaleAndFresh(t *testing.T, app testApp, prefix string) (stale, fresh []string) {
	t.Helper()
	ctx := context.Background()
	r := app.retention
	for i := 0; i < 5; i++ {
		key := fmt.Sprintf("%s/stale-%d", prefix, i)
		stale = append(stale, key)
		ts := noonDaysAgo(app.now, app.days+1+i)
		th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(ts, attachmentsJSON(key)))
	}
	for i := 0; i < 2; i++ {
		key := fmt.Sprintf("%s/fresh-%d", prefix, i)
		fresh = append(fresh, key)
		ts := app.now.Add(-time.Duration(i+1) * time.Hour)
		th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(ts, attachmentsJSON(key)))
	}
	return stale, fresh
}

// forEachClock runs fn as a subtest per pinned instant around day & noon boundaries plus the real clock.
func forEachClock(t *testing.T, fn func(t *testing.T, now time.Time)) {
	t.Helper()
	d := func(h, m, s, ms int) time.Time { return time.Date(2026, 3, 10, h, m, s, ms*1e6, time.UTC) }
	clocks := []struct {
		name string
		now  time.Time
	}{
		{"00:00:00.000", d(0, 0, 0, 0)},
		{"00:00:00.001", d(0, 0, 0, 1)},
		{"11:59:59.999", d(11, 59, 59, 999)},
		{"12:00:00.000", d(12, 0, 0, 0)},
		{"12:00:00.001", d(12, 0, 0, 1)},
		{"23:59:59.999", d(23, 59, 59, 999)},
		{"real clock", time.Now().UTC()},
	}
	for _, c := range clocks {
		t.Run(c.name, func(t *testing.T) { fn(t, c.now) })
	}
}

var appLogLine = regexp.MustCompile(`(\d+) attachments, (\d+) windows`)

// parseAppLog returns the attachment & window counts of the per-app log line.
func parseAppLog(t *testing.T, out string) (attachments, windows int) {
	t.Helper()
	m := appLogLine.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("per-app log line missing in %q", out)
	}
	attachments, _ = strconv.Atoi(m[1])
	windows, _ = strconv.Atoi(m[2])
	return attachments, windows
}

func TestDeleteEventsAndAttachments_IsolatesApps(t *testing.T) {
	forEachClock(t, func(t *testing.T, now time.Time) {
		bucket := setupEnv(t)
		app1, app2 := newApp(t, now, 3), newApp(t, now, 10)
		stale1, fresh1 := seedStaleAndFresh(t, app1, "a1")
		stale2, fresh2 := seedStaleAndFresh(t, app2, "a2")
		// app2 event aged past app1's retention but inside its own
		mid := "a2/mid"
		th.SeedEventRowList(context.Background(), t, app2.retention.TeamID, app2.retention.AppID, eventAt(noonDaysAgo(now, 5), attachmentsJSON(mid)))
		seedObjects(t, bucket, slices.Concat(stale1, fresh1, stale2, fresh2, []string{mid})...)

		failures := deleteEventsAndAttachments(context.Background(), []AppRetention{app1.retention, app2.retention})

		if failures != 0 {
			t.Fatalf("failures = %d, want 0", failures)
		}
		assertEvents(t, app1, 2)
		assertEvents(t, app2, 3)
		assertKeys(t, bucket, slices.Concat(fresh1, fresh2, []string{mid})...)
	})
}

func TestDeleteEventsAndAttachments_Cases(t *testing.T) {
	tests := []struct {
		name         string
		staleJSON    string
		wantKeys     []string
		wantFailures int
	}{
		{"missing object counts as deleted", attachmentsJSON("x/gone", "x/present"), []string{"x/fresh"}, 0},
		{"malformed json is skipped & counted", `[{"key":`, []string{"x/fresh", "x/present"}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			forEachClock(t, func(t *testing.T, now time.Time) {
				bucket := setupEnv(t)
				app := newApp(t, now, 3)
				r := app.retention
				ctx := context.Background()
				th.SeedEventRowList(ctx, t, r.TeamID, r.AppID,
					eventAt(noonDaysAgo(now, 5), tt.staleJSON),
					eventAt(noonDaysAgo(now, 6), attachmentsJSON("x/other")),
					eventAt(now, attachmentsJSON("x/fresh")))
				seedObjects(t, bucket, "x/present", "x/other", "x/fresh")

				if failures := deleteEventsAndAttachments(ctx, []AppRetention{r}); failures != tt.wantFailures {
					t.Fatalf("failures = %d, want %d", failures, tt.wantFailures)
				}
				assertEvents(t, app, 1)
				assertKeys(t, bucket, tt.wantKeys...)
			})
		})
	}
}

func TestDeleteEventsAndAttachments_NoStaleEvents(t *testing.T) {
	bucket := setupEnv(t)
	now := time.Now().UTC()
	app := newApp(t, now, 3)
	r := app.retention
	th.SeedEventRowList(context.Background(), t, r.TeamID, r.AppID, eventAt(now, attachmentsJSON("f/one")))
	seedObjects(t, bucket, "f/one")

	days, err := staleEventDays(context.Background(), r)
	if err != nil || len(days) != 0 {
		t.Fatalf("days = %v, err = %v, want none & nil", days, err)
	}
	if failures := deleteEventsAndAttachments(context.Background(), []AppRetention{r}); failures != 0 {
		t.Fatalf("failures = %d, want 0", failures)
	}
	assertEvents(t, app, 1)
	assertKeys(t, bucket, "f/one")
}

func TestDeleteAppEvents_WindowFailureStopsApp(t *testing.T) {
	forEachClock(t, func(t *testing.T, now time.Time) {
		bucket := setupEnv(t)
		app := newApp(t, now, 3)
		stale, fresh := seedStaleAndFresh(t, app, "w")
		seedObjects(t, bucket, slices.Concat(stale, fresh)...)

		calls := 0
		deleter := func(ctx context.Context, keys []string) error {
			calls++
			if calls == 2 {
				return errors.New("boom")
			}
			return deleteS3ForTest(bucket)(ctx, keys)
		}

		failures := deleteAppEvents(context.Background(), app.retention, deleter)

		if failures != 1 {
			t.Fatalf("failures = %d, want 1", failures)
		}
		// stale seeds are days+1..days+5 ago so the oldest is window 1
		assertEvents(t, app, 6)
		if got := countStale(t, app); got != 4 {
			t.Fatalf("stale events left = %d, want 4", got)
		}
		assertKeys(t, bucket, slices.Concat(stale[:4], fresh)...)
	})
}

// deleteS3ForTest returns a keyDeleter on the production S3 path.
func deleteS3ForTest(bucket string) keyDeleter {
	return func(ctx context.Context, keys []string) error {
		deleter, closeFn, err := newKeyDeleter(ctx)
		if err != nil {
			return err
		}
		defer closeFn()
		return deleter(ctx, keys)
	}
}

// captureStdout returns what fn wrote to stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	orig := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = w
	done := make(chan string)
	go func() {
		var buf bytes.Buffer
		io.Copy(&buf, r)
		done <- buf.String()
	}()
	fn()
	w.Close()
	os.Stdout = orig
	return <-done
}

func TestDeleteStaleData_NoStepFails(t *testing.T) {
	// thresholds come from the real clock in the step; stale seeds sit at least 12h
	// before the cutoff & fresh seeds days after it so a midnight crossing is harmless
	bucket := setupEnv(t)
	app := newApp(t, time.Now().UTC(), 3)
	stale, fresh := seedStaleAndFresh(t, app, "full")
	seedObjects(t, bucket, slices.Concat(stale, fresh)...)

	out := captureStdout(t, func() { DeleteStaleData(context.Background()) })
	t.Log(out)

	if !strings.Contains(out, "Finished cleaning up stale data. 0 failures happened") {
		t.Fatalf("finish line missing or failures reported")
	}
	if strings.Contains(out, "Failed") {
		t.Fatalf("a step reported failure")
	}
	assertEvents(t, app, 2)
	assertKeys(t, bucket, fresh...)
}

func TestDeleteAppEvents_EpochEventKeepsWindowsBounded(t *testing.T) {
	forEachClock(t, func(t *testing.T, now time.Time) {
		bucket := setupEnv(t)
		app := newApp(t, now, 3)
		r := app.retention
		ctx := context.Background()
		times := []time.Time{time.Unix(0, 0).UTC(), time.Date(2001, 1, 1, 0, 0, 0, 0, time.UTC), noonDaysAgo(now, 4), noonDaysAgo(now, 5), noonDaysAgo(now, 6)}
		var stale []string
		for i, ts := range times {
			key := fmt.Sprintf("e/stale-%d", i)
			stale = append(stale, key)
			th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(ts, attachmentsJSON(key)))
		}
		th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(now, attachmentsJSON("e/fresh")))
		seedObjects(t, bucket, append(stale, "e/fresh")...)

		var failures int
		out := captureStdout(t, func() { failures = deleteAppEvents(ctx, r, deleteS3ForTest(bucket)) })

		if failures != 0 {
			t.Fatalf("failures = %d, want 0", failures)
		}
		attachments, windows := parseAppLog(t, out)
		if attachments != len(stale) || windows != len(times) {
			t.Fatalf("attachments = %d windows = %d, want %d & %d", attachments, windows, len(stale), len(times))
		}
		assertEvents(t, app, 1)
		assertKeys(t, bucket, "e/fresh")
	})
}

func TestDeleteEventWindow_OnlyTouchesItsWindow(t *testing.T) {
	forEachClock(t, func(t *testing.T, now time.Time) {
		bucket := setupEnv(t)
		app := newApp(t, now, 3)
		r := app.retention
		ctx := context.Background()
		keys := []string{"m/old", "m/mid", "m/new"}
		for i, key := range keys {
			th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(noonDaysAgo(now, 7-i), attachmentsJSON(key)))
		}
		seedObjects(t, bucket, keys...)
		start := noonDaysAgo(now, 6).Truncate(24 * time.Hour)
		window := eventWindow{start, start.AddDate(0, 0, 1)}

		count, malformed, err := deleteEventWindow(ctx, r, window, deleteS3ForTest(bucket))

		if err != nil || count != 1 || malformed != 0 {
			t.Fatalf("count = %d malformed = %d err = %v, want 1 0 nil", count, malformed, err)
		}
		assertEvents(t, app, 2)
		assertKeys(t, bucket, "m/old", "m/new")
	})
}

// moveEventToMillis rewrites the timestamp of the app's event at second to ts.
// The seeder only writes whole seconds.
func moveEventToMillis(t *testing.T, app testApp, second, ts string) {
	t.Helper()
	ctx := context.Background()
	appID := app.retention.AppID
	insert := fmt.Sprintf("INSERT INTO measure.events SELECT * REPLACE (toDateTime64('%s', 3, 'UTC') AS timestamp) FROM (SELECT * FROM measure.events WHERE app_id = toUUID(?) AND timestamp = toDateTime64('%s', 3, 'UTC'))", ts, second)
	if err := th.ChConn.Exec(ctx, insert, appID); err != nil {
		t.Fatalf("copy event: %v", err)
	}
	del := fmt.Sprintf("ALTER TABLE measure.events DELETE WHERE app_id = toUUID(?) AND timestamp = toDateTime64('%s', 3, 'UTC') SETTINGS mutations_sync = 2", second)
	if err := th.ChConn.Exec(ctx, del, appID); err != nil {
		t.Fatalf("delete original: %v", err)
	}
}

func TestDeleteAppEvents_PreEpochEventsAreDeleted(t *testing.T) {
	bucket := setupEnv(t)
	now := time.Date(2026, 3, 10, 12, 0, 0, 0, time.UTC)
	app := newApp(t, now, 3)
	r := app.retention
	ctx := context.Background()
	times := map[string]time.Time{
		"p/1901": time.Date(1901, 5, 5, 10, 0, 0, 0, time.UTC),
		"p/1969": time.Date(1969, 12, 31, 23, 59, 59, 0, time.UTC),
		"p/1900": time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	var stale []string
	for key, ts := range times {
		stale = append(stale, key)
		th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(ts, attachmentsJSON(key)))
	}
	th.SeedEventRowList(ctx, t, r.TeamID, r.AppID, eventAt(now, attachmentsJSON("p/fresh")))
	moveEventToMillis(t, app, "1969-12-31 23:59:59", "1969-12-31 23:59:59.500")
	seedObjects(t, bucket, append(stale, "p/fresh")...)
	assertEvents(t, app, 4)

	var failures int
	out := captureStdout(t, func() { failures = deleteAppEvents(ctx, r, deleteS3ForTest(bucket)) })

	if failures != 0 {
		t.Fatalf("failures = %d, want 0", failures)
	}
	attachments, windows := parseAppLog(t, out)
	if attachments != 3 || windows != 3 {
		t.Fatalf("attachments = %d windows = %d, want 3 & 3", attachments, windows)
	}
	assertEvents(t, app, 1)
	assertKeys(t, bucket, "p/fresh")
}

// seedRetentionRows inserts one stale & one fresh row for the app into sessions_index & app_filters.
func seedRetentionRows(t *testing.T, app testApp) {
	t.Helper()
	ctx := context.Background()
	r := app.retention
	for _, ts := range []time.Time{r.Threshold.Add(-time.Hour), r.Threshold.Add(time.Hour)} {
		err := th.ChConn.Exec(ctx, "INSERT INTO sessions_index (team_id, app_id, session_id, first_event_timestamp, last_event_timestamp) VALUES (?, ?, ?, ?, ?)",
			r.TeamID, r.AppID, uuid.NewString(), ts, ts)
		if err != nil {
			t.Fatalf("seed sessions_index: %v", err)
		}
		err = th.ChConn.Exec(ctx, "INSERT INTO app_filters (team_id, app_id, end_of_month) VALUES (?, ?, ?)", r.TeamID, r.AppID, ts)
		if err != nil {
			t.Fatalf("seed app_filters: %v", err)
		}
	}
}

// countRows counts the app's rows in table at or after its threshold & before it.
func countRows(t *testing.T, table, col string, app testApp) (fresh, stale uint64) {
	t.Helper()
	q := fmt.Sprintf("SELECT countIf(%[1]s >= ?), countIf(%[1]s < ?) FROM %[2]s WHERE app_id = ?", col, table)
	err := th.ChConn.QueryRow(context.Background(), q, app.retention.Threshold, app.retention.Threshold, app.retention.AppID).Scan(&fresh, &stale)
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return fresh, stale
}

func TestDeleteStaleRows_GroupedPerThreshold(t *testing.T) {
	setupEnv(t)
	now := time.Now().UTC()
	apps := []testApp{newApp(t, now, 30), newApp(t, now, 30), newApp(t, now, 90)}
	var retentions []AppRetention
	for _, a := range apps {
		seedRetentionRows(t, a)
		retentions = append(retentions, a.retention)
	}

	groups := groupByThreshold(retentions)
	if len(groups) != 2 {
		t.Fatalf("groups = %d, want 2", len(groups))
	}
	tables := []staleTable{staleTables[0], staleTables[7]}
	for _, st := range tables {
		if f := deleteStaleRows(context.Background(), st, groups); f != 0 {
			t.Fatalf("%s failures = %d", st.table, f)
		}
	}

	for i, a := range apps {
		for _, st := range tables {
			if fresh, stale := countRows(t, st.table, st.column, a); fresh != 1 || stale != 0 {
				t.Fatalf("app %d %s fresh = %d stale = %d, want 1 & 0", i, st.table, fresh, stale)
			}
		}
	}
}
