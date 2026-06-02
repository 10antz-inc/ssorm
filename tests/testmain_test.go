package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	"cloud.google.com/go/civil"
	"cloud.google.com/go/spanner"
	adminpb "google.golang.org/genproto/googleapis/spanner/admin/database/v1"

	database "cloud.google.com/go/spanner/admin/database/apiv1"
)

// ---------------------------------------------------------------------------
// エミュレータ接続設定
// ---------------------------------------------------------------------------

const (
	emulatorGRPC = "localhost:9010" // gRPC エンドポイント（Spanner クライアント用）
	emulatorHTTP = "localhost:9020" // REST エンドポイント（インスタンス/DB 管理用）
	projectID    = "spanner-emulator"
	instanceID   = "test"
	databaseID   = "test"
	dbPath       = "projects/spanner-emulator/instances/test/databases/test"
)

// ---------------------------------------------------------------------------
// TestMain — エミュレータ自動セットアップ
// ---------------------------------------------------------------------------

// TestMain は統合テスト実行前にエミュレータのセットアップを行います。
// エミュレータが起動していない場合はテストをスキップします（exit 0）。
// セットアップ手順:
//  1. TCP でエミュレータの起動確認
//  2. SPANNER_EMULATOR_HOST 環境変数の設定
//  3. インスタンス/データベース/テーブル/テストデータの自動作成
func TestMain(m *testing.M) {
	// エミュレータが起動しているか TCP で確認
	conn, err := net.DialTimeout("tcp", emulatorGRPC, 2*time.Second)
	if err != nil {
		fmt.Println("SKIP: Spanner emulator not available at", emulatorGRPC)
		fmt.Println("Start with: docker compose up -d")
		os.Exit(0)
	}
	conn.Close()

	// SPANNER_EMULATOR_HOST を設定
	os.Setenv("SPANNER_EMULATOR_HOST", emulatorGRPC)

	// インスタンス・データベース・テーブル・テストデータを作成
	if err := setupEmulator(); err != nil {
		fmt.Println("FAIL: emulator setup:", err)
		os.Exit(1)
	}

	os.Exit(m.Run())
}

// ---------------------------------------------------------------------------
// セットアップ処理
// ---------------------------------------------------------------------------

// setupEmulator はエミュレータ上にインスタンス・データベース・テーブル・テストデータを作成します。
// 冪等性を保証するため、既存データベースを削除してから再作成します。
func setupEmulator() error {
	// 1. REST API でインスタンスを作成（既に存在する場合は 409 で無視）
	if err := createInstance(); err != nil {
		return fmt.Errorf("create instance: %w", err)
	}

	// 2. 既存データベースを削除して再作成（冪等性を保証）
	dropDatabase() // エラーは無視（存在しない場合）

	// 3. REST API でデータベースを作成
	if err := createDatabase(); err != nil {
		return fmt.Errorf("create database: %w", err)
	}

	// 4. Admin API で DDL を適用
	if err := applyDDL(); err != nil {
		return fmt.Errorf("apply DDL: %w", err)
	}

	// 5. Spanner Client でテストデータを挿入
	if err := insertTestData(); err != nil {
		return fmt.Errorf("insert test data: %w", err)
	}

	return nil
}

// ---------------------------------------------------------------------------
// データベース管理（REST API）
// ---------------------------------------------------------------------------

// dropDatabase はデータベースを REST API で削除します。
// 冪等性のため、エラーは無視します。
func dropDatabase() {
	url := fmt.Sprintf("http://%s/v1/%s", emulatorHTTP, dbPath)
	req, _ := http.NewRequest(http.MethodDelete, url, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return
	}
	resp.Body.Close()
}

// createInstance は REST API でインスタンスを作成します。
// 既に存在する場合（HTTP 409）はエラーを返しません。
func createInstance() error {
	url := fmt.Sprintf("http://%s/v1/projects/%s/instances", emulatorHTTP, projectID)
	body := map[string]interface{}{
		"instanceId": instanceID,
		"instance": map[string]interface{}{
			"config":      fmt.Sprintf("projects/%s/instanceConfigs/emulator-config", projectID),
			"displayName": "Test",
			"nodeCount":   1,
		},
	}
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// 409 = already exists → 正常
	if resp.StatusCode != 200 && resp.StatusCode != 409 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// createDatabase は REST API でデータベースを作成します。
// 既に存在する場合（HTTP 409）はエラーを返しません。
func createDatabase() error {
	url := fmt.Sprintf("http://%s/v1/projects/%s/instances/%s/databases", emulatorHTTP, projectID, instanceID)
	body := map[string]interface{}{
		"createStatement": fmt.Sprintf("CREATE DATABASE `%s`", databaseID),
	}
	b, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	// 409 = already exists → 正常
	if resp.StatusCode != 200 && resp.StatusCode != 409 {
		msg, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("HTTP %d: %s", resp.StatusCode, msg)
	}
	return nil
}

// ---------------------------------------------------------------------------
// DDL 適用（Admin API）
// ---------------------------------------------------------------------------

// applyDDL は Admin API を使用してテーブル定義（DDL）を適用します。
// Singers, Albums, Concerts, Tags, DataTypes の 5 テーブルを作成します。
func applyDDL() error {
	ctx := context.Background()
	adminClient, err := database.NewDatabaseAdminClient(ctx)
	if err != nil {
		return err
	}
	defer adminClient.Close()

	ddlStatements := []string{
		`CREATE TABLE Singers (
			SingerId        INT64     NOT NULL,
			FirstName       STRING(1024),
			LastName        STRING(1024),
			TestTime        TIMESTAMP,
			TestSpannerTime TIMESTAMP,
			TagIds          ARRAY<STRING(36)>,
			Numbers         ARRAY<INT64>,
			CreateTime      TIMESTAMP NOT NULL,
			UpdateTime      TIMESTAMP NOT NULL OPTIONS(allow_commit_timestamp=true),
			DeleteTime      TIMESTAMP
		) PRIMARY KEY (SingerId)`,

		`CREATE TABLE Albums (
			SingerId INT64 NOT NULL,
			AlbumId  INT64 NOT NULL,
			Title    STRING(1024)
		) PRIMARY KEY (SingerId)`,

		`CREATE TABLE Concerts (
			SingerId  INT64 NOT NULL,
			ConcertId INT64 NOT NULL,
			Price     INT64 NOT NULL
		) PRIMARY KEY (SingerId)`,

		`CREATE TABLE Tags (
			TagId      STRING(36) NOT NULL,
			Name       STRING(256) NOT NULL,
			DeleteTime TIMESTAMP,
			CreateTime TIMESTAMP NOT NULL,
			UpdateTime TIMESTAMP NOT NULL OPTIONS(allow_commit_timestamp=true)
		) PRIMARY KEY(TagId)`,

		`CREATE TABLE DataTypes (
			DataTypesId  INT64     NOT NULL,
			FirstName    STRING(1024),
			TestTime     TIMESTAMP,
			ArrayString  ARRAY<STRING(36)>,
			ArrayInt64   ARRAY<INT64>,
			ArrayFloat64 ARRAY<FLOAT64>,
			BoolValue    BOOL,
			FloatValue   FLOAT64,
			DateValue    DATE,
			CreateTime   TIMESTAMP NOT NULL,
			UpdateTime   TIMESTAMP NOT NULL,
			DeleteTime   TIMESTAMP
		) PRIMARY KEY (DataTypesId)`,
	}

	op, err := adminClient.UpdateDatabaseDdl(ctx, &adminpb.UpdateDatabaseDdlRequest{
		Database:   dbPath,
		Statements: ddlStatements,
	})
	if err != nil {
		return err
	}
	return op.Wait(ctx)
}

// ---------------------------------------------------------------------------
// テストデータ挿入（Spanner Client）
// ---------------------------------------------------------------------------

// insertTestData は Spanner Client の InsertOrUpdate ミューテーションでテストデータを挿入します。
// Singers(4件), Albums(4件), Concerts(4件), Tags(4件), DataTypes(1件) を挿入します。
func insertTestData() error {
	ctx := context.Background()
	client, err := spanner.NewClient(ctx, dbPath)
	if err != nil {
		return err
	}
	defer client.Close()

	now := time.Now()
	tagIDs := []string{
		"a3eb54bd-0138-4c22-b858-41bbefc5c050",
		"a3eb54bd-0138-4c22-b858-41bbefc5c051",
	}
	numbers := []int64{1, 2}

	// Singers テストデータ（4 件）
	singerMutations := []*spanner.Mutation{
		spanner.InsertOrUpdate("Singers",
			[]string{"SingerId", "FirstName", "LastName", "TagIds", "Numbers", "CreateTime", "UpdateTime"},
			[]interface{}{int64(12), "Melissa", "Garcia", tagIDs, numbers, now, spanner.CommitTimestamp}),
		spanner.InsertOrUpdate("Singers",
			[]string{"SingerId", "FirstName", "LastName", "TagIds", "Numbers", "CreateTime", "UpdateTime"},
			[]interface{}{int64(13), "Russell", "Morales", tagIDs, numbers, now, spanner.CommitTimestamp}),
		spanner.InsertOrUpdate("Singers",
			[]string{"SingerId", "FirstName", "LastName", "TagIds", "Numbers", "CreateTime", "UpdateTime"},
			[]interface{}{int64(14), "Jacqueline", "Long", tagIDs, numbers, now, spanner.CommitTimestamp}),
		spanner.InsertOrUpdate("Singers",
			[]string{"SingerId", "FirstName", "LastName", "TagIds", "Numbers", "CreateTime", "UpdateTime"},
			[]interface{}{int64(15), "Dylan", "Shaw", tagIDs, numbers, now, spanner.CommitTimestamp}),
	}

	// Albums テストデータ（4 件）
	albumMutations := []*spanner.Mutation{
		spanner.InsertOrUpdate("Albums", []string{"SingerId", "AlbumId", "Title"}, []interface{}{int64(12), int64(1), "Garcia"}),
		spanner.InsertOrUpdate("Albums", []string{"SingerId", "AlbumId", "Title"}, []interface{}{int64(13), int64(2), "Morales"}),
		spanner.InsertOrUpdate("Albums", []string{"SingerId", "AlbumId", "Title"}, []interface{}{int64(14), int64(3), "Long"}),
		spanner.InsertOrUpdate("Albums", []string{"SingerId", "AlbumId", "Title"}, []interface{}{int64(15), int64(4), "Shaw"}),
	}

	// Concerts テストデータ（4 件）
	concertMutations := []*spanner.Mutation{
		spanner.InsertOrUpdate("Concerts", []string{"SingerId", "ConcertId", "Price"}, []interface{}{int64(12), int64(1), int64(100)}),
		spanner.InsertOrUpdate("Concerts", []string{"SingerId", "ConcertId", "Price"}, []interface{}{int64(13), int64(2), int64(200)}),
		spanner.InsertOrUpdate("Concerts", []string{"SingerId", "ConcertId", "Price"}, []interface{}{int64(14), int64(3), int64(300)}),
		spanner.InsertOrUpdate("Concerts", []string{"SingerId", "ConcertId", "Price"}, []interface{}{int64(15), int64(4), int64(400)}),
	}

	// Tags テストデータ（4 件）
	tagMutations := []*spanner.Mutation{
		spanner.InsertOrUpdate("Tags", []string{"TagId", "Name", "CreateTime", "UpdateTime"}, []interface{}{"a3eb54bd-0138-4c22-b858-41bbefc5c050", "Rock", now, spanner.CommitTimestamp}),
		spanner.InsertOrUpdate("Tags", []string{"TagId", "Name", "CreateTime", "UpdateTime"}, []interface{}{"a3eb54bd-0138-4c22-b858-41bbefc5c051", "Pop", now, spanner.CommitTimestamp}),
		spanner.InsertOrUpdate("Tags", []string{"TagId", "Name", "CreateTime", "UpdateTime"}, []interface{}{"a3eb54bd-0138-4c22-b858-41bbefc5c052", "Anime", now, spanner.CommitTimestamp}),
		spanner.InsertOrUpdate("Tags", []string{"TagId", "Name", "CreateTime", "UpdateTime"}, []interface{}{"a3eb54bd-0138-4c22-b858-41bbefc5c053", "Dance", now, spanner.CommitTimestamp}),
	}

	// DataTypes テストデータ（1 件）— 各種データ型の動作確認用
	dataTypeMutations := []*spanner.Mutation{
		spanner.InsertOrUpdate("DataTypes",
			[]string{"DataTypesId", "FirstName", "TestTime", "ArrayString", "ArrayInt64", "ArrayFloat64", "BoolValue", "FloatValue", "DateValue", "CreateTime", "UpdateTime"},
			[]interface{}{int64(26), "Melissa", now, []string{"array_str_1", "array_str_2"}, []int64{11, 12}, []float64{1.001, 2.003}, true, 3.003, civil.Date{Year: 2021, Month: 9, Day: 28}, now, now}),
	}

	// 全ミューテーションを結合して一括適用
	var all []*spanner.Mutation
	all = append(all, singerMutations...)
	all = append(all, albumMutations...)
	all = append(all, concertMutations...)
	all = append(all, tagMutations...)
	all = append(all, dataTypeMutations...)

	_, err = client.Apply(ctx, all)
	return err
}
