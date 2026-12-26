# Analysis 조회와 owner HTTP 격리 구현 검증

Context [ADR-102 접수 정책](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md)의
조회 `pollTradingAnalysisStatus`·`listTradingAnalysisRuns`와, [접수](ANALYSIS_ADMISSION_VERIFICATION.md)를 포함한 세
operation의 owner HTTP를 격리 구현했다(2026-12-23). 공개 schema는 context `openapi/drafts/trading-review-analysis-run.yaml`을
따른다. **기본 Main은 이 route를 켜지 않는다.** owner runtime의 [선택 설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)은 후속으로 더했고 기본 꺼짐이다. 이 단위에 Worker, Compute, 결과 조회, Core 중계는
없다. 어떤 환경에도 migration을 적용하지 않았다.

## 설계

| operation | 내부 route | 위임 scope | 성공 |
|---|---|---|---|
| `runTradingAnalysis` | `POST /internal/trading-review/v1/ledger-revisions/{ledgerRevisionId}/analyses` | `trading-review:analysis:admit` | `202` |
| `pollTradingAnalysisStatus` | `GET /internal/trading-review/v1/analysis-runs/{analysisRunId}` | `trading-review:analysis:run:read` | `200` |
| `listTradingAnalysisRuns` | `GET /internal/trading-review/v1/books/{bookId}/analysis-runs` | `trading-review:analysis:runs:list` | `200` |

audience는 `refinvest:trading-review:analysis:v1`이다. caller마다 operation별로 허용하며 기본은 거절이고, 지금 허용할 수 있는
caller는 `core-api`뿐이다.

| 항목 | 내용 |
|---|---|
| 조회 contract | [`contract/runquery`](../internal/modules/analysis/contract/runquery/runquery.go)의 `Get`·`List`. 결과는 접수와 같은 `Run` |
| 조회 기능 | [`analysis/runquery`](../internal/modules/analysis/runquery/runquery.go)([Use Case](../internal/modules/analysis/runquery/internal/application/query.go), [PostgreSQL](../internal/modules/analysis/runquery/internal/adapter/postgres/reader.go)) |
| Record contract | [`contract/analysisaccess`](../internal/modules/tradingrecord/contract/analysisaccess/access.go). Book의 현재 접근과 차단된 Session. [구현](../internal/modules/tradingrecord/analysisaccess/analysisaccess.go) |
| HTTP | [`analysis/ownerhttp`](../internal/modules/analysis/ownerhttp/ownerhttp.go) |
| 위임·권위 | 기존 gate를 그대로 쓰고 [`owneradmission.Authorize`](../internal/modules/tradingrecord/contract/owneradmission/analysis.go)로 Analysis에 연다 |
| 공유 | `Run`은 [`analysis/internal/domain`](../internal/modules/analysis/internal/domain/run.go)으로, 행 읽기는 [`runrow`](../internal/modules/analysis/internal/adapter/postgres/runrow/runrow.go)로 옮겼다. owner HTTP의 header·page·body 해석은 [`platform/httpinput`](../internal/platform/httpinput/input.go)으로 옮겨 `tradingrecord`와 함께 쓴다 |
| 저장 | [`0006`](../migrations/analysis/0006_run_list_index.sql) 목록 index |
| 조립 | [`bootstrap.NewAnalysisHTTP`](../internal/bootstrap/analysis_http.go). Main은 [설정](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md)으로 켤 때 같은 route를 공용 gate 뒤에 둔다 |

### 조회

- 두 조회는 `REPEATABLE READ` transaction 하나에서 상위 확인, 차단 Session, total, items를 읽는다. 다른 격리 수준의 Runner로
  조립하면 아무것도 읽지 않고 `503`이다.
- 단건은 `(Run ID, owner)`로 찾는다. 없으면 `404`, Book·Account가 비활성·삭제면 `410`, Run이 쓴 Revision의 Session이 삭제
  대기·tombstone이면 `410`이다. 저장한 Run의 Book 행이 없으면 부재가 아니라 저장 이상(`500`)이다.
- 목록은 Book을 확인한 뒤 차단 Session의 Run을 items와 total에서 함께 뺀다. 순서는 `createdAt DESC`, Run ID 오름차순이고
  page가 total을 넘으면 빈 items다.
- 원본 파일만 삭제한 Session은 차단이 아니다.

### HTTP

- 순서는 route → trace·요청 크기·TLS·credential → 위임 profile → 현재 권위 → 입력 해석 → Use Case다.
- 접수 body는 16 KiB 이하의 JSON object이고 `analysisConfig`(object), `analyticsVersionSet`(object 또는 null),
  `publishAsLatest`(bool)만 받는다. config 내용의 판정은 Use Case가 하며
  [모양 오류는 `400`, 값의 뜻 오류는 `422`](ANALYSIS_ADMISSION_VERIFICATION.md#요청-모양과-값의-뜻)다. 후속으로 기간의 거래가 많으면
  [`422 ANALYSIS_TRADE_COUNT_EXCEEDED`](ANALYSIS_TRADE_LIMIT_VERIFICATION.md)다.
- Run ID는 opaque다. 다른 표기의 ID는 `404`, percent encoding·query·body는 `400`이다. 목록의 Book ID가 canonical 숫자가 아니면
  `400`이다. 제공하지 않는 method·path는 body 없는 `404`다.
- 모든 응답에 `Cache-Control: no-store`를 둔다.
- 오류 body는 `code`·`message`·`traceId`·`retryable` 네 개다. `retryable`은 rollback을 확인한 `409 CONCURRENT_MODIFICATION`과
  `503`·`504`에서만 true다. commit 결과를 모르면 요청 기한이 지났거나 요청이 취소된 뒤에도
  `503 RUN_TRADING_ANALYSIS_OUTCOME_UNKNOWN`을 낸다.
- `startedAt`은 선택 field이고 저장하는 값이 없어 내지 않는다.
- `FAILED`의 `failure`는 `code`·`message`·`retryable`이다. message는 고정 문구이고 `details`는 내지 않는다. `code`가 공개
  `TradingReviewFailureCode` 밖이면 `500`이다.
- `COMPLETED`는 `resultId`·`resultHash`·`evidenceHash`가 필수인데 저장할 column이 없다. 발행 단위 전까지 `500`으로 거절한다.
  (후속: [U9](ANALYSIS_COMPLETED_RUN_VERIFICATION.md)가 발행된 결과로 채운다. 발행된 결과가 없는 `COMPLETED`는 계속 `500`이다.)
  목록에 그런 Run이 하나라도 있으면 그 page 전체가 `500`이다.

## 수용 조건과 결과

격리 PostgreSQL 17(Windows, loopback `refinvest_integration`, 이 작업 전용 cluster)에서 Go가 직접 발행한 V2 Revision과
production 조립의 TLS handler로 확인했다. 권위 서버와 위임 key는 test fixture다.

| ID | 조건 | 결과 | 증거 |
|---|---|---|---|
| ANH-A01 | operation별 audience·scope·caller 허용. 다른 profile은 권위에 묻기 전에 거절 | 통과 | [gate test](../internal/modules/tradingrecord/internal/adapter/inbound/delegation/analysis_test.go), [통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_http_test.go) |
| ANH-A02 | 접수 `202`와 단건·목록이 같은 표현을 낸다. 같은 key 재호출, payload·의도 충돌 | 통과 | 통합 test |
| ANH-A03 | 부재·타인은 `404` | 통과 | 통합 test |
| ANH-A04 | 삭제한 Book·Account의 조회·목록·접수는 `410` | 통과 | 통합 test, production 삭제 접수 조립 |
| ANH-A05 | 차단 Session의 Run은 `410`이고 items·total에서 빠진다. 원본만 삭제한 Session은 보인다 | 통과 | 통합 test. Session 삭제와 원본 삭제의 행은 SQL로 만들었다 |
| ANH-A06 | `createdAt DESC`·ID 오름차순, page·size 경계 | 통과 | 통합 test |
| ANH-A07 | 조회 중에 commit한 Run·삭제는 page와 total 어느 쪽에도 없다. `READ COMMITTED` Runner는 거절 | 통과 | 통합 test `TestAnalysisRunQueriesReadOneSnapshot` |
| ANH-A08 | 오류 표, `retryable`, `no-store`, 기한·취소 뒤의 commit 결과 불명 | 통과 | [handler test](../internal/modules/analysis/ownerhttp/ownerhttp_test.go) |
| ANH-A09 | 공개 schema로 낼 수 없는 상태와 어긋난 page는 보내지 않는다 | 통과 | handler test, 통합 test |

### 검사

Go 1.27.4 windows/amd64에서 2026-12-23에 실행했다. 기준은 접수 branch `d4fc417` 위의 작업본이다.

| 검사 | 결과 |
|---|---|
| `gofmt`(LF 정규화), `go build ./...`, `go vet ./...`, `internal/architecture`, 문서 링크(`--changed`) | 통과 |
| `go mod tidy -diff` | 줄끝(CRLF) 차이만 있음. `go.mod`·`go.sum`은 바꾸지 않음 |
| `go test -p 1 -count=1 -timeout 40m ./...`(격리 DB 필수) | **실패 있음.** 60개 package 통과. `bootstrap`·`accountcreate`·`accountlist`·`bookdeletion`·`importcreate`·`platform/httpserver`에서 최상위 test 17개 실패 |
| 위에서 실패한 17개를 하나씩 재실행 | 모두 통과. 둘은 여러 번 시도했다(2회, 3회) |
| 새 test(`TestAnalysisHTTP…`, `TestAnalysisRunQueries…`, gate·handler·조회 단위 test) | 통과 |
| `importcreate`의 `-run Analysis`(접수 test 포함) 4회 | **1회만 전부 통과.** 나머지 3회는 접수·분석 입력 test의 준비 단계에서 실패. 새 조회·HTTP test는 4회 모두 실패 없음 |
| `main`(접수 #299, Run 정리 #300) merge 뒤 build·vet·architecture·단위 test, `importcreate`의 `-run Analysis` 1회 | 통과. 전체 suite는 merge 뒤에 다시 실행하지 않음 |
| `-race` | 미실행(로컬 Windows). Linux CI 몫 |
| 실제 Core 위임·권위 서버, Core→Go 경로, 운영 DB migration | 미실행 |

실패 메시지는 loopback `listen`의 Windows `os_error 10014`, `integration DB identity verification failed`, 발행 fixture의
`tick`·`poll`이 `false`인 경우, Worker가 기한 안에 상태를 기록하지 못한 경우다. 10014 밖의 원인은 확인하지 못했다. 접수
단계에서도 같은 증상이 있었다([접수 검사](ANALYSIS_ADMISSION_VERIFICATION.md#검사)).

## 열기 전에 남은 것

- (완료) [삭제의 Run 정리](ANALYSIS_RUN_DELETION_VERIFICATION.md)는 발송한 적 없는 Run까지였다. 보낸 Run은 [U4](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md), 결과가 있는 Run은 [U8](ANALYSIS_RESULT_STORAGE_VERIFICATION.md)이 더했다.
- 결과 조회 구현([U13](ANALYSIS_RESULT_READ_VERIFICATION.md)이 Review·Metric을, [U14](ANALYSIS_REVIEW_UNIT_READ_VERIFICATION.md)가 ReviewUnit을 더했다)과 결과 발행(U11). `COMPLETED`의 표현은 [U9](ANALYSIS_COMPLETED_RUN_VERIFICATION.md)가 더했다.
- (완료) [Main의 runtime 설정 선택](ANALYSIS_OWNER_RUNTIME_VERIFICATION.md).
- Core 중계, 실제 Core 위임 발급과 권위 서버, Auth의 Member 잠금 함수.
- Worker, `startedAt`, 100건 목록 응답의 크기·지연 측정.

## 정책에 확인할 것

- canonical UUID가 아닌 Revision ID의 접수는 `404`다(Use Case의 기존 판정).
- 삭제 Worker가 Run 행을 지운 뒤의 단건 조회는 `410`이 아니라 `404`다. 이 조합은 test하지 않았다(삭제 접수 직후의 `410`만 확인).
