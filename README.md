SSORM
=========

SSORM is a simple spanner orm for Golang

Overview
=========

* Feature
    * Insert (Model)
    * Update (Model and Columns and Params)
    * Find (Model)
    * First (Model)
    * Count (Model)
    * Delete (Model and Where)
    * SubQuery (Model)
    * SoftDelete (Insert Update Find First Count Delete SubQuery)
    * SimpleQueryRead
    * SimpleQueryWrite
    * ToRefresh(reflect spanner values (include the generated column) when insert, update, softdelete)
    * SaveAll (insert or update models with a single BatchUpdate request)

* Supported data type
    * STRING
    * INT64
    * FLOAT64
    * ARRAY
    * BOOL
    * DATE
    * TIMESTAMP

* SSORM Tag
    * primary
    * create_time
    * update_time
    * delete_time
    * ignore_write
    * nullable_write

Test
=========

* Configure spanner-emulator && create instance && create database && insert record
    ```
    . ./tests/ddl/create_datbase.sh
    ```

* Run test
    ```
    go test -v ./tests/...
    ```

SaveAll
=========

`SaveAll` inserts the models whose `IsNew()` is true and updates the others, in order, with a single BatchUpdate request.

```go
func (m *Singers) IsNew() bool {
  return m.CreateTime.IsZero()
}

// models of the same type
counts, err := ssorm.SaveAll(ctx, txn, []*Singers{singer1, singer2})

// models of different types
counts, err := ssorm.SaveAll(ctx, txn, []ssorm.Saver{singer, tag})
```

* When a statement fails, `len(counts)` is the index of the failed model. It is also 0 when the request itself fails.
* `ToRefresh` is not available. Read an inserted model again before saving it again.

Tracing
=========

```go
ssorm.UseTracing()
```

Additional Tracing Option
=========
```go
import (
  "go.opentelemetry.io/otel/trace"

  "github.com/10antz-inc/ssorm"
  "github.com/10antz-inc/ssorm/ssormotel"
)

func main() {
  ssorm.UseTrace(
    // add attribute 'db.statement'
    ssormotel.WithQueryStatement(),
    // set the created TraceProvider.
    ssormotel.WithTraceProvider(provider trace.TraceProvider),
    // add any attribute
    ssormotel.WithAttributes(
      semconv.DBConnectionStringKey.String("projects/.../instances/.../databases/..."),
      semconv.DBSystemKey.String("Google Cloud Spanner"),
    )
  )
}

```

## License

Copyright (c) 2021 10ANTZ, Inc.

SSORM is released under the [MIT License](https://github.com/10antz-inc/ssorm/blob/master/LICENSE)
