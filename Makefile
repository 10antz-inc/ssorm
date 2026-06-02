.PHONY: test test-unit test-integration emulator-up emulator-down

# 全テスト（エミュレータ自動起動 → テスト実行 → 停止）
test:
	@docker compose up -d --wait 2>/dev/null || true
	@SPANNER_EMULATOR_HOST=localhost:9010 go test ./... -count=1 -v
	@docker compose down 2>/dev/null || true

# ユニットテストのみ（エミュレータ不要）
test-unit:
	go test $$(go list ./... | grep -v '/tests') -count=1

# 統合テストのみ（エミュレータ必要）
test-integration:
	SPANNER_EMULATOR_HOST=localhost:9010 go test ./tests/... -count=1 -v

# エミュレータ起動
emulator-up:
	docker compose up -d

# エミュレータ停止
emulator-down:
	docker compose down
