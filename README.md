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

* Run all tests (emulator auto-start → test → stop)
    ```
    make test
    ```

* Or run manually
    ```
    docker compose up -d --wait
    SPANNER_EMULATOR_HOST=localhost:9010 go test ./... -count=1 -v
    docker compose down
    ```

Tracing
=========

```go
ssorm.UseTrace()
```

Additional Tracing Option
=========
```go
import (
  "go.opentelemetry.io/otel/trace"

  "github.com/10antz-inc/ssorm/v2"
  "github.com/10antz-inc/ssorm/v2/instrumentation/ssormotel"
)

func main() {
  ssorm.UseTrace(
    // add attribute 'db.statement'
    ssormotel.WithQueryStatement(),
    // set the created TraceProvider.
    ssormotel.WithTracerProvider(provider trace.TracerProvider),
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
