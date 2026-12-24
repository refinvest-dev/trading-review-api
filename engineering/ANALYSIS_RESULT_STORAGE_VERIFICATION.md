# 분석 결과 저장과 삭제 확장(U8) 격리 구현 검증

[D14의 구현 후속 단위](../docs/design/analysis-worker/result-publication-and-ack.md#구현-후속-단위) 중 U8이다(2026-12-25).
결과와 ACK를 담을 schema를 두고, Session·Book·Account 삭제가 그 row와 Book의 최신 분석 포인터까지 정리한다.

**결과를 쓰는 code는 없다.** 수신·staging(U10), 발행·ACK(U11), 완료 Run의 공개 표현(U9)은 후속이고 test는 결과를 SQL로 만든다.
`migrations/analysis/0012`와 `migrations/tradingrecord/0012`는 테스트 schema에만 적용했고 기존 DB에는 적용·baseline·repair하지 않았다.
**분석 접수는 활성화하지 않는다.**

대조한 source: Context `3106d56`의
[ADR-102 최신 분석 포인터](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#최신-분석-포인터),
[ADR-106 결과의 원천과 보존](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_RESULT_READ_POLICY.md#결과의-원천과-보존),
[Result Integrity](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_RESULT_INTEGRITY.md)와
`openapi/compute-api.yaml`의 Analytics ACK 요청.

## 구현

| 위치 | 내용 |
|---|---|
| [`analysis/0012`](../migrations/analysis/0012_result_storage.sql) | 결과 header·chunk·metric·membership·unit, ACK outbox, 포인터 대체 조회용 index |
| [`tradingrecord/0012`](../migrations/tradingrecord/0012_latest_analysis_run.sql) | `trading_books.latest_analysis_run_id`. Analysis table로의 FK는 없다 |
| [Run 정리](../internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup/runcleanup.go) | 보낸 `COMPLETED` Run의 보류 해제, 결과·ACK 삭제, 부재 확인. 삭제와 확인이 같은 table 목록을 읽는다 |
| [Session의 Analysis 쪽](../internal/modules/analysis/deletion/internal/adapter/postgres/sessiondeletion/inventory.go) | 삭제 대상 Run인지(`Captured`), 포인터를 대신할 Run(`LatestRun`) |
| [contract](../internal/modules/tradingrecord/contract/bookdelete/execution.go) | `AnalysisRuns`에 위 두 capability. Session 삭제만 공급한다 |
| [포인터 이동](../internal/modules/tradingrecord/deletion/internal/adapter/postgres/bookdeletion/latest_analysis_run.go) | `PRIMARY_DATA` Tx에서 `latestRevisionId`를 옮긴 뒤 포인터를 바꾼다 |
| [Book row 정리](../internal/modules/tradingrecord/deletion/internal/adapter/postgres/deletionworkset/book_primary.go) | Book·Account 삭제는 `latestRevisionId`를 비우는 문장에서 포인터도 비운다 |

## 규칙

- 보낸 Run은 `COMPLETED`여도 Compute runtime 삭제의 `ABSENT` 뒤에 지운다. **보낸 적 없는 `COMPLETED` Run은 계속 보류한다.**
- 결과와 ACK는 Run·Dispatch보다 먼저, Revision과 같은 `PRIMARY_DATA` Tx에서 지운다. staging 중인 결과도 지운다.
- 부재 확인은 captured Run마다 identity·Run·결과 다섯 table·ACK에 row가 없음을 본다. Record 쪽은 포인터가 captured Run을 가리키지
  않음을 본다. 확정한 뒤의 재실행에서 가리키면 무결성 오류다.
- Session 삭제에서 포인터가 captured Run이면, 남은 `COMPLETED`·`publishAsLatest` Run 중 새 `latestRevisionId`를 분석한 가장 나중
  접수(`created_at`, 같으면 Run ID) Run으로, 없으면 null로 바꾼다. 다른 Run이면 바꾸지 않는다.
- 포인터를 옮기면 `latestRevisionId`를 옮길 때와 같이 Book의 `version`과 `updated_at`을 올린다.
- 대체 Run이 아직 끝나지 않은 다른 삭제의 대상일 수 있다. 그 삭제가 실행될 때 다시 옮긴다.
- Raw-only 삭제는 결과·ACK·포인터를 바꾸지 않는다.

## 설계에 없거나 다르게 한 것

| 항목 | 구현 | 이유 |
|---|---|---|
| ACK outbox의 table | `trading_analysis_result_acks`, `(run_id, attempt_token)`당 하나. Run을 참조하고 결과 header를 참조하지 않는다 | D14는 column을 정하지 않았다. 폐기(`DISCARDED_STALE`)한 결과는 header가 없다. U11이 필요하면 새 migration으로 바꾼다 |
| counts·section digest | 문서 JSON text 두 column. header의 descriptor 값은 모두 `NOT NULL` | header는 descriptor를 확인한 뒤 만든다 |
| unit의 분류 표시 | `classified` | D14-1은 이름을 정하지 않았다 |
| 포인터를 비우고 다시 쓰기 | Revision을 옮긴 뒤 한 번에 바꾼다 | 삭제 task가 captured Run ID를 남겨 지운 뒤에도 판단할 수 있다. 같은 Tx라 결과가 같다 |

## 설정과 적용 순서

- `book-deletion`·`account-deletion`·`import-session-deletion` Worker는 이 변경부터 **`analysis/0012`와 `tradingrecord/0012`가 있어야**
  삭제를 실행한다. 분석을 쓴 적이 없어도 같다. 없는 DB에서는 삭제 실행이 실패해 재시도를 소모한다. 배포 전에 적용한다.
  `raw-artifact-deletion`은 두 migration을 읽지 않는다. 새 설정 값은 없다.
- `analysis/0012`는 `0011` 뒤에 적용한다. `tradingrecord/0012`는 `trading_books`에 nullable column 하나를 더한다.
- integration의 삭제 E2E가 이 Go를 고정하려면 두 migration을 더해야 한다. 이 작업에서는 integration을 수정하지 않았다.

## 수용 기준

격리 PostgreSQL, production 삭제 접수·Worker 조립, 실제 입력 파일, test용 TLS Compute의
[`analysis_result_deletion_test.go`](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_result_deletion_test.go)다.
**결과·ACK·완료 상태는 SQL로 만들었다.**

| ID | 결과 | test |
|---|---|---|
| ARP-A01 | 통과 | `TestAnalysisDeletionRemovesResults`(Session·Book·Account, `PENDING` 동안 row 유지, staging·폐기 ACK 포함, 형제 범위 유지), `TestAnalysisResultsOutliveARawOnlyDeletion` |
| ARP-A02 | 통과 | `TestAnalysisSessionDeletionMovesTheLatestPointer`(7가지), `TestAnalysisPointerMoveRollsBackWithThePrimaryPurge` |

## 실행

2026-12-25, Windows 11, Go 1.27.4, 이 검증만을 위해 만든 PostgreSQL 17 cluster(`::1:55432`, `refinvest_integration`)다.
5432·5433의 기존 DB는 쓰지 않았다.

**overlay를 썼다.** 이 PC는 loopback `bind`·`listen`이 WinError 10014로 자주 실패해(probe 200회 중 148회), 저장소 밖에 둔
`go test -overlay`로 표준 library `net`의 socket 생성을 새 socket으로 다시 시도하게 했다. 저장소 code와 CI에는 없다.
overlay 없이 실행한 첫 시도는 연결 실패로 test가 깨졌다.

### 검사 결과

| 검사 | 결과 |
|---|---|
| `gofmt`(LF 기준, `cmd`·`internal`·`experiments`) | 통과 |
| `go build ./cmd/...`, `go vet ./...` | 통과 |
| `internal/architecture` | 통과 |
| `go test ./...`(overlay, 필수 DB) 첫 전체 실행 | **실패.** 61개 package 통과, 7개 package 실패 |
| 실패한 test의 재실행 | 아래 간헐 실패를 빼고 통과 |
| `bookdeletion` package 전체 재실행 | **test 1개 실패.** 단독 실행은 통과 |
| `python -B scripts/check-doc-links.py --changed` | 통과 |

첫 전체 실행의 실패는 두 가지였다.

- **이 변경의 누락.** `bookdeletion`의 test fixture가 `analysis/0011`·`0012`를 설치하지 않아 삭제가 실패했다.
  [fixture](../internal/modules/tradingrecord/tests/integration/bookdeletion/run_inventory_test.go)에 두 migration을 더했다.
- **환경.** 다른 package의 실패는 timeout과 서버 기동 실패였고, 다시 실행해 통과했다.

**간헐 실패.** 서버를 test process 안에서 띄우는 test는 overlay를 써도 `listener` 단계의 WinError 10014로 가끔 실패했다.
마지막 `bookdeletion` 전체 실행의 `TestBookDeletionWorkerMainCompletesAndResumes`가 그 경우이며 같은 code의 단독 실행은 통과했다.
재실행부터는 test가 만드는 binary에도 적용되도록 overlay를 `GOFLAGS`로 지정했다.

**미실행.** `go test -race`, Linux(CI), 별도 환경 변수가 필요한 test(실제 Compute 연동·크기 측정 등)는 실행하지 않았다.
import pin 공급 검사는 해당 파일을 바꾸지 않아 대상이 아니다.

## 큰 결과의 삭제 시간

D14-8의 확인이다. 같은 cluster의 별도 DB에 `0012`의 table만 두고 **Run 하나**의 합성 결과(압축되지 않는 chunk 100 MiB, 5 MB Metric
셋, membership 30만, unit 10만 row)를 `run_id`로 지웠다. 여섯 `DELETE`와 commit은 약 1.4초였다(chunk 1.0초). test를 함께 실행하던
PC의 한 번 측정이며 WAL·replica·운영 저장소는 보지 않았다.

삭제 Worker의 `TICK_TIMEOUT` 기본값은 20초다. Run 하나는 안에 든다. **한 삭제가 이 크기의 결과를 여러 개 지우는 경우는 측정하지
않았고**, 단순히 비례하면 열 몇 개에서 20초에 닿는다. D14-8이 말한 `ABSENT` 뒤의 bounded batch 단계는 더하지 않았다.
[ARP-A12](../docs/design/analysis-worker/result-publication-and-ack.md#수용-기준-초안)의 측정에서 결과 수를 늘려 다시 판단한다.

## 하지 않은 것

- 실제 Compute의 삭제, 실제 서비스 E2E, 기존 DB migration, 운영 역할·권한.
- 확정한 `PRIMARY_DATA`를 다시 실행할 때 포인터가 captured Run을 가리키면 거절하는 분기는 test하지 않았다.
- Book·Account 삭제가 포인터를 비우는 것은 Book row가 함께 없어져 따로 관찰하지 않았다.
- Core schema와의 인계. `latest_analysis_run_id`는 Core의 Flyway schema에 없는 column이다.
- Book 조회 응답의 `latestAnalysisRunId`([C8](../docs/design/analysis-worker/result-publication-and-ack.md#context에서-먼저-정할-것)).
