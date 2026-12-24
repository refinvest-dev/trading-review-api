# 삭제의 Analysis 입력·Compute 실행 자원 정리(U4) 격리 구현 검증

[D9](../docs/design/analysis-worker/preparation-deadline-and-leases.md)의 U4다(2026-12-24). ImportSession·Book·Account 삭제가
U1~U3이 만든 입력 파일·binding·grant를 지우고, **Compute에 create를 보낸 Run은 Compute의 실제 부재를 확인한 뒤** 지운다.
[삭제의 Run 정리](ANALYSIS_RUN_DELETION_VERIFICATION.md)가 보류하던 범위를 넓힌 것이다.

**분석 접수와 grant route는 켜지 않았다.** 분석 Worker·Main 연결(U5)은 없고 어떤 환경에도 migration을 적용하지 않았다.
다만 **삭제 Worker는 이미 Main에서 고를 수 있는 모드라 이 변경이 그 기동 조건을 바꾼다**([설정과 적용 순서](#설정과-적용-순서)).

후속(2026-12-25): [U8](ANALYSIS_RESULT_STORAGE_VERIFICATION.md)이 보낸 `COMPLETED` Run의 보류를 풀고 결과·ACK·최신 포인터 정리를 더했다.
아래 `COMPLETED` 보류와 필요한 migration은 2026-12-24 시점의 기록이다.

대조한 source: Context `83be1b1`의 [Analytics runtime 삭제](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_RUNTIME_DELETION.md#analytics-runtime-deletion)와
[ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md) C1·C2·C4, Compute `f7f6332`
(compute-api#139·#141의 `deleteTradingAnalyticsRuntime`).

## 삭제가 Run을 다루는 규칙

"보냈다"는 Dispatch에 send fence(`create_started_at`)나 job ID가 있다는 뜻이다.

| Run과 Dispatch | 삭제 |
|---|---|
| 보내지 않음: Run `PENDING`, Dispatch `PENDING`·`SUBMIT_READY`·`OBSOLETE`. 준비 중이거나 binding만 있는 Run | Compute를 부르지 않고 지운다. fence가 없다는 Go의 기록이 부재 증거다 |
| 보내지 않고 실패: Run `FAILED`, Dispatch `TERMINAL_FAILURE` | 위와 같다 |
| 보냄: Run `PENDING`·`RUNNING`·`FAILED`(`CREATE_UNKNOWN`·`CREATE_HELD`·`SUBMITTED`·job이 남은 `OBSOLETE` 포함) | `deleteTradingAnalyticsRuntime`이 `ABSENT`를 확인하기 전에는 아무것도 지우지 않는다 |
| 그 밖: `COMPLETED` Run, Run 행이 없는 identity, 위 조합에 없는 상태 | 계속 `CANCELLING_JOBS`에서 보류한다. 결과처럼 Compute 밖에 남은 것을 증명할 수단이 없다 |

## 설계

| 항목 | 내용 |
|---|---|
| 호출 | [Analytics deletion client](../internal/modules/analysis/deletion/internal/adapter/compute/client.go): TLS, redirect 없음, 응답 4 KiB·정확한 7개 field, 요청 identity 대조. DB Tx 밖에서 부르고 계획·기록 Tx는 삭제 lease를 다시 확인한다 |
| 진행 상태 | [`analysis/0010`](../migrations/analysis/0010_run_runtime_deletion.sql)이 세 삭제 task table에 `runtime_checked_at`·`runtime_verified_at`을 더한다. 한 tick에 Run 하나, 가장 오래 묻지 않은 것부터다 |
| 요청 identity | `coreAnalysisRunId`, `ledgerRevisionId`, `deletionRequestId`, `deletionGeneration`(그 삭제 요청의 generation, 1 이상) |
| `PENDING` | 응답의 `retryAfterSeconds` 뒤 다시 묻는다 |
| `409 DELETION_IDENTITY_CONFLICT` | **보류한다.** lease를 반환하고 1분 뒤 다시 묻는다. 재시도 예산을 쓰지 않고 완료·실패로 표시하지 않는다. 다른 Run의 확인은 계속한다. Worker는 `analysis_runtime_conflict`를 남긴다 |
| timeout·응답 유실·`503` 등 비-200·해석 불가 | 부재가 아니다. Book·Session은 기존 재시도 예산(5·10·20·40초, 다섯 번째는 `FAILED`·`DELETION_PARTIALLY_COMPLETED`)을 쓰고, Account는 lease 만료 뒤 다시 묻는다(기존 정규화 삭제와 같다) |
| 지우는 순서 | `PRIMARY_DATA` Tx 안에서 key 폐기 → grant → binding → 파일 행(작업 집합의 Revision) → Dispatch → Run → identity |
| 파일 | Record의 Revision 파일 정리가 RIA2 root와 **Go 분석 입력 root**를 같은 삭제 잠금·표식 아래에서 지우고 부재를 확인한다. 준비 writer가 살아 있으면 `CopyPending`이다. 형제 Run·중첩 삭제는 이미 없는 파일을 부재로 확인한다 |
| Raw-only | 분석 입력 파일·행·grant를 지우지 않는다(ADR-105 C4). Raw-only 삭제 Worker는 Go 분석 입력 root 설정을 거절한다 |
| 늦은 create | 삭제 접수 뒤의 선점·의도 commit은 닫힌 부모를 보고 `OBSOLETE`다. 이미 떠난 create는 Compute의 tombstone(`409 RUN_DELETED`)이 막는다. Run 행이 지워진 뒤 도착한 응답은 저장할 곳이 없어 버려진다 |
| Account | 작업 집합에 있는 모든 보낸 Run을 묻는다. 독립 Book의 Run도 포함하며, 그 Book의 요청과 겹쳐 물어도 Compute operation은 멱등하다 |

## 설정과 적용 순서

- `book-deletion`·`account-deletion`·`import-session-deletion` Worker는 **`{prefix}ANALYSIS_INPUT_ROOT`가 필수**다. 분석을 쓴 적이
  없어도 비어 있는 전용 디렉터리가 있어야 기동한다. Revision 저장소와 같은 경로를 쓸 수 없다. `raw-artifact-deletion`은 이 값을 거절한다.
  API의 grant route와 분석 Worker를 켜면 같은 root를 써야 한다.
- 세 삭제 Worker의 Compute 설정(origin·CA·key·timeout)을 Analytics 삭제 호출도 그대로 쓴다.
- 삭제 Worker는 `migrations/analysis/0001`~`0005`에 더해 `0007`~`0010`이 있어야 동작한다. 삭제 접수가 읽는 table은 이 변경에서
  늘지 않았다. `0006`(tradingrecord)과의 관계는 [U1 기록](ANALYSIS_INPUT_STORE_VERIFICATION.md)을 따른다.
- [integration의 삭제 E2E](https://github.com/refinvest-dev/integration/tree/main/scripts)가 이 Go를 고정하려면 새 설정과 위 migration을 더해야
  한다. 이 작업에서는 integration을 수정하지 않았다.

## 수용 조건과 결과

격리 PostgreSQL 17(Windows, loopback `refinvest_integration`, 이 작업 전용 cluster), production 삭제 접수·Worker 조립,
production 준비·제출 단계, 실제 파일 삭제, test용 TLS Compute로 확인했다. Compute fixture는 tombstone과 job을 흉내낸 것이며 **실제
Compute가 아니다.** 분석과 무관한 외부 사본은 부재로 응답하는 stub이다. 새 test는
[Run runtime 삭제 test](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_runtime_deletion_test.go)와
[client test](../internal/modules/analysis/deletion/internal/adapter/compute/client_test.go)다.

| ID | 조건 | 결과 |
|---|---|---|
| AIW-A05 | 삭제 접수와 준비의 두 commit 순서 모두 binding이 남지 않는다 | 통과. U1에서 남던 bind 선행 순서는 Worker가 binding·파일을 지운다(세 삭제 × 네 순서) |
| AIW-A23 | send fence 없는 Run(형제 Run 포함)이 세 삭제를 `COMPLETED`까지 막지 않고 binding 행·Revision 파일을 지운다. Compute를 부르지 않는다 | 통과. 남는 범위의 행·파일은 그대로다 |
| AIW-A24 | 삭제와 준비·발급의 경합, 같은 Revision의 형제·Session·Book·Account 삭제 | 통과. 쓰는 중인 준비는 삭제를 기다리게 한다(Session만 실행). 발급한 grant는 Run과 함께 지워진다. 발급 SQL과 삭제의 잠금 순서는 [U2 기록](ANALYSIS_INPUT_GRANT_VERIFICATION.md)의 확인이다 |
| AIW-A30 | 보낸 Run(`SUBMITTED`·`CREATE_UNKNOWN`·`CREATE_HELD`)은 `ABSENT` 전에는 행·파일·`COMPUTE_RUNTIME` checkpoint가 그대로다. `PENDING` 반복과 tick마다 새 Worker(재시작) 뒤 완료한다. 요청 body·경로·credential이 계약과 같다 | 통과. `CREATE_HELD`는 SQL로 만들었다 |
| AIW-A31 | `409`는 보류(예산 미사용, 다른 Run은 진행), 응답 유실·`503`·timeout·다른 요청의 영수증은 완료가 아니고, 다섯 번째 실패는 `FAILED`이며 행·파일이 남는다. Account는 같은 응답 뒤 Compute가 답하면 완료한다 | 통과 |
| AIW-A32 | 삭제 접수와 create 전송의 순서: 의도 전 접수, 삭제 뒤 Compute에 도착한 create(`409 RUN_DELETED`), 삭제 뒤 응답한 create(`202`), 접수와 Worker 사이의 응답 | 통과. 어느 경우도 job·행·파일이 다시 생기지 않는다 |
| AIW-A33 | `ABSENT` 기록의 commit이 전달되지 않았거나 응답이 유실돼도 다음 tick이 수렴한다 | 통과. 전달되지 않으면 다시 묻고, 유실이면 다시 묻지 않는다 |

### 검사

Go 1.27 windows/amd64에서 2026-12-24에 실행했다.

| 검사 | 결과 |
|---|---|
| `go build ./...`, `go vet ./...`, `gofmt`(바꾼 파일, LF 정규화), 문서 링크(`--changed`) | 통과 |
| `go test -count=1 -p 1 ./...`(격리 DB 필수) 첫 전체 실행 | **실패.** `bookdeletion` 대량 실패는 test fixture가 `analysis/0001` 없이 `0010`을 적용한 것으로, fixture의 설치 순서를 고쳤다. 그 밖에 `bootstrap`·`rawdelete`·`bookcreate`·`booklist`·`importcreate`에서 일부 실패 |
| 실패한 package·test 재실행 | 각 test가 한 번 이상 통과했다. `bookdeletion` package 전체 재실행에서도 7개 top-level test가 실패했고 하나씩 다시 실행해 통과했다. `TestAccountDeletionWorkerMainCompletesAndResumes`는 현재 코드에서 세 번 실패한 뒤 통과했고, 변경 전 `0bb7b64`에서도 두 번 모두 실패했다 |
| `-race` | 미실행(로컬 Windows) |

로컬 실패 문구는 loopback `listen`·`dial`의 `os_error 10014`류, DB 접속·identity 확인, fixture 준비 실패, Worker Main의 시작·진행 대기 초과다.
각 실패의 원인을 모두 확인하지는 않았다. `bootstrap`은 package 전체가 한 번에 통과한 실행이 없다(listener 오류가 실행마다 다른 test에서 났다).
로컬의 package 시간은 CI의 5분 제한을 넘었다(`bookdeletion`·`importcreate`). 직전 PR의 CI는 각각 132초·157초였고, 이 변경의 시간은 PR CI로 확인한다.

## 하지 않은 것

- 실제 Compute와의 E2E(삭제·늦은 create·worker 종료 확인), Core→Go→Compute 경로, integration 삭제 E2E. 미실행.
- Worker Main(`bootstrap` loop)에서 보낸 Run이 있는 삭제. Main test는 입력 root와 파일 삭제까지 확인한다. client·Use Case·Store는 위 test가
  production 조립 함수로 확인한다.
- 분석 `PRIMARY_DATA` Tx의 commit 결과 유실 주입, 보류가 24시간 실행 기한을 넘기는 경로.
- 운영 DB migration, `-race`(로컬 Windows).

## 남은 일

- **결과 발행 단위가 생기면 결과 삭제가 추가로 필요하다.** 결과 객체·결과 행·최신 분석 pointer의 purge와 부재 확인을 더하고, 지금 보류하는
  `COMPLETED` Run을 그때 연다. 결과를 쓰기 전에 이 조건을 먼저 넣지 않으면 그 Run이 있는 삭제는 끝나지 않는다.
- poll·grant 갱신 단위는 삭제 뒤의 `409 RUN_DELETED`를 실패가 아닌 중단으로 읽어야 한다(create는 [U3](ANALYSIS_SUBMISSION_VERIFICATION.md)가 그렇게 한다).
- U5: 분석 Worker·Main 연결, 실제 Compute 확인. 이후 [U5](ANALYSIS_WORKER_VERIFICATION.md)에서 했다.
- 삭제와 무관한 보존(P365D)·회원 탈퇴의 Run 정리, 폐기 key 보존 기한.

## 결정이 필요한 것

- **`DELETION_IDENTITY_CONFLICT`의 운영 처리.** 계약은 재시도로 풀리지 않는다고만 한다. 지금은 1분마다 다시 묻는 보류이며 Book·Session 요청은
  24시간 실행 기한이 지나면 기존 기한 실패 경로를 타고, Account는 계속 기다린다. 알림·수동 해소 절차·기한은 정하지 않았다.
- `CREATE_HELD` 운영 절차(D9 G3)는 그대로 남는다. 삭제는 그 Run을 Run ID로 지울 수 있다.
