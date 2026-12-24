# 분석 claim·lease·create 제출(U3) 격리 구현 검증

[D9의 구현 후속 단위](../docs/design/analysis-worker/preparation-deadline-and-leases.md#구현-후속-단위) 중 U3다(2026-12-24).
접수한 Run을 선점해 [U1](ANALYSIS_INPUT_STORE_VERIFICATION.md)의 파일 준비를 거치고, send fence를 commit한 뒤
[U2](ANALYSIS_INPUT_GRANT_VERIFICATION.md)의 grant로 Compute Analytics job을 만들어 Run을 `RUNNING`으로 옮긴다.

**tick을 돌리는 Worker는 없다.** Worker 모드·Main·설정 연결은 U5이고 `bootstrap.NewAnalysisSubmission`의 호출자는 test뿐이다.
`migrations/analysis/0009`는 테스트 schema에만 적용했고 기존 DB에는 적용·baseline·repair하지 않았다.
**U4(삭제 연동), `CREATE_HELD` 운영 절차, poll·결과 단위 전에는 활성화하지 않는다.**
(2026-12-24: U4는 [격리 구현](ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)했다. 나머지 조건은 그대로다.)

## 구현

| 위치 | 내용 |
|---|---|
| [`contract/submission`](../internal/modules/analysis/contract/submission/submission.go) | 단계 한 번(`Tick`)과 오류 |
| [`analysis/submission`](../internal/modules/analysis/submission/submission.go) | `Prepare`·`Submit` 두 tick의 조립(ADR-0008의 새 기능 package). `analysis/preparation`은 contract 함수로만 받는다 |
| [준비 단계](../internal/modules/analysis/submission/internal/application/prepare.go)·[제출 단계](../internal/modules/analysis/submission/internal/application/submit.go) | 선점, 의도·fence, 전송, 응답 해석 |
| [Tx와 claim 대조](../internal/modules/analysis/submission/internal/application/service.go)·[예산](../internal/modules/analysis/submission/internal/application/budget.go) | Account·Book·Session → Run → Dispatch 잠금, epoch·nonce·row version·lease CAS |
| [PostgreSQL](../internal/modules/analysis/submission/internal/adapter/postgres/store.go)·[`0009`](../migrations/analysis/0009_dispatch_submission.sql) | phase별 선점 SQL 셋, Dispatch의 lease·카운터·의도·job column, binding의 `claim_epoch` |
| [Compute client](../internal/modules/analysis/submission/internal/adapter/compute/client.go) | `POST /trading-review/analytics-jobs`, HTTPS만, redirect·압축 없음, 응답 64 KiB |
| [`bootstrap`](../internal/bootstrap/analysis_submission.go) | 준비·grant·제출 조립. Main은 부르지 않는다 |

U1·U2에서 바꾼 것:

- `Prepare`는 Run ID 대신 claim(Run·epoch·nonce)을 받고, 그 claim이 현재일 때만 binding을 쓴다.
- `Restore`를 더했다. binding이 있는 `PENDING`·`RUNNING` Run의 파일만 다시 만들며 기한을 보지 않고 새 binding을 만들지 않는다.
- grant 발급·교환은 send fence가 있는 Dispatch(`CREATE_UNKNOWN`·`CREATE_HELD`·`SUBMITTED`)와 **그 Dispatch의
  `attemptToken`**을 요구한다. U2가 [남긴 두 조건](ANALYSIS_INPUT_GRANT_VERIFICATION.md#u3에-남긴-조건)이다.
- 조회의 공개 실패 code에 `ANALYTICS_INPUT_TOO_LARGE`를 더했다.
  [ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)가 채택했고
  Go 목록과의 차이는 이 하나였다.

## 규칙

- Dispatch 상태는 `PENDING`(D9의 `PREPARE_INPUT`. 접수·삭제 정리가 쓰는 이름을 그대로 둔다)·`SUBMIT_READY`·`CREATE_UNKNOWN`·
  `CREATE_HELD`·`SUBMITTED`·`OBSOLETE`·`TERMINAL_FAILURE`다. 공개 상태가 아니다.
- 선점은 queue만 잠그고 `claim_epoch`·nonce·lease를 쓴다. 이후의 쓰기는 parent-first Tx에서 phase·epoch·nonce·row version과
  **만료하지 않은 lease**를 모두 대조한다. 어긋나면 아무것도 쓰지 않는다. `CREATE_UNKNOWN`을 `SUBMIT_READY`보다 먼저 잡는다.
- 의도 commit이 Compute key(`trading-analysis-run-<RunID>`), 첫 `attemptToken`, version 셋, `maxPayloadBytes`,
  send fence를 고정하고 Dispatch를 `CREATE_UNKNOWN`, Run의 `progress_stage`를 `DISPATCHING`으로 둔다. lease는 유지한다.
  따라서 전송 중 종료한 claim은 "보냈을 수 있다"로 이어받는다.
- 재전송은 같은 key·token·stable body이고 grant만 새로 발급한다.
- 확정된 no-job 응답은 **그보다 앞선 결과 불명 전송이 없을 때만** 부재의 증거다. 그때만 fence를 해제하거나 `422` 등으로
  `FAILED`를 쓴다.
- `OBSOLETE`는 Run을 실패시키지 않는다. job이 있거나 있을 수 있으면 fence(와 job ID)를 남긴다. **U4는 fence가 있는
  `OBSOLETE`를 job이 있을 수 있는 Run으로 다뤄야 한다.**
- 예산은 `ANALYSIS_PREPARATION_V1`로 기록한다. backoff `min(5s·2^n, 5m)`(UNKNOWN은 상한 2분)+jitter 250ms 이하,
  UNKNOWN 재전송 8회, `Retry-After` 상한 5분, 다음 due는 기한을 넘지 않는다.
- 설정 기본값은 `REQUEST_TIMEOUT` 20초, 준비 lease 15분, 제출 lease 1분, `maxPayloadBytes` 100 MiB다. lease가
  `REQUEST_TIMEOUT`의 3배보다 짧으면 시작을 거절한다. 작업 기한은 lease의 90%다.

**수치는 모두 측정 전 기본값이며 확정 값이 아니다.**

## 설계에 없거나 다르게 한 것

| 항목 | 구현 | 이유 |
|---|---|---|
| `409 INPUT_REFERENCE_EXPIRED` | 저장하지 않은 거절로 본다(fence 해제 뒤 새 grant로 재시도) | D9 응답 표에 행이 없다. 확인한 Compute main `f7f6332`는 이 거절을 생성 Tx의 insert 전에 낸다 |
| `Retry-After`가 없는 `503 TRADING_REVIEW_CAPACITY_EXCEEDED` | 결과 불명 | 계약은 capacity 거절에 `Retry-After`를 함께 낸다. 없으면 Compute의 거절이라고 보지 않는다 |
| `404`·`405` | `401`·`403`과 같은 구성 문제 | D9의 "route 부재" |
| 결과 불명 뒤의 `401`·`403`·전송 전 실패 | UNKNOWN 예산에서 빼고 backoff | 앞선 전송을 묻지 못한 시도다. 구성 장애만으로 `CREATE_HELD`가 되지 않는다 |
| `200`이 terminal job을 알림 | `SUBMITTED`·Run `RUNNING`, poll을 바로 due | terminal의 공개 상태·실패 code 반영은 결과·poll 단위의 규칙이다. D9-2의 "ADR-102 표대로 반영"은 그 단위가 마친다 |
| `coreLogicalJobId` | Run ID | 접수에 별도 값이 없고 Run 하나가 논리 job 하나다 |
| 재전송에서 파일을 다시 만들 수 없음 | 결과 불명을 유지하고 예산 소진 뒤 `CREATE_HELD` | 앞선 전송의 job이 있을 수 있어 실패로 쓰지 않는다 |

## 입력 파일 유실과 재시도 attempt

발급이 `ErrInputMissing`이면 제출 단계는 `Restore` 뒤 한 번 더 발급한다. 첫 전송에서 같은 byte를 만들 수 없으면
`INPUT_CONTENT_*`로 `FAILED`다.

**남은 질문(poll·grant 갱신 단위):** 재시도 attempt의 grant 갱신에서 파일이 없으면 같은 `Restore`를 부를 수 있다. 다만
`RUNNING` Run의 파일을 다시 만들 수 없을 때 Run을 어떤 code로 언제 닫는지, 진행 중인 job을 어떻게 끝내는지는 갱신 호출을 가진
단위가 job 상태와 함께 정해야 한다. 이 단위에는 그 호출이 없다.

후속(2026-12-25): [U7](ANALYSIS_RENEWAL_VERIFICATION.md)이 D13-5의 표대로 같은 `Restore`를 부르고, 만들 수 없으면 그 code로 Run을 닫고 job 취소를 예약한다.

## 결과

실행 환경: Windows 11, Go 1.27.4, 이 작업용으로 새로 만든 PostgreSQL 17 cluster의 loopback `refinvest_integration`, test용
TLS Compute(계약대로 key마다 job 하나를 두는 test double). `-race`와 Linux는 로컬에서 실행하지 않았다(PR의 CI가 실행한다).
수용 기준은 [D9의 초안](../docs/design/analysis-worker/preparation-deadline-and-leases.md#수용-기준-초안)이며 증거는
[통합 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_submission_test.go)다.

| ID | 판정 | 증거와 범위 |
|---|---|---|
| AIW-A14 | 통과 | 두 instance(별도 pool·Runner). 한쪽이 binding insert나 create 전송에서 멈춘 동안 다른 쪽의 두 tick은 잡는 것이 없다. 네 Run을 동시에 소진해도 Run마다 선점 2회·create 1회. 선점 SQL은 phase별로 셋이다 |
| AIW-A15 | 통과 | 전송 중 lease를 만료시키면 다른 instance가 epoch만 올려 같은 key·token으로 확인하고, 늦게 온 `202`는 아무것도 쓰지 못한다. 재선점이 없어도 만료한 lease의 결과는 저장되지 않는다. 다른 claim의 준비는 binding을 만들지 않는다 |
| AIW-A16 | 통과 | 첫 전송의 응답 행마다 저장 상태를 확인했다: `200`(`RUNNING`·`FAILED`·`CANCELLED`·뒤 attempt), 어긋난 `202`·`200`, capacity(`Retry-After` 유무·상한), `503`, `422` code 다섯과 그 밖, `409` 넷, `400`, `401`·`403`·route 부재, timeout, 연결 단절, 해석 불가, redirect, `429`, `500`. 결과 불명 뒤의 거절은 따로 확인했다 |
| AIW-A17 | 통과 | job을 저장한 뒤 연결을 끊으면 재전송은 같은 key·token이고 `accessUri`·`expiresAt`을 뺀 body가 같다. 두 전송의 grant가 모두 동작하고 job은 하나다 |
| AIW-A18 | 통과 | 첫 전송과 재전송 8회가 `500`이면 `CREATE_HELD`, Run `PENDING`, 실패 code 없음. 간격은 5·10·20·40·80·120·120·120초(+jitter)다. 여덟 번째 의도 뒤 종료한 claim도 보내지 않고 보류한다 |
| AIW-A19 | 통과 | fence 없는 `PENDING`·`SUBMIT_READY`·기한 뒤의 no-job 응답은 `TEMPORARY_DEPENDENCY_FAILURE`(`retryable`). fence가 있으면 기한 뒤에도 재전송해 `RUNNING`이 된다. 준비의 일시 실패는 기한까지 `PREPARE_INPUT`에 남고 다음 due는 기한을 넘지 않는다 |
| AIW-A20 | 통과 | 전송마다 새 instance를 써도 UNKNOWN 카운터가 이어지고 기한은 바뀌지 않는다. Book 행 잠금으로 의도 Tx를 기한 뒤까지 붙잡으면 보내지 않고 실패한다. process 강제 종료는 이 단위에서 주입하지 않았다 |
| AIW-A21 | 통과 | 전송 중 Session·Book·Account 삭제의 실제 접수가 commit되면 Dispatch `OBSOLETE`, job ID 보존, Run `PENDING`. 닫힌 Book의 다른 단계는 보내지 않고 `OBSOLETE`, 닫힌 뒤의 `422`는 실패로 쓰지 않는다 |
| AIW-A22 | 통과 | builder의 `ErrUnsupported`·근거 참조·`ErrIntegrity`, 한도 초과, 저장한 값과 다른 byte(`INPUT_CONTENT_LENGTH_MISMATCH`), `422`가 재시도 없이 Run `FAILED`·`TERMINAL`과 Dispatch `TERMINAL_FAILURE`를 남긴다. 잃은 파일은 같은 byte로 복구해 보낸다 |

[D9](../docs/design/analysis-worker/preparation-deadline-and-leases.md#수용-기준-초안)의 AIW-A10에 남았던 attempt token은
[grant 테스트](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_input_grant_test.go)에서 다른 attempt,
fence 없음, `OBSOLETE` Dispatch가 404이고 되돌리면 같은 grant가 성공하는 것으로 확인했다.

추가 확인:

- 준비·의도·결과의 세 commit 각각에서 `COMMIT`을 보내지 못한 경우와 응답을 잃은 경우(6건). 의도 commit까지는 아무것도
  보내지 않았고, 모두 다음 선점이 job 하나와 `RUNNING`으로 끝냈다.
- Compute main `f7f6332`의 create 검증(요청 schema, `validate_create_identity`, version 지원)이 Go가 보낸 body를 받았다.
  **로컬 opt-in이며 CI에서는 실행하지 않는다.** Compute의 route·저장·capacity는 실행하지 않았다.
- 잘못된 조립 설정(짧은 lease, HTTPS가 아닌 origin, 빠진 부품)은 거절한다.

## 저장소 검사

| 검사 | 결과 |
|---|---|
| `gofmt`(변경 파일, LF 기준), `go build ./...`, `go vet ./...`, 문서 링크 | 통과 |
| `internal/architecture` | 통과. 새 기능 package의 금지·허용 사례를 더했다 |
| CI(Linux, `go test -race -count=1 -timeout=5m ./...`, PostgreSQL 필수) | `2465f50`에서 통과. 가장 느린 `importcreate`는 175.6초다 |
| 로컬 `go test -p 1 ./...`(PostgreSQL 필수) | 한 번에 전부 통과하지 않았다. `bootstrap`·`httpserver`·`accountlist`·`importcreate`·`bookdeletion`에서 19개가 실패했고 새 제출 test는 그 목록에 없다. 실패한 것만 다시 실행해 4회 안에 모두 통과했다 |

로컬 실패는 [U1 기록](ANALYSIS_INPUT_STORE_VERIFICATION.md#저장소-검사)의 간헐적 Windows socket 오류(WSAEFAULT 10014)와 그 파생
형태였다.

## 재현

```powershell
$env:TRADING_REVIEW_TEST_DATABASE_URL = "<loopback refinvest_integration>"
```

Compute의 create 검증까지 확인하려면 Compute checkout의 `src`를 지정하고, 그 의존성이 설치된 `python`을 `PATH` 앞에 둔다.

```powershell
$env:TRADING_REVIEW_TEST_COMPUTE_SRC = "<compute-api/refinvest/src>"
```

```powershell
go test -count=1 -run "AnalysisSubmission" ./internal/modules/tradingrecord/tests/integration/importcreate/
```

## 남은 것과 한계

- 실제 Compute job API·Worker, 운영의 credential·TLS 신뢰, 큰 입력의 시간·lease, 다수 Run의 부하는 확인하지 않았다.
- U4: binding·grant·파일 정리, fence가 있는 `OBSOLETE`·`CREATE_HELD`·`SUBMITTED` Run의 삭제(Compute의 Run ID 삭제 operation).
- U5: Worker 모드, 준비·제출 pool 크기(D9 G5), 실제 Compute 확인, 큰 Revision의 시간 측정, lease·한도 확정(G4). 이후 [U5](ANALYSIS_WORKER_VERIFICATION.md)에서 확정(G4)을 뺀 항목을 했다.
- poll·결과: terminal 반영, grant 갱신·재시도, `maxPayloadBytes`를 결과 수신이 따르는 것(G2).
- `CREATE_HELD`를 푸는 운영 절차와 도구가 없다(G3).
- `ErrNeedsOperator`를 경보로 연결하는 것은 Worker 조립의 일이다.
