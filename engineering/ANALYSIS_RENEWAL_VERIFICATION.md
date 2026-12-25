# 분석 grant 갱신·재시도·취소(U7) 격리 구현 검증

[D13의 구현 후속 단위](../docs/design/analysis-worker/poll-grant-and-retry.md#구현-후속-단위) 중 U7이다(2026-12-25).
[U6](ANALYSIS_POLL_VERIFICATION.md)의 poll이 기다리기만 하던 job에 grant를 다시 보내거나 다음 attempt를 시작하고, U6이 예약한 취소를
보낸다.

**tick을 돌리는 Worker는 없다.** `bootstrap.NewAnalysisTracking`의 호출자는 test뿐이고 Worker 모드·Main·설정 연결은 U12다(후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md)가 연결했다).
`migrations/analysis/0013`은 테스트 schema에만 적용했고 기존 DB에는 적용·baseline·repair하지 않았다.
**결과 단위(U8~U12) 전에는 활성화하지 않는다.**

## 구현

| 위치 | 내용 |
|---|---|
| [`contract/tracking`](../internal/modules/analysis/contract/tracking/tracking.go) | `Tick`은 due 한 건을 한 걸음 진행한다(poll 또는 취소) |
| [`analysis/tracking`](../internal/modules/analysis/tracking/tracking.go) | `Poll`·`Cancel`. 준비의 `Issue`·`Restore`를 contract로 받는다 |
| [mode 선택](../internal/modules/analysis/tracking/internal/domain/status.go) | D13-4의 `REPLACE_QUEUED_GRANTS`·`START_RETRY_ATTEMPT` |
| [갱신 흐름](../internal/modules/analysis/tracking/internal/application/grant.go) | 의도 commit → 발급(필요하면 복원) → 만료 저장 → 전송 → 반영 |
| [취소](../internal/modules/analysis/tracking/internal/application/cancel.go) | D13-7의 별도 tick |
| [갱신 client](../internal/modules/analysis/tracking/internal/adapter/compute/update.go)·[취소 client](../internal/modules/analysis/tracking/internal/adapter/compute/cancel.go) | `POST .../input-grants`, `POST .../cancellation`. status client와 같은 transport |
| [PostgreSQL](../internal/modules/analysis/tracking/internal/adapter/postgres/store.go)·[`0013`](../migrations/analysis/0013_run_cancellation_due.sql) | 취소 claim·완료, 취소 due index. `0012`는 병행하는 U8에 남겼다 |
| [`bootstrap`](../internal/bootstrap/analysis_tracking.go) | 준비와 grant 조립을 받아 연결한다. Main은 부르지 않는다 |

함께 바꾼 것: grant 수명 `4m30s`를 `contract/inputgrant.Lifetime`으로 옮겨 발급과 만료 대체값이 같은 값을 쓴다.

## 규칙

- 갱신은 status를 반영하는 Tx에서 의도(발급할 `attemptToken`과 `update_expected_revision`)를 commit하고 lease를 유지한 채 진행한다.
  발급은 Tx 밖이고, 전송 직전의 Tx가 claim과 삭제 상태를 다시 보고 `grant_expires_at`을 저장한다. Compute가 그 순간부터 새 grant를 쥘 수
  있으므로 만료는 전송 **전에** 늦은 쪽 값으로 남긴다.
- **갱신 key와 body는 저장하지 않고 log에 쓰지 않는다.** 전송마다 새 `Idempotency-Key`를 쓰고 `net/http`가 다시 보내지 못하게 요청을 만든다.
- receipt는 job·mode·token·attempt·`grantRevision`·`PENDING`이 보낸 갱신과 모두 맞을 때만 받는다. 그 밖의 확정 못 한 응답은 의도를
  남기고 다음 status로 판단한다. 중지하는 Worker도 의도를 남긴다.
- 실패한 attempt 뒤에는 1초, 2초를 기다린 다음 `START_RETRY_ATTEMPT`를 보낸다. attempt 예산과 24시간은 Compute가 판정한다.
- 취소의 key는 `trading-analysis-cancel-{runId}` 고정이다. 횟수는 claim 때 세고 8번에서 멈춘다. 간격은 `min(5s·2^(n-1), 5m)`+jitter다.
  같은 `jobId`의 `202`·`200`과 job 없음이면 끝낸다. `401`·`403`·route 부재는 `ErrAccessRefused`를 알리고 횟수에 넣는다. Run은 바꾸지 않는다.
- 취소 요청은 body가 없어, 재사용한 연결이 끊기면 `net/http`가 같은 key로 한 번 더 보낼 수 있다. 한 attempt로 센다.

## 설계에 없거나 다르게 한 것

| 항목 | 구현 | 이유 |
|---|---|---|
| `grant_expires_at`이 없는 row | `create_started_at`+`inputgrant.Lifetime`을 만료로 본다 | D13-8의 대체값. U6이 남긴 것 |
| 재시도 backoff의 시작 표시 | `last_failure_code`=`RETRY_BACKOFF` | 새 column 없이 재기동 뒤에도 이어진다 |
| 적용을 확인하지 못한 갱신이 있는 동안의 `poll_failures` | 초기화하지 않는다 | status 조회만 성공해도 재전송 간격이 5초에 머물지 않게 한다 |
| `409 INPUT_REFERENCE_EXPIRED` | `STALE_GRANT_UPDATE`처럼 다음 status로 다시 판단 | D13-5 표에 없다. 새 grant로 다시 보내면 된다 |
| error code를 읽을 수 없는 `400`·`422`, 그 밖의 `409` code | 확정 못 한 응답 | Compute의 거절이라는 증거가 없어 Run을 실패시키지 않는다 |
| Compute에만 삭제가 있는 `409 RUN_DELETED` | `POLL_HELD`(`COMPUTE_RUN_DELETED`) | D13-5와 같고 진단값만 정했다 |
| 부모가 열려 있는데 `Restore`가 obsolete | 일시 오류처럼 backoff | 제출과 같다 |
| 취소의 claim·완료 | parent 잠금 없는 queue 문장. epoch·nonce·row version·lease를 대조 | 취소는 Run 상태의 조건이 아니다 |
| 취소 due index | `analysis/0013` | `0011`에는 없다 |

## 확인하며 발견한 것

- **실제 Compute는 없는 route에도 `404 JOB_NOT_FOUND`를 준다.** 로컬 Compute source의 `refinvest/api/exception_handlers.py`는
  `/trading-review/` 아래의 모든 `404`를 그 code로 바꾼다. 따라서 U6·U7의 "route 부재"와 "job 없음" 구분은 실제 Compute에 성립하지 않는다.
  base URL이나 route가 잘못된 배포에서는 poll이 `POLL_HELD`가 되고 취소는 "job 없음"으로 끝난다. 이 변경에서 고치지 않았다. **Worker 연결(U12)
  전에 정해야 한다.** Compute source는 읽었고 실행하지 않았다.
  후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md#없는-route와-없는-job)가 구분한다.

## 남은 한계

- 파일 복원은 poll lease 1분 안(호출에 54초)에서 하고 준비와 같은 동시 처리 칸을 쓴다. 그 안에 끝나지 않는 입력은 보내지 못한 채 backoff를
  반복하고 Compute의 cutoff가 Run을 끝낸다. 크기 측정(U12) 전의 기본값이다.
- `POLL_HELD`를 끝내는 절차는 없다. Context 질문 [C7](../docs/design/analysis-worker/poll-grant-and-retry.md#context에서-먼저-정할-것)이 남는다.
- 8번 모두 실패한 취소의 job은 Compute의 cutoff·보존 만료가 정리한다.

## 수용 기준

격리 PostgreSQL과 test용 TLS Compute의 [`analysis_renewal_test.go`](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_renewal_test.go)다.
test Compute의 갱신·취소 동작은 [`analysis_renewal_compute_test.go`](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_renewal_compute_test.go)가
로컬 Compute source를 따라 만든 것이며 실제 Compute가 아니다.

| ID | 결과 | test |
|---|---|---|
| APG-A07 | 통과 | `TestAnalysisTrackingReplacesExpiredGrants`, `...AssumesTheGrantsOfTheCreate`, `...LeavesAClaimedJob` |
| APG-A08 | 통과 | `TestAnalysisTrackingStartsARetry` |
| APG-A09 | 통과 | `TestAnalysisTrackingAppliesAnUpdateOnce`, `...SurvivesALostCommitOfAnUpdate`, `...StoresNoSecretOfAnUpdate` |
| APG-A10 | 통과 | `TestAnalysisTrackingStartsARetry`, `...SendsNothingPastTheCutoff` |
| APG-A11 | 통과 | `TestAnalysisTrackingRestoresInputForARetry`, `...FailsAnInputThatCannotBeRestored`, `...CancelsTheJobOfAClosedRun` |
| APG-A12 | U5~U7에서는 미실행. [U12](ANALYSIS_PIPELINE_VERIFICATION.md)에서 통과 | 실제 Compute의 입력 fetch 실패 → 새 attempt → `COMPLETED` |

표 밖에서 확인한 것: 갱신 응답표, 복원이 일시 실패하는 경우, lease를 잃은 tick, 두 instance의 취소, 8회 상한, 삭제와 갱신의 순서.

## 실행

2026-12-25, Windows 11, Go 1.27.4, 이 검증만을 위해 만든 PostgreSQL 17 cluster(`::1`, `refinvest_integration`)다.

**이 PC는 loopback socket 호출이 간헐적으로 실패한다**(WinError 10014. 측정 시 `127.0.0.1` listen의 대부분, `[::1]` 접속의 약 10%).
PostgreSQL을 쓰는 실행은 저장소 밖의 `go build -overlay`로 Go 표준 라이브러리의 socket 생성만 다시 시도하게 한 test binary다.
저장소와 Go 설치본은 바꾸지 않았다. overlay 없는 PostgreSQL 결과는 이 기록의 통과에 넣지 않았다.

| 검사 | 결과 |
|---|---|
| `gofmt`(바꾼 파일, LF 기준), `go build ./cmd/...`, `go vet ./...` | 통과 |
| `go test ./internal/architecture` | 통과 |
| `go test -run AnalysisTracking -count=2`(`importcreate`, 실제 Compute의 갱신 요청 schema 검사 켬) | 첫 실행은 system Python에 `pydantic`이 없어 schema 검사를 쓰는 test 둘이 실패. Compute의 virtualenv로 그 둘을 다시 실행해 통과 |
| `importcreate`·`bootstrap`·`httpserver`·`bookdeletion`을 뺀 전체 package | 통과 |
| `bootstrap`, `httpserver` | 첫 실행은 listen 오류로 실패. 재시도를 늘려 다시 실행해 통과 |
| `importcreate` 전체 | Main을 띄우는 test 4개가 listen 오류(10014)로 실패, 나머지 통과. 재시도 사이에 간격을 두고 4개를 다시 실행해 통과 |
| `bookdeletion` | Worker Main test가 listen 오류(10014)로 실패, 나머지 통과. 그 test들(`-run WorkerMain`의 실패한 5개)을 하나씩 다시 실행해 통과 |
| `python -B scripts/check-doc-links.py --changed` | `broken=0` |

위 표는 U8이 main에 들어오기 전 `4f823f1` 기준이다. U8 뒤로 rebase한 다음 `go build ./cmd/...`, `go vet ./...`, `internal/architecture`와
`importcreate`의 `-run 'Analysis(Tracking|Submission|Preparation|InputGrant)'`를 같은 overlay로 다시 실행해 통과했다. 그 밖의 package는
rebase 뒤에 다시 실행하지 않았다.

설계가 요구한 갱신 body는 `TRADING_REVIEW_TEST_COMPUTE_SRC`를 주면 로컬 Compute의 `UpdateAnalyticsGrantsTransport`로도 검사한다.
두 mode의 body가 통과했다. HTTP 호출이나 Compute의 job 상태 처리를 실행한 것은 아니다.

## 확인하지 않은 것

- **실제 Compute의 갱신·취소 응답**과 APG-A12.
- Linux와 `-race`(CI), integration 서비스 E2E.
- 복원이 lease 안에 끝나는 입력 크기, 갱신·취소가 Compute에 주는 부하.
