# Raw-only DELETE HTTP와 Main 선택

[Context ADR-098](https://github.com/refinvest-dev/context/blob/6855a57e585841b4c7dc050d922f3fd66717ecc2/docs/TRADING_REVIEW_RAW_DELETION_POLICY.md)의
내부 `DELETE /internal/trading-review/v1/source-artifacts/{artifactId}`(`deleteOwnerTradingSourceArtifact`)를
[격리 접수](RAW_ARTIFACT_DELETION_ADMISSION_VERIFICATION.md)에 연결했다. [Account DELETE](ACCOUNT_DELETION_HTTP_VERIFICATION.md)와
같은 구성이며, 기본값은 모두 꺼져 있다.

## Main 설정

- 보호된 owner runtime snapshot에서 `importArtifactDeleteEnabled: true`를 설정한다. 기본값은 `false`다.
  `core-api` caller에만 `deleteArtifactAllowed: true`를 부여한다. 다른 caller와 selector 없는 허용은 시작 전에 거절한다.
- 다른 쓰기와 같은 영속 Snowflake allocator를 쓴다. 명시한 node와 timeout, 해당 node의 사전 seed가 필요하다.
- 이 operation의 허용은 업로드·생성·조회·Book/Account 삭제 permission과 독립이다. 다른 permission이나 scope로 호출할 수 없다.

## 요청 처리

1. TLS·Core 서비스 credential·RS256 위임·caller 권한을 확인한다. 위임은 `aud=refinvest:trading-review:import:v1`과
   `scope=trading-review:import:artifact:delete`를 정확히 요구한다. 다른 scope는 authority 호출 전에 `403 CALLER_NOT_ALLOWED`,
   다른 audience는 `401 USER_DELEGATION_INVALID`다. Core authority 응답은 토큰·caller·scope와 대조한다.
2. canonical 양수 int64 경로 ID와 단일 `Idempotency-Key`를 해석한다. query·body·인코딩된 경로는 `400 REQUEST_INVALID`다.
3. 접수 Tx가 `lock_trading_source_artifact_delete_member`로 현재 Member와 승인 revision을 공유 잠금한다. 이어서
   기존 [접수](RAW_ARTIFACT_DELETION_ADMISSION_VERIFICATION.md)의 키 판정·소유 검증·차단을 수행한다.
4. **요청 ID는 새 요청일 때만 Tx 밖에서 준비한다.** ID 없이 한 번 호출해 원 키·새 키 결속을 먼저 처리하고, 새 요청이
   필요하다고 판정된 때만(`ErrIDRequired`) allocator를 호출해 두 번째 Tx에서 모든 권위·키·소유 검사를 다시 한다.
   그래서 재호출·새 키 결속·거절은 ID를 소비하지 않고, ID 준비 중 Member revision이 바뀌면 `503 AUTHORITY_UNAVAILABLE`이다.
5. 202는 기존 `DeletionRequest`의 `RAW_ONLY` 형태다. `primaryPurgeStatus`·`backupPurgeStatus`는 `NOT_APPLICABLE`이고
   `backupPurgeDueAt`은 없다. 객체·키·사본은 `objectPurgeStatus`, 영향 실행은 `computeRuntimePurgeStatus`로 검증된
   체크포인트만 반영한다. 보존된 `LEGACY_PARTIAL`은 바꾸지 않는다.
6. 롤백이 확인된 경합은 재시도 가능한 `409 CONCURRENT_MODIFICATION`, 커밋 결과를 모르면
   `503 DELETE_SOURCE_ARTIFACT_OUTCOME_UNKNOWN`이며 같은 키·원본으로 원 요청을 복구한다. 손상 매핑은 `500 INTERNAL_ERROR`다.

## Auth 선행 조건

Member 잠금 함수는 Account의 `lock_trading_account_delete_member`처럼 Auth가 소유한다. Go는
`lock_trading_source_artifact_delete_member(bigint, bigint) → boolean`(true 허용, false 거절, NULL revision 변경)에 의존하고, 테스트 fixture
([후보 SQL](../internal/modules/tradingrecord/tests/integration/bookdeletion/testdata/raw-artifact-delete-authority-candidate.sql))는
Account 후보를 따랐다. 이 이름과 caller 권한 컬럼 `artifact_delete_allowed`는 Context의
[리뷰 후보](https://github.com/refinvest-dev/context/blob/7b76edadf09e0459a8212a7f6fbcca4c37b5ffae/docs/TRADING_REVIEW_RAW_DELETION_WIRE_DRAFT.md)로 기록됐고
Core Auth([PR #200](https://github.com/refinvest-dev/core-api/blob/364f5ce256a42e43f3a5a7ff1d90d66290e543ec/engineering/RAW_DELETE_MEMBER_AUTHORITY.md))가 같은 이름으로 SQL 후보를 만들었다.
**후보는 Context가 채택한 정본이 아니다. 운영 DDL로 간주하지 않으며 Go는 운영 DDL을 적용하지 않는다.**

## 검증 범위

| 검증 | 범위 | 상태 |
|---|---|---|
| [handler 단위](../internal/modules/tradingrecord/deletion/internal/adapter/http/rawdelete/handler_test.go) | TLS fixture 서버·가짜 접수. 응답 형태(17개 필드), 검증된 체크포인트만의 진행, 엄격한 입력 15종, ADR-098 오류표 17종, 잘못된 receipt, 평문·credential 형태, 경로 매칭 | 실행·통과 |
| [위임 gate](../internal/modules/tradingrecord/internal/adapter/inbound/delegation/artifact_delete_test.go) | 전용 profile·현재 revision, 다른 scope·audience 7종이 authority 전에 거절, 다른 operation 미개방, 전용 caller 권한, 설정 거절, 커밋 응답 유실 보존 | 실행·통과 |
| [ID 준비](../internal/modules/tradingrecord/deletion/internal/application/artifactdeletion/prepared_id_test.go) | 재호출·결속은 ID 미소비, 새 요청만 한 번 할당, allocator 실패·취소·비정상 ID, 첫 호출 결과 보존 | 실행·통과 |
| [Authority 클라이언트](../internal/modules/tradingrecord/internal/adapter/outbound/coreauthority/profile_test.go), [Main selector 해석](../internal/bootstrap/owner_runtime_test.go) | 새 profile의 응답 scope 대조, selector·permission 결속, 지원하지 않는 caller·selector 우회 거절 | 실행·통과 |
| [Main TLS 마운트](../internal/bootstrap/owner_runtime_test.go) | 미선택 404·선택 401 경로를 `raw_artifact_delete_on`으로 추가 | 로컬은 컴파일만 했다(PostgreSQL이 없어 skip). **CI 통과(Linux, `-race`, 필수 PostgreSQL)**: PR #231 |
| [PostgreSQL HTTP 통합](../internal/modules/tradingrecord/tests/integration/bookdeletion/raw_artifact_http_test.go) | 실제 TLS·권위 fixture·Auth 후보 함수. 접수·원 키·새 키 결속·타 대상 키 충돌·Member 차단·ID 준비 중 revision 변경·COMMIT 응답 유실 복구 | 로컬은 컴파일·vet만 했다(테스트 DB 없음). **CI 통과(Linux, `-race`, 필수 PostgreSQL)**: PR #231 |

로컬 `go test ./...`는 46개 패키지가 통과했다. 그 세션에는 `TRADING_REVIEW_TEST_DATABASE_URL`이 없어 PostgreSQL을 쓰는 테스트가
모두 skip됐고, 새 통합 테스트와 기존 Raw-only 접수·Worker 통합 테스트도 실행하지 못했다.

PR #231의 CI는 `TRADING_REVIEW_REQUIRE_DB=1`로 `go test -race ./...`를 실행하므로 DB가 없으면 skip이 아니라 실패한다.
첫 실행(61744238)은 `Check formatting`(gofmt)에서 실패해 테스트 단계에 이르지 못했다. `ingress_test.go`의 서식을 고친 뒤
e1c915c가 통과했고, 이것이 위 테스트들의 첫 실제 실행이다. `go test`를 `-v` 없이 실행하므로 로그에는 패키지 단위
결과(`internal/bootstrap`, `tests/integration/bookdeletion`)만 남고 개별 테스트 이름은 남지 않는다.

## 남은 조건

Core의 공개 DELETE 중계([PR #201](https://github.com/refinvest-dev/core-api/blob/af51891a5351261d889887c3d62624380ff0ee69/engineering/RAW_DELETE_RELAY.md))와 서비스 E2E([PR #91](https://github.com/refinvest-dev/integration/blob/db189e74135185308f594e2bf087f3fc0cdc2849/docs/raw-artifact-deletion-main-e2e.md), 로컬 Windows)는 해당 저장소에서 연결했다. 이 기록은 Go 격리
HTTP·Main 선택만 다루며 그 결과를 Go 테스트의 증거로 읽지 않는다. 후보 이름의 Context 채택, Auth DDL의 운영 적용·Go role 부여,
운영 Snowflake node seed, Core 삭제 Worker 중단과 단일 writer 전환(ADR-097), 운영 인계는 별도이며 운영 활성화나 서비스 수용이 아니다.
