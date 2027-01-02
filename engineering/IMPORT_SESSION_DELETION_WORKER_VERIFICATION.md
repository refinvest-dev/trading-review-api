# ImportSession 삭제 Worker 검증

[실행 설계](../docs/design/workflow-deletion-storage/import-session-execution.md)의
[구현 순서](../docs/design/workflow-deletion-storage/import-session-execution.md#구현-순서) 5다.
[접수와 위임](IMPORT_SESSION_DELETION_ADMISSION_VERIFICATION.md)·[상위 실행 대조](IMPORT_SESSION_DELETION_PARENT_VERIFICATION.md)의 후속이며,
Session 접수의 HTTP·Main 연결은 아직 없다.

## 구현

- **Workflow.** Book의 `BookWorker`·`BookCycle`과 항목 처리 코드를 그대로 쓴다. Session 요청의 작업 집합·lease 컬럼·단계가 같다.
  lease의 `BookID`는 Session이 속한 Book이고, 대상 Session은 요청의 `target_id`다.
- **Store.** 실행 Store에 범위(kind)를 두었다. 선점·잠금·대조·DB 정리·완료 SQL 중 다른 부분만 Session용으로 정의한다.
  Book의 접수 SQL과 동작은 바꾸지 않았다.
- **선점.** 원 `TRADING_IMPORT_SESSION / IMPORT_SESSION_SUBTREE` 요청만 선점한다. 작업 집합이 없는 요청, legacy `IMPORT_SUBTREE`,
  Book·Account·Raw-only 요청은 선점하지 않는다. Account·Book의 ACTIVE를 요구하지 않는다.
- **DB 정리.** 이 Session의 evidence에 묶인 행만 지운다. 최신 포인터가 지우는 Revision을 가리키면 남은 최대 번호 또는 null로 바꾸고
  Book `version`을 올린다. 다른 Session의 Revision이 이 Session의 evidence를 참조하면 아무것도 지우지 않고 저장 이상으로 처리한다.
  이때 Worker는 readiness를 내리고 lease 만료 뒤 다시 시도하며, 24시간이 지나면 요청이 `FAILED`가 된다.
- **Reprocessing·Analysis.** 접수와 같이 Run이 0건이고 Book에 Run identity가 없어야 통과한다. 완료는 두 모듈의 부재를 한 Tx에서 확인한다.
- **조립.** 전용 모드 `import-session-deletion`, 설정 접두사 `TRADING_REVIEW_IMPORT_SESSION_DELETE_`, 기본 꺼짐.
  Book과 같은 root·Compute 설정이 모두 필요하다.

## migration과 권한

Book 삭제 Worker가 쓰는 migration에 [tradingrecord/0010](../migrations/tradingrecord/0010_import_session_deletion.sql),
[analysis/0002](../migrations/analysis/0002_session_deletion_inventory.sql)가 필요하다. Worker의 DB role에는 Book 삭제 Worker와 같은
원장 정리 권한과 `trading_books` 갱신 권한이 있어야 한다. 운영 DB의 적용과 권한은 확인하지 않았다.
Core의 `trading_ledger_revision_records` index(V23)는 Worker를 켜기 전의 선행 조건이며 운영 적용을 확인하지 않았다.
[`trading_ledger_allocations`의 index 두 개](LEDGER_DELETION_SIZE_VERIFICATION.md#결정)도 선행 조건이다. Core V24([core-api#230](https://github.com/refinvest-dev/core-api/pull/230))가 만들며 운영 적용은 확인하지 않았다.

## 격리 PostgreSQL 결과

[Worker 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_worker_test.go)와
[Main 테스트](../internal/modules/tradingrecord/tests/integration/bookdeletion/session_worker_main_test.go)를
로컬 PostgreSQL 17의 임시 스키마에서 실행했다. 앞의 것은 실제 cycle에 외부 정리 결과를 가짜로 준다.
같은 Book에 두 Session이 있고 두 Session이 같은 `recordId`를 쓴다.

| 상황 | 결과 |
|---|---|
| Session 하나 삭제 | `COMPLETED`, 체크포인트 6개. 대상의 행은 없고 남은 Session의 Revision·record·배분은 그대로다. `PENDING` ACK는 남는다. |
| 최신 포인터 | 다른 Revision, 남은 최대 번호, null로 바뀌고 `version`이 1 오른다. 그 사이 다른 Session이 발행했으면 바뀌지 않는다. |
| 먼저 접수된 Raw-only | 진행 중·`FAILED`·remediation 진행 중에는 대기, 완료·remediation 완료 뒤 `COMPLETED` |
| 위치를 모르는 원본 | `PURGING_OBJECTS`에 머문다. |
| 종속 Revision | 저장 이상, DB 정리 없음 |
| 나중에 접수된 Book·Account | Session이 먼저 완료하고 상위도 `COMPLETED` |
| DB 정리 Tx의 응답 유실과 미전송 | 다시 선점해 `COMPLETED` |
| lease 만료 | 다시 선점하며 이전 lease는 거절 |
| 24시간 초과 | `FAILED`, 차단된 Session은 남는다. |
| 다른 범위의 요청 | Book Worker는 Session 요청을, Session Worker는 Book 요청을 선점하지 않는다. |
| 명시 Worker 모드 | 실제 파일 정리와 TLS Compute fake(Run 2개)로 `COMPLETED`, 다른 파일은 남는다. |

## 전체 검사

2026-12-20에 Windows와 로컬 PostgreSQL 17에서 실행했다.

| 검사 | 결과 |
|---|---|
| 변경한 Go 파일의 `gofmt`, `go build ./...`, `go vet ./...`, `internal/architecture` | 통과 |
| 전체 테스트 | 병렬 실행에서 13건 실패. 모두 로컬 DB·TLS 접속 또는 listener 오류 형태였다. |
| 실패 13건의 재실행 | 10건은 첫 재실행에서 통과했다. Worker Main 3건은 다시 listener 오류(10014)가 났고 하나씩 실행해 통과했다. |

## 미실행

- `-race`와 CI, 실제 Compute·Core·서비스 E2E, 운영 DB·mount·권한.
- 지원 최대 record 수에서 DB 정리 Tx가 tick 안에 끝나는지 확인하는 규모 검증.
- Session 요청의 `DELETED` 원본 파일이 한쪽 root에 남은 경우. Book과 같은 코드이며 Session fixture로는 따로 실행하지 않았다.
- DB 정리 외 단계의 저장 응답 유실. Book과 같은 코드다.
