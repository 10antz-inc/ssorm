package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"cloud.google.com/go/spanner"
	"github.com/10antz-inc/ssorm/v2"
	"github.com/10antz-inc/ssorm/v2/instrumentation/ssormotel"
	"github.com/rs/zerolog"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/api/option"
	"google.golang.org/grpc"
	grpccodes "google.golang.org/grpc/codes"
)

const saveAllDatabase = "projects/spanner-emulator/instances/test/databases/test"

// rpcCounter counts unary RPCs by method name.
type rpcCounter struct {
	mu     sync.Mutex
	counts map[string]int
}

func (c *rpcCounter) intercept(ctx context.Context, method string, req, reply interface{}, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
	c.mu.Lock()
	c.counts[method[strings.LastIndex(method, "/")+1:]]++
	c.mu.Unlock()
	return invoker(ctx, method, req, reply, cc, opts...)
}

func (c *rpcCounter) count(method string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.counts[method]
}

// newSaveAllClient returns a client and removes the rows used by the tests before and after the test.
func newSaveAllClient(t *testing.T) (*spanner.Client, *rpcCounter) {
	t.Helper()
	ctx := context.Background()
	counter := &rpcCounter{counts: map[string]int{}}
	client, err := spanner.NewClient(ctx, saveAllDatabase, option.WithGRPCDialOption(grpc.WithChainUnaryInterceptor(counter.intercept)))
	if err != nil {
		t.Fatalf("failed to create client: %v", err)
	}
	deleteRows := func() {
		_, err := client.Apply(ctx, []*spanner.Mutation{
			spanner.Delete("Singers", spanner.KeyRange{Start: spanner.Key{1000}, End: spanner.Key{1999}, Kind: spanner.ClosedClosed}),
			spanner.Delete("Tags", spanner.Key{"save-all"}),
		})
		if err != nil {
			t.Errorf("failed to delete rows: %v", err)
		}
	}
	deleteRows()
	t.Cleanup(func() {
		deleteRows()
		client.Close()
	})
	return client, counter
}

func inTransaction(t *testing.T, client *spanner.Client, ctx context.Context, f func(ctx context.Context, txn *spanner.ReadWriteTransaction) error) {
	t.Helper()
	if _, err := client.ReadWriteTransaction(ctx, f); err != nil {
		t.Fatalf("transaction failed: %v", err)
	}
}

// newSingers returns rows to insert, whose NULL columns differ from row to row.
func newSingers(firstId int64) []*Singers {
	return []*Singers{
		{SingerId: firstId, Name: "first", FistInt: 1, LastName: spanner.NullString{StringVal: "last", Valid: true}, Numbers: []int64{1, 2}},
		{SingerId: firstId + 1, Name: "second", TestTime: spanner.NullTime{Time: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Valid: true},
			TagIDs: []spanner.NullString{{StringVal: "tag", Valid: true}}},
	}
}

// updatedSingers returns rows to update the rows of newSingers.
func updatedSingers(firstId int64) []*Singers {
	created := time.Now()
	return []*Singers{
		{SingerId: firstId, Name: "first updated", FistInt: 2, Numbers: []int64{3}, CreateTime: created},
		{SingerId: firstId + 1, Name: "second updated", LastName: spanner.NullString{StringVal: "added", Valid: true}, CreateTime: created},
	}
}

func saveOneByOne(ctx context.Context, txn *spanner.ReadWriteTransaction, singers []*Singers) error {
	for _, singer := range singers {
		var err error
		if singer.IsNew() {
			_, err = ssorm.Model(singer).Insert(ctx, txn)
		} else {
			_, err = ssorm.Model(singer).Update(ctx, txn)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// readSingers returns the stored rows with the id relative to firstId and without the timestamps set by Spanner.
func readSingers(t *testing.T, client *spanner.Client, firstId int64, limit int64) []Singers {
	t.Helper()
	var singers []Singers
	txn := client.ReadOnlyTransaction()
	defer txn.Close()
	err := ssorm.Model(&singers).Select([]string{"SingerId", "FirstName", "LastName", "TestTime", "TagIds", "Numbers", "CreateTime", "UpdateTime"}).
		Where("SingerId >= ? AND SingerId < ?", firstId, firstId+limit).Order("SingerId").Find(context.Background(), txn)
	if err != nil {
		t.Fatalf("failed to read singers: %v", err)
	}
	for i := range singers {
		if singers[i].CreateTime.IsZero() || singers[i].UpdateTime.IsZero() {
			t.Errorf("CreateTime and UpdateTime must be set: %+v", singers[i])
		}
		singers[i].SingerId -= firstId
		singers[i].CreateTime = time.Time{}
		singers[i].UpdateTime = time.Time{}
	}
	return singers
}

func TestSaveAllWritesSameRowsAsInsertAndUpdate(t *testing.T) {
	client, _ := newSaveAllClient(t)
	ctx := context.Background()

	for _, singers := range []func(int64) []*Singers{newSingers, updatedSingers} {
		inTransaction(t, client, ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
			return saveOneByOne(ctx, txn, singers(1000))
		})
		inTransaction(t, client, ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
			counts, err := ssorm.SaveAll(ctx, txn, singers(1100))
			if want := []int64{1, 1}; !reflect.DeepEqual(counts, want) {
				t.Errorf("counts = %v, want %v", counts, want)
			}
			return err
		})

		want := readSingers(t, client, 1000, 100)
		if len(want) != 2 {
			t.Fatalf("expected 2 rows, got %+v", want)
		}
		if got := readSingers(t, client, 1100, 100); !reflect.DeepEqual(got, want) {
			t.Errorf("rows = %+v, want %+v", got, want)
		}
	}
}

func TestSaveAllRunsStatementsInOrder(t *testing.T) {
	client, _ := newSaveAllClient(t)

	// insert and update the same rows in one call
	inTransaction(t, client, context.Background(), func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, append(newSingers(1000), updatedSingers(1000)...))
		return err
	})

	got := readSingers(t, client, 1000, 100)
	if len(got) != 2 || got[0].Name != "first updated" || got[1].Name != "second updated" {
		t.Errorf("rows must be updated after the insert: %+v", got)
	}
}

func TestSaveAllSendsOneRequest(t *testing.T) {
	client, counter := newSaveAllClient(t)

	inTransaction(t, client, context.Background(), func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, append(newSingers(1000), updatedSingers(1000)...))
		return err
	})

	if got := counter.count("ExecuteBatchDml"); got != 1 {
		t.Errorf("ExecuteBatchDml = %d, want 1", got)
	}
	if got := counter.count("ExecuteSql"); got != 0 {
		t.Errorf("ExecuteSql = %d, want 0", got)
	}
}

func TestSaveAllSavesDifferentModels(t *testing.T) {
	client, _ := newSaveAllClient(t)
	ctx := context.Background()

	inTransaction(t, client, ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, []ssorm.Saver{newSingers(1000)[0], &Tags{TagId: "save-all", Name: "Jazz"}})
		return err
	})

	if got := readSingers(t, client, 1000, 100); len(got) != 1 {
		t.Errorf("expected 1 singer, got %+v", got)
	}
	row, err := client.Single().ReadRow(ctx, "Tags", spanner.Key{"save-all"}, []string{"Name"})
	if err != nil {
		t.Fatalf("failed to read tag: %v", err)
	}
	var name string
	if err := row.Columns(&name); err != nil || name != "Jazz" {
		t.Errorf("tag name = %q, %v, want Jazz", name, err)
	}
}

func TestSaveAllSendsNothingWithoutModels(t *testing.T) {
	// a nil transaction panics if it is used
	counts, err := ssorm.SaveAll(context.Background(), nil, []*Singers{})
	if err != nil || len(counts) != 0 {
		t.Errorf("SaveAll = %v, %v, want no counts and no error", counts, err)
	}
}

func TestSaveAllReturnsCountsOfSucceededStatements(t *testing.T) {
	client, _ := newSaveAllClient(t)
	ctx := context.Background()
	inTransaction(t, client, ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, newSingers(1001)[:1])
		return err
	})

	var (
		counts  []int64
		saveErr error
	)
	// the second statement inserts an existing row
	_, err := client.ReadWriteTransaction(ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		counts, saveErr = ssorm.SaveAll(ctx, txn, append(newSingers(1000), newSingers(1010)...))
		return saveErr
	})
	if err == nil {
		t.Fatal("the transaction must fail")
	}
	if got := spanner.ErrCode(saveErr); got != grpccodes.AlreadyExists {
		t.Errorf("code = %v, want AlreadyExists: %v", got, saveErr)
	}
	if want := []int64{1}; !reflect.DeepEqual(counts, want) {
		t.Errorf("counts = %v, want %v", counts, want)
	}
	if got := readSingers(t, client, 1000, 100); len(got) != 1 {
		t.Errorf("nothing must be saved by the failed transaction: %+v", got)
	}
}

// noPrimaryKey cannot be updated because it has no primary key.
type noPrimaryKey struct {
	Name string
}

func (m *noPrimaryKey) IsNew() bool {
	return false
}

func TestSaveAllSendsNothingWhenStatementCannotBeBuilt(t *testing.T) {
	// a nil transaction panics if it is used
	counts, err := ssorm.SaveAll(context.Background(), nil, []ssorm.Saver{newSingers(1000)[0], &noPrimaryKey{Name: "name"}})
	if err == nil || len(counts) != 0 {
		t.Fatalf("SaveAll = %v, %v, want an error", counts, err)
	}
	for _, want := range []string{"models[1]", "noPrimaryKey", "no primary key set"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q must contain %q", err, want)
		}
	}
}

// saveQueryLogs runs f and returns the logged insert and update queries.
func saveQueryLogs(t *testing.T, client *spanner.Client, f func(ctx context.Context, txn *spanner.ReadWriteTransaction) error) []string {
	t.Helper()
	buf := &bytes.Buffer{}
	inTransaction(t, client, zerolog.New(buf).WithContext(context.Background()), f)

	var logs []string
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var entry struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("failed to parse log %q: %v", line, err)
		}
		logs = append(logs, entry.Message)
	}
	return logs
}

func TestSaveAllLogsSameQueriesAsInsertAndUpdate(t *testing.T) {
	client, _ := newSaveAllClient(t)

	var want []string
	for _, message := range saveQueryLogs(t, client, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		return saveOneByOne(ctx, txn, append(newSingers(1000), updatedSingers(1000)...))
	}) {
		if !strings.HasPrefix(message, "Simple Write Query:") {
			want = append(want, message)
		}
	}
	if len(want) != 4 {
		t.Fatalf("expected 4 queries, got %q", want)
	}
	if _, err := client.Apply(context.Background(), []*spanner.Mutation{spanner.Delete("Singers", spanner.Key{1000}), spanner.Delete("Singers", spanner.Key{1001})}); err != nil {
		t.Fatalf("failed to delete rows: %v", err)
	}

	got := saveQueryLogs(t, client, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, append(newSingers(1000), updatedSingers(1000)...))
		return err
	})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("logs = %q, want %q", got, want)
	}
}

type recordedEvent struct {
	name  string
	attrs []attribute.KeyValue
}

// recordedSpan is a recording span that keeps what is set to it.
type recordedSpan struct {
	trace.Span
	name   string
	attrs  []attribute.KeyValue
	events []recordedEvent
	status codes.Code
	ended  bool
}

func (s *recordedSpan) IsRecording() bool                   { return true }
func (s *recordedSpan) End(...trace.SpanEndOption)          { s.ended = true }
func (s *recordedSpan) SetStatus(code codes.Code, _ string) { s.status = code }
func (s *recordedSpan) AddEvent(name string, options ...trace.EventOption) {
	config := trace.NewEventConfig(options...)
	s.events = append(s.events, recordedEvent{name: name, attrs: config.Attributes()})
}

type spanRecorder struct {
	spans []*recordedSpan
}

func (r *spanRecorder) Tracer(string, ...trace.TracerOption) trace.Tracer { return r }

func (r *spanRecorder) Start(ctx context.Context, name string, options ...trace.SpanStartOption) (context.Context, trace.Span) {
	config := trace.NewSpanStartConfig(options...)
	span := &recordedSpan{Span: trace.SpanFromContext(context.Background()), name: name, attrs: config.Attributes()}
	r.spans = append(r.spans, span)
	return trace.ContextWithSpan(ctx, span), span
}

// recordSpans makes ssorm send its spans to the returned recorder.
func recordSpans(t *testing.T, opts ...ssormotel.Option) *spanRecorder {
	t.Helper()
	recorder := &spanRecorder{}
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(recorder)
	ssorm.UseTrace(opts...)
	t.Cleanup(func() {
		otel.SetTracerProvider(previous)
		ssorm.UseTrace()
	})
	return recorder
}

func hasAttribute(attrs []attribute.KeyValue, want attribute.KeyValue) bool {
	for _, attr := range attrs {
		if attr == want {
			return true
		}
	}
	return false
}

func TestSaveAllRecordsOneSpanWithStatements(t *testing.T) {
	client, _ := newSaveAllClient(t)
	recorder := recordSpans(t, ssormotel.WithQueryStatement())
	ctx, _ := recorder.Start(context.Background(), "parent")

	inTransaction(t, client, ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, newSingers(1000))
		return err
	})

	if len(recorder.spans) != 2 {
		t.Fatalf("expected the parent and 1 span, got %+v", recorder.spans)
	}
	span := recorder.spans[1]
	if !strings.Contains(span.name, "tests."+t.Name()) {
		t.Errorf("span name = %q, want the caller of SaveAll", span.name)
	}
	if !span.ended || span.status != codes.Unset {
		t.Errorf("the span must end without an error: %+v", span)
	}
	for _, want := range []attribute.KeyValue{attribute.String("db.system", "spanner"), attribute.Int("db.operation.batch.size", 2)} {
		if !hasAttribute(span.attrs, want) {
			t.Errorf("attributes = %v, want %v", span.attrs, want)
		}
	}
	if len(span.events) != 2 {
		t.Fatalf("expected 1 event for each statement, got %+v", span.events)
	}
	for i, want := range []string{"SingerId_0:1000", "SingerId_0:1001"} {
		attrs := span.events[i].attrs
		if len(attrs) != 1 || attrs[0].Key != "db.statement" || !strings.HasPrefix(attrs[0].Value.AsString(), "INSERT INTO") || !strings.Contains(attrs[0].Value.AsString(), want) {
			t.Errorf("event = %+v, want the statement with %q", span.events[i], want)
		}
	}
}

func TestSaveAllRecordsNoStatementsByDefault(t *testing.T) {
	client, _ := newSaveAllClient(t)
	recorder := recordSpans(t)
	ctx, _ := recorder.Start(context.Background(), "parent")

	inTransaction(t, client, ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, newSingers(1000))
		return err
	})

	if len(recorder.spans) != 2 || len(recorder.spans[1].events) != 0 {
		t.Errorf("expected 1 span without events, got %+v", recorder.spans)
	}
}

func TestSaveAllRecordsErrorOnSpan(t *testing.T) {
	client, _ := newSaveAllClient(t)
	recorder := recordSpans(t)
	ctx, _ := recorder.Start(context.Background(), "parent")

	var counts []int64
	_, err := client.ReadWriteTransaction(ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		var err error
		counts, err = ssorm.SaveAll(ctx, txn, append(newSingers(1000), newSingers(1000)...))
		return err
	})
	if err == nil {
		t.Fatal("the transaction must fail")
	}
	if want := []int64{1, 1}; !reflect.DeepEqual(counts, want) {
		t.Errorf("counts = %v, want %v", counts, want)
	}
	if len(recorder.spans) != 2 || recorder.spans[1].status != codes.Error || !recorder.spans[1].ended {
		t.Errorf("expected 1 ended span with an error, got %+v", recorder.spans)
	}
}

func TestSaveAllRecordsNoSpanWithoutRecordingParent(t *testing.T) {
	client, _ := newSaveAllClient(t)
	recorder := recordSpans(t)

	inTransaction(t, client, context.Background(), func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		_, err := ssorm.SaveAll(ctx, txn, newSingers(1000))
		return err
	})

	if len(recorder.spans) != 0 {
		t.Errorf("expected no spans, got %+v", recorder.spans)
	}
}
