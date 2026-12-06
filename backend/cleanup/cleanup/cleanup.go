package cleanup

import (
	"backend/cleanup/server"
	"backend/libs/objstore"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"cloud.google.com/go/storage"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/google/uuid"
	"github.com/leporo/sqlf"
)

// ErrAttachmentDeleteFailure is returned when attachment objects could not be deleted.
var ErrAttachmentDeleteFailure = errors.New("attachment delete failure")

// ErrDeletePanic is returned when an attachment delete call panicked.
var ErrDeletePanic = errors.New("attachment delete panicked")

// gcsDeleteConcurrency is the max number of GCS object deletes in flight.
const gcsDeleteConcurrency = 16

// s3DeleteBatchSize is the S3 DeleteObjects per-request key limit.
const s3DeleteBatchSize = 1000

type Attachment struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name" binding:"required"`
	Type     string    `json:"type" binding:"required"`
	Reader   io.Reader `json:"-"`
	Key      string    `json:"key"`
	Location string    `json:"location"`
}

type AppRetention struct {
	TeamID    string    `json:"team_id"`
	AppID     string    `json:"app_id"`
	Threshold time.Time `json:"threshold"`
}

// DeleteStaleData runs every cleanup step & prints the total failure count.
func DeleteStaleData(ctx context.Context) {
	failures := 0

	// delete stale auth sessions
	failures += deleteStaleAuthSessions(ctx)

	// delete stale mcp auth codes
	failures += deleteStaleMCPAuthCodes(ctx)

	// delete stale mcp auth sessions
	failures += deleteStaleMCPAuthSessions(ctx)

	// delete stale invites
	failures += deleteStaleInvites(ctx)

	// delete stale pending alert messages
	failures += deleteStalePendingAlertMessages(ctx)

	// fetch each app's retention thresholds
	appRetentions, scanFailures, err := fetchAppRetentions(ctx)
	failures += scanFailures
	if err != nil {
		failures += 1
		fmt.Printf("Failed to fetch app retentions and stale data: %v\n", err)
		fmt.Println(finishedMessage(failures))
		return
	}

	// delete event filters
	failures += deleteEventFilters(ctx, appRetentions)

	// delete event metrics
	failures += deleteEventMetrics(ctx, appRetentions)

	// delete span filters
	failures += deleteSpanFilters(ctx, appRetentions)

	// delete span metrics
	failures += deleteSpanMetrics(ctx, appRetentions)

	// delete user defined attributes
	failures += deleteUserDefAttrs(ctx, appRetentions)

	// delete span user defined attributes
	failures += deleteSpanUserDefAttrs(ctx, appRetentions)

	// delete bug reports
	failures += deleteBugReports(ctx, appRetentions)

	// delete sessions index
	failures += deleteSessionsIndex(ctx, appRetentions)

	// delete sessions
	failures += deleteSessions(ctx, appRetentions)

	// delete analytics events
	failures += deleteAnalyticsEvents(ctx, appRetentions)

	// delete spans
	failures += deleteSpans(ctx, appRetentions)

	// delete http events
	failures += deleteHttpEvents(ctx, appRetentions)

	// delete http metrics
	failures += deleteHttpMetrics(ctx, appRetentions)

	// delete url patterns
	failures += deleteUrlPatterns(ctx, appRetentions)

	// delete events and attachments
	failures += deleteEventsAndAttachments(ctx, appRetentions)

	// delete stale alerts
	failures += deleteStaleAlerts(ctx, appRetentions)

	// delete stale agent conversations
	failures += deleteStaleAgentConversations(ctx, appRetentions)

	fmt.Println(finishedMessage(failures))
}

// finishedMessage returns the completion log line with the failure count.
func finishedMessage(failures int) string {
	return fmt.Sprintf("Finished cleaning up stale data. %d failures happened", failures)
}

// stepMessage returns the step log line for the failure count.
func stepMessage(what string, failures int) string {
	if failures == 0 {
		return fmt.Sprintf("Successfully deleted stale %s", what)
	}
	return fmt.Sprintf("Failed to fully delete stale %s: %d failures happened", what, failures)
}

// deleteStaleAuthSessions deletes stale auth sessions that
// have passed the expiry time
func deleteStaleAuthSessions(ctx context.Context) int {
	threshold := time.Now()
	stmt := sqlf.PostgreSQL.DeleteFrom("auth_sessions").
		Where("rt_expiry_at < ?", threshold)

	defer stmt.Close()

	_, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		fmt.Printf("Failed to delete stale auth sessions: %v\n", err)
		return 1
	}

	fmt.Printf("Successfully deleted stale auth sessions\n")

	return 0
}

// deleteStaleMCPAuthCodes deletes MCP OAuth authorization codes that
// have passed the expiry time
func deleteStaleMCPAuthCodes(ctx context.Context) int {
	threshold := time.Now()
	stmt := sqlf.PostgreSQL.DeleteFrom("mcp_auth_codes").
		Where("expires_at < ?", threshold)

	defer stmt.Close()

	_, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		fmt.Printf("Failed to delete stale mcp auth codes: %v\n", err)
		return 1
	}

	fmt.Printf("Successfully deleted stale mcp auth codes\n")

	return 0
}

// deleteStaleMCPAuthSessions deletes MCP sessions that have passed the
// expiry time of their refresh token
func deleteStaleMCPAuthSessions(ctx context.Context) int {
	threshold := time.Now()
	stmt := sqlf.PostgreSQL.DeleteFrom("mcp_auth_sessions").
		Where("rt_expiry_at < ?", threshold)

	defer stmt.Close()

	_, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		fmt.Printf("Failed to delete stale mcp auth sessions: %v\n", err)
		return 1
	}

	fmt.Printf("Successfully deleted stale mcp auth sessions\n")

	return 0
}

// deleteStaleInvites deletes stale invites that
// have passed the expiry threshold
func deleteStaleInvites(ctx context.Context) int {
	threshold := time.Now().Add(-7 * 24 * time.Hour) // 7 day expiry
	stmt := sqlf.PostgreSQL.DeleteFrom("invites").
		Where("updated_at < ?", threshold)

	defer stmt.Close()

	_, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		fmt.Printf("Failed to delete stale invites: %v\n", err)
		return 1
	}

	fmt.Printf("Successfully deleted stale invites\n")

	return 0
}

// deleteEventFilters deletes stale event filters for each
// app's retention threshold.
func deleteEventFilters(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("app_filters").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("end_of_month < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale event filters for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("event filters", failures))

	return failures
}

// deleteEventMetrics deletes stale event metrics for each
// app's retention threshold.
func deleteEventMetrics(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("app_metrics").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale event metrics for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("event metrics", failures))

	return failures
}

// deleteSpanFilters deletes stale span filters for each
// app's retention threshold.
func deleteSpanFilters(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("span_filters").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("end_of_month < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale span filters for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("span filters", failures))

	return failures
}

// deleteSpanMetrics deletes stale span metrics for each
// app's retention threshold.
func deleteSpanMetrics(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("span_metrics").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale span metrics for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("span metrics", failures))

	return failures
}

// deleteUserDefAttrs deletes stale user defined attributes
// for each app's retention threshold.
func deleteUserDefAttrs(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("user_def_attrs").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale user defined attributes for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("user defined attributes", failures))

	return failures
}

// deleteSpanUserDefAttrs deletes stale span user defined attributes
// for each app's retention threshold.
func deleteSpanUserDefAttrs(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("span_user_def_attrs").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale span user defined attributes for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("span user defined attributes", failures))

	return failures
}

// deleteBugReports deletes stale bug reports for each
// app's retention threshold.
func deleteBugReports(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("bug_reports").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale bug reports for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("bug reports", failures))

	return failures
}

// deleteSessionsIndex deletes stale sessions index for each
// app's retention threshold.
func deleteSessionsIndex(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("sessions_index").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("first_event_timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale sessions index for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("sessions index", failures))

	return failures
}

// deleteSessions deletes stale sessions for each
// app's retention threshold.
func deleteSessions(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("sessions").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("first_event_timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale sessions for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("sessions", failures))

	return failures
}

// deleteAnalyticsEvents deletes the analytics events that are older than the
// retention threshold of each app.
func deleteAnalyticsEvents(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("analytics_events").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale analytics events for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("analytics events", failures))

	return failures
}

// deleteSpans deletes stale spans for each
// app's retention threshold.
func deleteSpans(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("spans").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("start_time < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale spans for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("spans", failures))

	return failures
}

// deleteHttpEvents deletes stale http events for each
// app's retention threshold.
func deleteHttpEvents(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("http_events").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale http events for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("http events", failures))

	return failures
}

// deleteHttpMetrics deletes stale http metrics for each
// app's retention threshold.
func deleteHttpMetrics(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("http_metrics").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("timestamp < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale http metrics for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("http metrics", failures))

	return failures
}

// deleteUrlPatterns deletes stale url patterns for each
// app's retention threshold.
func deleteUrlPatterns(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.
			DeleteFrom("url_patterns").
			Where("team_id = toUUID(?)", retention.TeamID).
			Where("app_id = toUUID(?)", retention.AppID).
			Where("updated_at < ?", retention.Threshold)

		if err := server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale url patterns for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("url patterns", failures))

	return failures
}

// deleteEventsAndAttachments deletes stale events & their attachments for each
// app's retention threshold in 1-day windows, oldest first.
func deleteEventsAndAttachments(ctx context.Context, retentions []AppRetention) (failures int) {
	deleter, closeDeleter, err := newKeyDeleter(ctx)
	if err != nil {
		fmt.Printf("Failed to create attachment deleter: %v\n", err)
		fmt.Println(stepMessage("events and their attachments", 1))
		return 1
	}
	defer closeDeleter()

	for _, retention := range retentions {
		failures += deleteAppEvents(ctx, retention, deleter)
	}

	fmt.Println(stepMessage("events and their attachments", failures))

	return failures
}

// deleteAppEvents deletes one app's stale events window by window & stops at the
// first failed window so no later window deletes events whose attachments remain.
func deleteAppEvents(ctx context.Context, retention AppRetention, deleter keyDeleter) (failures int) {
	days, err := staleEventDays(ctx, retention)
	if err != nil {
		fmt.Printf("Failed to find stale event days for app id %q: %v\n", retention.AppID, err)
		return 1
	}

	windows := 0
	attachments := 0
	for _, window := range eventWindows(days, retention.Threshold) {
		count, malformed, err := deleteEventWindow(ctx, retention, window, deleter)
		failures += malformed
		if err != nil {
			fmt.Printf("Failed to delete stale events for app id %q in window %s to %s: %v\n", retention.AppID, window.start.Format(time.RFC3339), window.end.Format(time.RFC3339), err)
			return failures + 1
		}
		windows++
		attachments += count
	}

	if windows > 0 {
		fmt.Printf("Deleted stale events for app id %q: %d attachments, %d windows\n", retention.AppID, attachments, windows)
	}

	return failures
}

// staleEventDays returns the distinct UTC days of an app's stale events, oldest first.
func staleEventDays(ctx context.Context, retention AppRetention) (days []time.Time, err error) {
	stmt := sqlf.
		Select("DISTINCT toDate32(timestamp, 'UTC') AS day").
		From("events").
		Where("team_id = toUUID(?)", retention.TeamID).
		Where("app_id = toUUID(?)", retention.AppID).
		Where("timestamp < ?", retention.Threshold).
		OrderBy("day")

	rows, err := server.Server.ChPool.Query(ctx, stmt.String(), stmt.Args()...)
	stmt.Close()
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var day time.Time
		if err := rows.Scan(&day); err != nil {
			return nil, err
		}
		days = append(days, day)
	}

	return days, rows.Err()
}

// dateTime64Expr binds a dateTime64Arg value as an exact UTC DateTime64.
const dateTime64Expr = "toDateTime64(?, 9, 'UTC')"

// dateTime64Arg formats t for dateTime64Expr. A time.Time bind goes through
// DateTime & wraps for pre-1970 values.
func dateTime64Arg(t time.Time) string {
	return t.UTC().Format("2006-01-02 15:04:05.000000000")
}

// eventWindow is the half-open time range [start, end) of events deleted together.
type eventWindow struct {
	start, end time.Time
}

// eventWindows returns one window per stale event day: the UTC day capped at
// threshold. It is empty when days is empty.
func eventWindows(days []time.Time, threshold time.Time) (windows []eventWindow) {
	for _, day := range days {
		start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
		end := start.AddDate(0, 0, 1)
		if threshold.Before(end) {
			end = threshold
		}
		windows = append(windows, eventWindow{start, end})
	}

	return windows
}

// deleteEventWindow deletes the attachments then the events inside the window. It
// returns the attachment count & the number of rows with malformed attachments.
func deleteEventWindow(ctx context.Context, retention AppRetention, window eventWindow, deleter keyDeleter) (count, malformed int, err error) {
	keys, malformed, err := fetchAttachmentKeys(ctx, retention, window)
	if err != nil {
		return 0, malformed, err
	}

	if err := deleter(ctx, keys); err != nil {
		return 0, malformed, err
	}

	stmt := sqlf.
		DeleteFrom("events").
		Where("team_id = toUUID(?)", retention.TeamID).
		Where("app_id = toUUID(?)", retention.AppID).
		Where("timestamp >= "+dateTime64Expr, dateTime64Arg(window.start)).
		Where("timestamp < "+dateTime64Expr, dateTime64Arg(window.end))

	err = server.Server.ChPool.Exec(ctx, stmt.String(), stmt.Args()...)
	stmt.Close()

	return len(keys), malformed, err
}

// fetchAttachmentKeys returns the attachment object keys of an app's events inside
// the window & the number of rows skipped for malformed attachments JSON.
func fetchAttachmentKeys(ctx context.Context, retention AppRetention, window eventWindow) (keys []string, malformed int, err error) {
	stmt := sqlf.
		Select("attachments").
		From("events").
		Where("team_id = toUUID(?)", retention.TeamID).
		Where("app_id = toUUID(?)", retention.AppID).
		Where("timestamp >= "+dateTime64Expr, dateTime64Arg(window.start)).
		Where("timestamp < "+dateTime64Expr, dateTime64Arg(window.end)).
		Where("attachments not in ('', '[]')")

	rows, err := server.Server.ChPool.Query(ctx, stmt.String(), stmt.Args()...)
	stmt.Close()
	if err != nil {
		return nil, malformed, err
	}
	defer rows.Close()

	for rows.Next() {
		var attachmentsJSON string
		if err := rows.Scan(&attachmentsJSON); err != nil {
			return nil, malformed, err
		}

		rowKeys, err := parseAttachmentKeys(attachmentsJSON)
		if err != nil {
			fmt.Printf("Failed to unmarshal attachment JSON for app id %q: %v\n", retention.AppID, err)
			malformed++
			continue
		}
		keys = append(keys, rowKeys...)
	}

	return keys, malformed, rows.Err()
}

// parseAttachmentKeys returns the object keys in an attachments JSON array.
func parseAttachmentKeys(attachmentsJSON string) (keys []string, err error) {
	var attachments []Attachment
	if err := json.Unmarshal([]byte(attachmentsJSON), &attachments); err != nil {
		return nil, fmt.Errorf("unmarshal attachments %q: %w", attachmentsJSON, err)
	}

	for _, at := range attachments {
		keys = append(keys, at.Key)
	}

	return keys, nil
}

// keyDeleter deletes attachment object keys from the object store.
type keyDeleter func(ctx context.Context, keys []string) error

// newKeyDeleter creates the object store client once & returns its deleter with a func that closes it.
func newKeyDeleter(ctx context.Context) (deleter keyDeleter, closeFn func(), err error) {
	config := server.Server.Config
	if !config.IsCloud() {
		client := objstore.CreateS3Client(ctx, config.AttachmentsAccessKey, config.AttachmentsSecretAccessKey, config.AttachmentsBucketRegion, config.AWSEndpoint)
		deleter = func(ctx context.Context, keys []string) error {
			return deleteS3Attachments(ctx, client, config.AttachmentsBucket, keys)
		}
		return deleter, func() {}, nil
	}

	client, err := objstore.CreateGCSClient(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: %w", ErrAttachmentDeleteFailure, err)
	}

	deleter = func(ctx context.Context, keys []string) error {
		return deleteGCSAttachments(ctx, client, config.AttachmentsBucket, keys)
	}
	closeFn = func() {
		if err := client.Close(); err != nil {
			fmt.Printf("Failed to close storage client: %v\n", err)
		}
	}

	return deleter, closeFn, nil
}

// s3DeleteAPI is the S3 client surface used to delete objects.
type s3DeleteAPI interface {
	DeleteObjects(ctx context.Context, params *s3.DeleteObjectsInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
}

// deleteS3Attachments deletes keys in batches of s3DeleteBatchSize & stops at the first failed batch.
func deleteS3Attachments(ctx context.Context, api s3DeleteAPI, bucket string, keys []string) (err error) {
	for batch := range slices.Chunk(keys, s3DeleteBatchSize) {
		if err := deleteS3Batch(ctx, api, bucket, batch); err != nil {
			return err
		}
	}
	return nil
}

// deleteS3Batch deletes one batch of keys & fails on any per-key error.
func deleteS3Batch(ctx context.Context, api s3DeleteAPI, bucket string, keys []string) (err error) {
	objectIds := make([]types.ObjectIdentifier, 0, len(keys))
	for _, key := range keys {
		objectIds = append(objectIds, types.ObjectIdentifier{Key: aws.String(key)})
	}

	out, err := api.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: aws.String(bucket),
		Delete: &types.Delete{Objects: objectIds, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return fmt.Errorf("%w: %w", ErrAttachmentDeleteFailure, err)
	}
	if len(out.Errors) > 0 {
		first := out.Errors[0]
		return fmt.Errorf("%w: %d of %d keys failed, first key %q code %q", ErrAttachmentDeleteFailure, len(out.Errors), len(keys), aws.ToString(first.Key), aws.ToString(first.Code))
	}
	return nil
}

// deleteGCSAttachments deletes keys from GCS with retries on transient errors & treats missing objects as deleted.
func deleteGCSAttachments(ctx context.Context, client *storage.Client, bucket string, keys []string) (err error) {
	del := func(ctx context.Context, key string) error {
		obj := client.Bucket(bucket).Object(key).Retryer(storage.WithPolicy(storage.RetryAlways), storage.WithMaxAttempts(5))
		if err := obj.Delete(ctx); err != nil && !errors.Is(err, storage.ErrObjectNotExist) {
			fmt.Printf("Failed to delete attachment %q: %v\n", key, err)
			return err
		}
		return nil
	}

	failed, firstKey, skipped := deleteKeysConcurrently(ctx, keys, gcsDeleteConcurrency, del)
	if failed > 0 || skipped > 0 {
		return fmt.Errorf("%w: %d attachments failed, %d skipped, first key %q", ErrAttachmentDeleteFailure, failed, skipped, firstKey)
	}
	return nil
}

// deleteOutcome is the result of one key in deleteKeysConcurrently.
type deleteOutcome uint8

const (
	outcomeSkipped deleteOutcome = iota
	outcomeDeleted
	outcomeFailed
)

// deleteKeysConcurrently calls del at most once per key with at most limit calls
// in flight. The first failure cancels the ctx passed to del & stops scheduling.
// It returns the failure count, the failed key with the lowest index & the number
// of keys never attempted. A call that errors with context.Canceled after the
// abort counts as skipped.
func deleteKeysConcurrently(ctx context.Context, keys []string, limit int, del func(ctx context.Context, key string) error) (failed int, firstKey string, skipped int) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	outcomes := make([]deleteOutcome, len(keys))
	indexes := make(chan int)

	var wg sync.WaitGroup
	for range max(1, min(limit, len(keys))) {
		wg.Go(func() {
			for i := range indexes {
				outcomes[i] = deleteOne(ctx, cancel, keys[i], del)
			}
		})
	}

	scheduleIndexes(ctx, len(keys), indexes)
	close(indexes)
	wg.Wait()

	return summarizeOutcomes(keys, outcomes)
}

// deleteOne runs del unless ctx is done & cancels ctx on a real failure.
// A panic in del counts as a failure & is logged once.
func deleteOne(ctx context.Context, cancel context.CancelFunc, key string, del func(ctx context.Context, key string) error) deleteOutcome {
	if ctx.Err() != nil {
		return outcomeSkipped
	}
	err := callDelete(ctx, key, del)
	if err == nil {
		return outcomeDeleted
	}
	if ctx.Err() != nil && errors.Is(err, context.Canceled) {
		return outcomeSkipped
	}
	if errors.Is(err, ErrDeletePanic) {
		fmt.Printf("Failed to delete attachment %q: %v\n", key, err)
	}
	cancel()
	return outcomeFailed
}

// callDelete calls del & converts a panic into an ErrDeletePanic error.
func callDelete(ctx context.Context, key string, del func(ctx context.Context, key string) error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%w: panic: %v", ErrDeletePanic, r)
		}
	}()
	return del(ctx, key)
}

// scheduleIndexes sends 0..n-1 to indexes until ctx is done.
func scheduleIndexes(ctx context.Context, n int, indexes chan<- int) {
	for i := range n {
		select {
		case indexes <- i:
		case <-ctx.Done():
			return
		}
	}
}

// summarizeOutcomes returns the failed & skipped counts & the key of the first failure.
func summarizeOutcomes(keys []string, outcomes []deleteOutcome) (failed int, firstKey string, skipped int) {
	for i, o := range outcomes {
		switch o {
		case outcomeSkipped:
			skipped++
		case outcomeFailed:
			if failed == 0 {
				firstKey = keys[i]
			}
			failed++
		}
	}
	return failed, firstKey, skipped
}

// deleteStaleAlerts deletes stale alerts for each
// app's retention threshold.
func deleteStaleAlerts(ctx context.Context, retentions []AppRetention) (failures int) {
	for _, retention := range retentions {
		stmt := sqlf.PostgreSQL.DeleteFrom("alerts").
			Where("app_id = ?", retention.AppID).
			Where("created_at < ?", retention.Threshold)

		if _, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale alerts for app id %q: %v\n", retention.AppID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("alerts", failures))

	return failures
}

// deleteStaleAgentConversations deletes agent conversations whose last
// activity is past the team's retention. A conversation can span any of the
// team's apps, so the cutoff is the earliest threshold among them (the
// longest retention). Messages cascade with them.
func deleteStaleAgentConversations(ctx context.Context, retentions []AppRetention) (failures int) {
	cutoffs := map[string]time.Time{}
	for _, retention := range retentions {
		if current, ok := cutoffs[retention.TeamID]; !ok || retention.Threshold.Before(current) {
			cutoffs[retention.TeamID] = retention.Threshold
		}
	}

	for teamID, threshold := range cutoffs {
		stmt := sqlf.PostgreSQL.DeleteFrom("agent_conversations").
			Where("team_id = ?", teamID).
			Where("updated_at < ?", threshold)

		if _, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...); err != nil {
			failures += 1
			fmt.Printf("Failed to delete stale agent conversations for team id %q: %v\n", teamID, err)
			stmt.Close()
			continue
		}

		stmt.Close()
	}

	fmt.Println(stepMessage("agent conversations", failures))

	return failures
}

// deleteStalePendingAlertMessages deletes stale pending alert messages
func deleteStalePendingAlertMessages(ctx context.Context) int {
	threshold := time.Now().Add(-24 * time.Hour) // 1 day expiry
	stmt := sqlf.PostgreSQL.DeleteFrom("pending_alert_messages").
		Where("created_at < ?", threshold)

	defer stmt.Close()

	_, err := server.Server.PgPool.Exec(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		fmt.Printf("Failed to delete stale pending alert messages: %v\n", err)
		return 1
	}

	fmt.Printf("Successfully deleted stale pending alert messages\n")

	return 0
}

// fetchAppRetentions fetches retention period
// for each app & returns the count of rows skipped on scan failure.
func fetchAppRetentions(ctx context.Context) (retentions []AppRetention, failures int, err error) {
	// Fetch retention periods for each app
	stmt := sqlf.PostgreSQL.
		From("apps").
		Select("id").
		Select("team_id").
		Select("retention")

	defer stmt.Close()

	rows, err := server.Server.PgPool.Query(ctx, stmt.String(), stmt.Args()...)
	if err != nil {
		return
	}

	for rows.Next() {
		var retention AppRetention
		var period int

		if err := rows.Scan(&retention.AppID, &retention.TeamID, &period); err != nil {
			failures += 1
			fmt.Printf("Failed to scan row: %v\n", err)
			continue
		}

		retention.Threshold = time.Now().UTC().AddDate(0, 0, -period)
		retentions = append(retentions, retention)
	}

	err = rows.Err()

	return
}
