# 삭제의 Analysis Run 정리 격리 구현 검증

ImportSession·Book·Account 삭제가 [접수한 Analysis Run](ANALYSIS_ADMISSION_VERIFICATION.md)을 함께 중단하고 지운다
(2026-12-23). 정본은 [ADR-102 접수 정책](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md)과
[ADR-100 Session 삭제 정책](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_DELETE_IMPORT_SESSION_POLICY.md)이다.
**접수는 여전히 열려 있지 않다.** Main·HTTP에 새로 연결한 것은 없고 어떤 환경에도 migration을 적용하지 않았다.

후속(2026-12-24): [U4](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)가 아래 범위를 넓혔다. 준비·binding까지의 Run은 입력 파일과 함께 지우고, Compute에 보낸 Run은
`ABSENT`를 확인한 뒤 지운다. 아래 "닫은 범위"·"적용 순서"·"하지 않은 것"은 2026-12-23 시점의 기록이며 현재 규칙과 필요한 migration은 U4 기록을 본다.

## 닫은 범위

지금 Go에는 분석 Worker가 없다. 그래서 **발송한 적 없는 Run**(Run `PENDING`·`QUEUED`·`version=0`, Dispatch `PENDING`)은
identity·Run·Dispatch·key의 DB 행이 전부이며, 그 행을 지우면 부재가 증명된다. Compute job, 입력 파일, 결과, 최신 분석
포인터는 만들어진 적이 없다.

그 밖의 Run(`RUNNING`·`COMPLETED`·`FAILED`, 지금은 SQL로만 만들 수 있다)과 Run 행이 없는 identity는 DB 밖에 무엇이
남았는지 증명할 수 없다. 삭제는 `CANCELLING_JOBS`에서 기다리고 checkpoint를 남기지 않으며 아무 행도 지우지 않는다.
다른 보류와 같은 24시간 실행 기한이 적용되며, 이 보류가 기한을 넘기는 경로는 확인하지 않았다. **분석 Worker를 만드는 단위가 이 조건을 lease·Compute job·입력
파일·결과·최신 포인터 정리로 넓혀야 한다.** 그 전까지는 Worker가 Run을 건드리는 순간 그 범위의 삭제가 끝나지 않는다.

## 설계

| 항목 | 내용 |
|---|---|
| 작업 집합 | 삭제 접수 Tx에서 Run ID를 저장한다. Book·Account는 기존 task table, Session은 [`0005`](../migrations/analysis/0005_run_deletion.sql)의 새 task table. Session은 `import_session_id`가 그 Session인 Run만 센다 |
| Record contract | [`bookdelete.AnalysisRuns`](../internal/modules/tradingrecord/contract/bookdelete/execution.go)(`Removable`·`Purge`·`VerifyAbsent`), [`accountdelete.AnalysisRuns`](../internal/modules/tradingrecord/contract/accountdelete/execution.go)(`Removable`·`Purge`). Analysis가 구현하고 bootstrap이 연결한다 |
| 중단 | 접수 Tx의 Account·Book·Session 차단이 새 접수를 막는다. Dispatch 상태는 바꾸지 않는다(`PENDING`만 있고 보내는 Worker가 없다) |
| 중단 확인 | `COMPUTE_RUNTIME`·`TEMPORARY_COPIES` checkpoint는 `Removable`이 참일 때만 남긴다 |
| 삭제 | `PRIMARY_DATA` Tx 안에서 Record가 Revision을 지우기 전에 key 폐기 → Dispatch → Run → identity 순으로 지운다([`runcleanup`](../internal/modules/analysis/deletion/internal/adapter/postgres/runcleanup/runcleanup.go)). Account는 내부 Book의 primary 정리 Tx에서 지운다 |
| 부재 증거 | 작업 집합이 원 요청·개수와 일치하고, 저장한 Run·identity가 없으며, 범위에 새 identity가 없다. primary 재실행, `DERIVED_RESULTS`, 완료에서 다시 확인한다 |
| 잠금 순서 | Record의 기존 순서 그대로다. Account control → Account → Book(→ Session) → 삭제 요청을 잠근 뒤 같은 Tx에서 Analysis를 부른다. 접수도 Account control부터 잠그므로 둘은 직렬화된다 |
| 멱등성 | 삭제를 다시 실행해도 지운 Run은 0행이다. 형제 요청(Session → Book → Account)이 먼저 지운 Run은 부재로 확인한다. commit한 checkpoint가 있으면 지우지 않고 부재만 확인한다 |

삭제 SQL에서 `analysis_run_count=0` 조건을 뺐다. 재처리는 계속 0만 허용한다. Session 삭제 접수는 Run이 있어도 진행하고,
Book에 **Run 행이 없는 identity**가 있을 때만 `ErrUnavailable`로 거절한다(어느 Session의 것인지 모른다).

### 삭제한 Run의 key

key 행은 남기고 `run_id`를 비운 뒤 지운 삭제 요청 ID를 적는다. 같은 key의 접수는 `ErrPayloadConflict`다. 삭제한
Revision을 다시 지정한 접수는 source 확인이 key보다 먼저라 `ErrDeleted` 또는 `ErrNotFound`이므로, key 확인까지 온 요청은
항상 다른 Revision이고 ADR-102의 "같은 key, 다른 요청은 충돌"과 같다. **보존 기한은 정책이 정하지 않았고 두지 않았다.**

## 적용 순서

이 코드의 삭제 접수·Worker는 `migrations/analysis/0001`~`0005`가 모두 있어야 동작한다. 이전에는 `0001`~`0003`이면 됐다.
[integration의 삭제 E2E script](https://github.com/refinvest-dev/integration/blob/9c17086/scripts/owner_query_import_session_delete_e2e.py)는
`0001`·`0002`를 골라 적용하므로, 이 변경을 포함한 Go를 고정할 때 뒤 migration을 더해야 한다. `0005`는 `0004` 뒤에 적용한다.

## 수용 조건과 결과

격리 PostgreSQL 17(Windows, loopback `refinvest_integration`, 이 작업 전용 cluster)에서 Go가 발행한 V2 Revision, production
삭제 접수·Worker 조립으로 확인했다. DB 밖의 사본은 부재로 응답하는 stub이다. 새 test는
[Run 삭제 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_run_deletion_test.go)다.

| ID | 조건 | 결과 |
|---|---|---|
| ARD-A01 | Session·Book·Account 삭제가 Run이 있는 범위를 `COMPLETED`까지 끝내고, 범위 안 Run·Dispatch·identity만 지우고, key를 폐기하며, 범위 밖 Run과 key는 남긴다 | 통과 |
| ARD-A02 | 폐기한 key로 남은 Revision을 접수하면 `ErrPayloadConflict`, 지운 Revision은 `ErrDeleted`·`ErrNotFound` | 통과 |
| ARD-A03 | 같은 Run을 센 Session → Book → Account 삭제가 차례로 끝난다(Account는 독립 Book과 내부 Book을 함께 가진다) | 통과. 셋을 모두 접수한 뒤 안쪽부터 실행했다. 상위 Worker가 먼저 돌아 기다리는 순서는 만들지 않았다 |
| ARD-A04 | `RUNNING`·`COMPLETED`·`FAILED` Run, Run 없는 identity(Book·Account)는 `CANCELLING_JOBS`에 머물고 checkpoint·행 변화가 없다 | 통과. 상태는 SQL로 만들었다 |
| ARD-A05 | Run 없는 identity가 있는 Book의 Session 삭제 접수는 `ErrUnavailable`, 요청 없음 | 통과 |
| ARD-A06 | Run을 지운 뒤 Record의 Revision 삭제가 실패하면 Run도 되돌아오고 `PRIMARY_DATA`가 없으며, 다음 시도가 둘 다 지운다 | 통과 |
| ARD-A07 | Worker가 Run을 지우는 동안 온 접수는 기다린 뒤 폐기 key는 충돌, 지운 Revision은 삭제 | 통과(세 삭제 각각) |
| ARD-A08 | 삭제 접수와 분석 접수의 두 commit 순서·잠금 대기([경합 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_admission_deletion_test.go)) | 통과. Session도 Run 1개를 센다 |

### 검사

Go 1.27 windows/amd64에서 2026-12-23에 실행했다.

| 검사 | 결과 |
|---|---|
| `go build ./...`, `go vet ./...`, `gofmt`(바꾼 파일, LF 정규화), 문서 링크(`--changed`) | 통과 |
| `go test -p 1`(`internal/modules/tradingrecord`·`analysis`, `internal/workflow`, `internal/architecture`, 격리 DB 필수) | **실패 있음.** `bookdeletion`·`importcreate`·`normalization/internal/adapter/compute`에서 일부 test 실패 |
| 위에서 실패한 test를 하나씩 재실행 | 모두 통과(Worker Main 2건은 3번째). 그중 `TestBookWorkerObjectPurgeRejectsInvalidRetainedEvidence`는 `analysis_run_count`를 신호로 쓰던 사례를 작업 집합 손상으로 고친 뒤 통과 |
| `go test -p 1`(`cmd`, `internal/bootstrap`·`platform`·`testsupport`) | `platform/httpserver`만 loopback `listen` 오류로 실패, 3번째 통과 |
| 새 test와 삭제 경합 test를 함께 다시 실행 | 통과 |
| 문서 링크 전체 | 5개 broken. 고치지 않은 문서가 가리키는 sibling `context` checkout의 부재 파일 |
| `experiments`, `-race`(로컬 Windows) | 미실행 |

실패 원인은 그 결함을 빼면 loopback `listen`의 Windows `os_error 10014`류, DB 연결 확인·fixture 준비 실패, 발행 fixture의
`receive`·`poll`이 `false`인 경우로 [접수 기록](ANALYSIS_ADMISSION_VERIFICATION.md#검사)과 같은 양상이다. 각 실패의 원인을 모두
확인하지는 못했다.

## 하지 않은 것

- 분석 Worker가 만든 lease·Compute job·입력 파일·결과·최신 포인터의 정리.
- 삭제와 무관한 보존(P365D)·회원 탈퇴의 Run 정리.
- 재처리 Run(계속 0만 허용).
- commit 결과 불명 뒤의 primary 재실행을 따로 만든 test. 재실행 분기(`VerifyAbsent`)는 `DERIVED_RESULTS`·완료 확인과 같은
  조건을 쓰지만 유실 주입으로 확인하지 않았다.
- Core→Go→Compute 실제 경로, 운영 DB migration, `-race`(로컬 Windows).

## 정책에 확인할 것

- 삭제한 Run의 `Idempotency-Key`를 언제까지 보존하는가. 재처리는 `P180D`가 정해져 있고 분석은 없다.
- `deletionGeneration` 가운데 어느 값이 Run 실행을 막는가([접수 기록](ANALYSIS_ADMISSION_VERIFICATION.md#정책에-확인할-것)의 질문
  그대로). 지금 삭제는 generation이 아니라 상위 차단과 작업 집합으로 판단한다.
