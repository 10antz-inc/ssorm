package tests

import (
	"context"
	"testing"

	"cloud.google.com/go/spanner"
	"github.com/10antz-inc/ssorm/v2"
)

func TestSubQueryFirst(t *testing.T) {
	url := "projects/spanner-emulator/instances/test/databases/test"
	ctx := context.Background()

	client, _ := spanner.NewClient(ctx, url)
	defer client.Close()

	subSingers := Singer{}

	_, err := client.ReadWriteTransaction(ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		err := ssorm.Model(&subSingers).TableName("Singers").AddSub(Albums{}, "SingerId = ?", 12).AddSub(Concerts{}, "SingerId = ?", 12).First(ctx, txn)
		if err != nil {
			t.Fatalf("error deleting singer, got %v", err)
		}

		return err
	})

	if err != nil {
		t.Fatalf("error creating singer, got %v", err)
	}
}

func TestSubQueryFind(t *testing.T) {
	url := "projects/spanner-emulator/instances/test/databases/test"
	ctx := context.Background()

	client, _ := spanner.NewClient(ctx, url)
	defer client.Close()

	var subSingers []*Singer

	_, err := client.ReadWriteTransaction(ctx, func(ctx context.Context, txn *spanner.ReadWriteTransaction) error {
		err := ssorm.Model(&subSingers).Where("SingerId > ? and SingerId > ?", 12, 13).TableName("Singers").AddSub(Albums{}, "").AddSub(Concerts{}, "SingerId > ? and SingerId > ?", 12, 13).Find(ctx, txn)
		if err != nil {
			t.Fatalf("error deleting singer, got %v", err)
		}

		return err
	})

	if err != nil {
		t.Fatalf("error creating singer, got %v", err)
	}
}
