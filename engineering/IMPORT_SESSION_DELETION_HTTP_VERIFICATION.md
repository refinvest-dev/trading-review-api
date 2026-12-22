# ImportSession DELETE HTTP와 Main 선택

[Context ADR-100](https://github.com/refinvest-dev/context/blob/020f6d609050cb08eba2939c10f35c8b2db9955d/docs/TRADING_REVIEW_DELETE_IMPORT_SESSION_POLICY.md)의
내부 `DELETE /internal/trading-review/v1/import-sessions/{sessionId}`(`deleteOwnerTradingImportSession`)를
[격리 접수](IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)에 연결했다.
[Raw-only DELETE](RAW_ARTIFACT_DELETION_HTTP_VERIFICATION.md)와 같은 구성이며 기본값은 모두 꺼져 있다.
[구현 순서](../docs/design/workflow-deletion-storage/import-session-execution.md#구현-순서) 6 중 Go HTTP·Main까지다.

## Main 설정

- 보호된 owner runtime snapshot에서 `importSessionDeleteEnabled: true`를 설정한다. 기본값은 `false`다.
  `core-api` caller에만 `deleteImportSessionAllowed: true`를 부여한다. 다른 caller와 selector 없는 허용은 시작 전에 거절한다.
- 다른 쓰기와 같은 영속 Snowflake allocator를 쓴다. 명시한 node와 timeout, 해당 node의 사전 seed가 필요하다.
- 이 operation의 허용은 Raw-only·Book·Account 삭제와 Session 조회 permission과 독립이다.
- 접수만 켜면 요청이 진행되지 않는다. 진행에는 기본 꺼진 [`import-session-deletion` Worker](IMPORT_SESSION_DELETION_WORKER_VERIFICATION.md)가 필요하다.

## 요청 처리

1. TLS·Core 서비스 credential·RS256 위임·caller 권한을 확인한다. 위임은 `aud=refinvest:trading-review:import:v1`과
   `scope=trading-review:import:session:delete`를 정확히 요구한다. 다른 scope는 authority 호출 전에 `403 CALLER_NOT_ALLOWED`다.
2. canonical 양수 int64 경로 ID와 단일 `Idempotency-Key`를 해석한다. query·body·인코딩된 경로는 `400`이다.
3. 접수 Tx가 `lock_trading_import_session_delete_member`로 현재 Member와 승인 revision을 공유 잠금한 뒤
   [접수](IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)의 키 판정·소유 검증·차단을 수행한다. 요청 ID는 새 요청일 때만 Tx 밖에서 준비한다.
4. 202는 `DeletionRequest`이고 `targetType`은 `TRADING_IMPORT_SESSION`이다. `requestedScope`는 저장한 값을 그대로 낸다.
   새 요청은 `IMPORT_SESSION_SUBTREE`, 보존된 legacy 요청은 `IMPORT_SUBTREE`이며 그 밖의 값은 `500`이다.
5. 롤백이 확인된 경합은 재시도 가능한 `409 CONCURRENT_MODIFICATION`, 커밋 결과를 모르면
   `503 DELETE_IMPORT_SESSION_OUTCOME_UNKNOWN`이며 같은 키·가져오기로 원 요청을 복구한다.

Book·Account DELETE의 `subtreedelete` adapter에 Session 대상을 더했다. 오류 본문의 `retryable`은 503·504에 더해
`CONCURRENT_MODIFICATION`만 true다. Book·Account에는 이 오류가 없어 기존 응답은 같다.

## Auth 선행 조건

Member 잠금 함수는 Auth가 소유한다. Go는 `lock_trading_import_session_delete_member(bigint, bigint) → boolean`
(true 허용, false 거절, NULL revision 변경)에 의존한다. 테스트 fixture
([후보 SQL](../internal/modules/tradingrecord/tests/integration/bookdeletion/testdata/session-delete-authority-candidate.sql))는
Core Auth 후보([core-api#211](https://github.com/refinvest-dev/core-api/pull/211))의 함수를 시험용 권위 테이블에 설치한 것이다.
함수 이름과 caller 권한 컬럼 `import_session_delete_allowed`는 Context에 아직 기록하지 않았다.
**후보는 운영 DDL이 아니며 Go는 운영 DDL을 적용하지 않는다.**

## 검증 범위

| 검증 | 범위 | 상태 |
|---|---|---|
| [handler 단위](../internal/modules/tradingrecord/deletion/internal/adapter/http/subtreedelete/session_test.go) | 18개 필드, 저장된 scope 표기 보존과 다른 값 거절, ADR-100 오류 14종 | 실행·통과 |
| [위임 gate](../internal/modules/tradingrecord/internal/adapter/inbound/delegation/session_delete_test.go) | 전용 profile·현재 revision, 다른 scope·audience 8종이 authority 전에 거절, 전용 caller 권한, 설정 거절, 커밋 응답 유실 보존 | 실행·통과 |
| [Main selector·TLS 마운트](../internal/bootstrap/owner_runtime_test.go) | selector·permission 결속, 미선택 404·선택 401 | 실행·통과 |
| [PostgreSQL HTTP 통합](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_http_test.go) | 실제 TLS·권위 fixture·Core 후보 함수. 접수·원 키·새 키 결속·타 대상 키 충돌·caller grant 철회·Member 차단·ID 준비 중 revision 변경·COMMIT 응답 유실 | 실행·통과(로컬 PostgreSQL 17) |

2026-12-20 로컬 Windows에서 `gofmt`·`go build ./cmd/...`·`go vet ./...`가 통과했다. `-race`는 실행하지 않았다.
`TRADING_REVIEW_REQUIRE_DB=1`의 `go test ./...` 첫 실행은 50개 package가 통과하고 2개가 실패했다.
`bookdeletion`은 3분 제한을 넘었고 `importcreate`는 3건(fixture 설정 1, Main 기동 2)이 실패했다. 이후 `importcreate`는 단독으로 통과했다.
`bookdeletion`은 두 묶음으로 나눠 동시에 돌려 한 묶음이 통과했고, 다른 묶음의 Book Worker 2건(fixture 설정 실패, listener `os_error 10014`)은
단독 재실행에서 통과했다. 전체가 한 번에 통과한 로컬 실행은 없다.

## CI 시간 제한

main의 최근 CI에서 `bookdeletion` package는 104~176초였고 `go test`의 package 제한은 3분이었다. 테스트를 더하면서
[workflow](../.github/workflows/transaction-spike.yml)의 제한을 5분으로 올렸다. job 제한(15분)은 그대로다.

## 남은 조건

Core의 공개 DELETE [중계](https://github.com/refinvest-dev/core-api/blob/939b8bafdf9aaa994dc493770b17f567aeaa02bc/engineering/IMPORT_SESSION_DELETE_RELAY.md)([core-api#212](https://github.com/refinvest-dev/core-api/pull/212))와 [서비스 E2E](https://github.com/refinvest-dev/integration/blob/96720829e100274d6db1ba0e48d3e50168b700d6/docs/import-session-deletion-main-e2e.md)([integration#94](https://github.com/refinvest-dev/integration/pull/94))는 이 기록 뒤에 연결했다.
E2E가 확인하지 않은 범위는 [증적](https://github.com/refinvest-dev/integration/blob/96720829e100274d6db1ba0e48d3e50168b700d6/evidence/import-session-deletion-main/2026-12-20-service-e2e.json)의 `notVerified`를 따른다. Context의 함수·컬럼 이름 기록, Auth DDL의 운영 적용·Go role 부여,
운영 Snowflake node seed, Core 삭제 Worker 중단과 단일 writer 전환(ADR-097), 운영 인계는 별도이며 운영 활성화나 서비스 수용이 아니다.
