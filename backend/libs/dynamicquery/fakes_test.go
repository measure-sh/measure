package dynamicquery

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/driver"
	"github.com/google/uuid"
)

// fakeRows returns preset rows and scans their values into the targets used
// by these tests.
type fakeRows struct {
	driver.Rows
	rows [][]any
	next int
	err  error
}

func (r *fakeRows) Next() bool {
	if r.next >= len(r.rows) {
		return false
	}
	r.next++
	return true
}

func (r *fakeRows) Scan(dest ...any) error {
	row := r.rows[r.next-1]
	for i, target := range dest {
		switch target := target.(type) {
		case *string:
			text, ok := row[i].(string)
			if !ok {
				return fmt.Errorf("cannot scan %T into a string", row[i])
			}
			*target = text
		case *time.Time:
			at, ok := row[i].(time.Time)
			if !ok {
				return fmt.Errorf("cannot scan %T into a time", row[i])
			}
			*target = at
		default:
			return fmt.Errorf("unexpected scan target %T", target)
		}
	}
	return nil
}

func (r *fakeRows) Err() error   { return r.err }
func (r *fakeRows) Close() error { return nil }

type recordedQuery struct {
	query string
	args  []any
}

// fakeConn returns the next preset reply for each query and records the
// statement and arguments.
type fakeConn struct {
	driver.Conn
	replies []fakeReply
	queries []recordedQuery
}

type fakeReply struct {
	rows [][]any
	err  error
}

func (c *fakeConn) Query(ctx context.Context, query string, args ...any) (driver.Rows, error) {
	// Closing the statement recycles the argument slice, so copy the arguments
	// before returning.
	c.queries = append(c.queries, recordedQuery{query, slices.Clone(args)})
	reply := fakeReply{}
	if len(c.replies) > 0 {
		reply, c.replies = c.replies[0], c.replies[1:]
	}
	if reply.err != nil {
		return nil, reply.err
	}
	return &fakeRows{rows: reply.rows}, nil
}

var errFakeQuery = errors.New("query failed")

var (
	testTeamID = uuid.MustParse("11111111-1111-1111-1111-111111111111")
	testAppID  = uuid.MustParse("22222222-2222-2222-2222-222222222222")
)

func fieldNames(fields []Field) []string {
	names := make([]string, len(fields))
	for i, field := range fields {
		names[i] = field.Name
	}
	return names
}

func mustEqual(t *testing.T, label string, got, want any) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("%s:\n got %v\nwant %v", label, got, want)
	}
}
