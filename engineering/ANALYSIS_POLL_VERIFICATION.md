# 분석 poll·terminal 반영(U6) 격리 구현 검증

[D13의 구현 후속 단위](../docs/design/analysis-worker/poll-grant-and-retry.md#구현-후속-단위) 중 U6이다(2026-12-25).
[U3](ANALYSIS_SUBMISSION_VERIFICATION.md)가 `SUBMITTED`로 둔 job의 상태를 조회해 Run을 실패로 닫거나, 완료한 job을
`RESULT_READY`로 넘기거나, 판정할 수 없는 job을 `POLL_HELD`로 둔다.

**tick을 돌리는 Worker는 없다.** `bootstrap.NewAnalysisTracking`의 호출자는 test뿐이고 Worker 모드·Main·설정 연결은 U12다(후속: [U12](ANALYSIS_PIPELINE_VERIFICATION.md)가 연결했다).
`migrations/analysis/0011`은 테스트 schema에만 적용했고 기존 DB에는 적용·baseline·repair하지 않았다.
**U7(grant 갱신·재시도·취소)과 결과 단위 전에는 활성화하지 않는다.**

**`0011`은 U3·U5에도 필요하다.** 제출이 `grant_expires_at`을 저장하므로, 이 변경을 포함한 `analysis` Worker 모드는
`0011`을 적용하지 않은 DB에서 create 결과를 저장하지 못한다.

## 구현

| 위치 | 내용 |
|---|---|
| [`contract/tracking`](../internal/modules/analysis/contract/tracking/tracking.go) | tick 한 번(`Tick`), `POLL_HELD` 수(`CountHeld`), 오류 |
| [`analysis/tracking`](../internal/modules/analysis/tracking/tracking.go) | 조립([ADR-0008](../docs/adr/0008-feature-packages-within-a-module.md)의 새 기능 package. D13의 G6) |
| [판정 규칙](../internal/modules/analysis/tracking/internal/domain/status.go) | D13-3 대조(현재·늦음·불일치)와 D13-7의 실패 mapping |
| [poll](../internal/modules/analysis/tracking/internal/application/poll.go)·[Tx와 claim 대조](../internal/modules/analysis/tracking/internal/application/service.go) | claim → 잠금 아래 확인 → Tx 밖 조회 → 잠금 아래 반영 |
| [PostgreSQL](../internal/modules/analysis/tracking/internal/adapter/postgres/store.go)·[`0011`](../migrations/analysis/0011_run_polling.sql) | `SUBMITTED` 선점, D13-8 column, `RESULT_READY`·`POLL_HELD`·`PUBLISHED` phase, due index |
| [status client](../internal/modules/analysis/tracking/internal/adapter/compute/status.go) | `GET /trading-review/analytics-jobs/{jobId}`, HTTPS만, redirect·압축 없음, 응답 64 KiB |
| [`bootstrap`](../internal/bootstrap/analysis_tracking.go) | 조립. Main은 부르지 않는다 |

함께 바꾼 것:

- 제출은 create에 쓴 grant pair의 만료를 `grant_expires_at`에 남긴다(여러 번 보냈으면 가장 늦은 값). U7의 교체가 쓴다.
- 공개 실패 code 목록을 `analysis/ownerhttp`에서 `analysis/internal/domain`으로 옮겼다. 조회 응답과 poll이 같은 목록을 쓴다.
- create와 status가 함께 쓰는 protocol 상수를 `analysis/internal/domain`으로 옮겼다.
- `domain.Run`에 `PERSISTING_RESULT`로 옮기는 전이를 더했다. 상태는 `RUNNING`이다.

## 규칙

- 선점은 `SUBMITTED` 한 건의 queue row만 잠근다. 이후의 쓰기는 Account·Book·Session → Run → Dispatch 잠금 아래에서
  phase·epoch·nonce·row version과 **만료하지 않은 lease**를 모두 대조한다. 어긋나면 아무것도 쓰지 않는다.
- 기본값은 `REQUEST_TIMEOUT` 20초, poll lease 1분, poll 간격 5초, 조회 실패 backoff `min(5s·2^n, 5m)`+jitter 250ms 이하다.
  lease가 `REQUEST_TIMEOUT`의 3배보다 짧으면 시작을 거절한다. **모두 측정 전 기본값이다.**
- 대조 순서는 고정값 → 늦은 응답 → `attemptToken`이다. 앞선 attempt의 응답은 옛 token을 가질 수 있다.
- 늦은 응답은 claim을 풀고 다음 poll을 예약할 뿐 관측·시각·카운터를 저장하지 않는다.
- Go가 불일치로 닫았고 job이 terminal이 아니면 `cancel_next_at`만 둔다. **취소 요청은 보내지 않는다**(U7).

## 설계에 없거나 다르게 한 것

| 항목 | 구현 | 이유 |
|---|---|---|
| Revision pin 불일치·무결성 오류, job·token·binding이 없는 row | `POLL_HELD`(`STORED_STATE_MISMATCH`) | D13에 행이 없다. job이 있는 Run은 Go가 뒤에 발견한 이상으로 실패시키지 않는다(U3과 같다) |
| `JOB_NOT_FOUND`가 아닌 `404`, `405` | route 부재로 보고 backoff와 `ErrAccessRefused` | D13-6은 job 없음과 route 부재를 구분하되 구분 방법을 정하지 않았다 |
| `404`·`409` 보류의 경보 | `ErrPollHeld`와 `CountHeld` | `CREATE_HELD`와 같은 방식이다 |
| `compute_attempt_token`이 없을 때 | create의 `attempt_token`을 확인된 token으로 본다 | 첫 status 전에는 create 응답이 확인한 값뿐이다 |
| `retryCutoffAt` | create 응답에 없으면(`202`) 첫 status의 값을 저장하고 이후 대조한다 | `202`에는 이 field가 없다 |
| `targetVersionSet` | 내용의 hash로 대조한다 | Compute는 보낸 byte를 보존하지 않는다 |
| `grant_expires_at`이 없는 row의 대체값 | 구현하지 않았다. 읽는 U7이 정한다 | U6에는 소비자가 없다 |

## U7 전의 한계

후속(2026-12-25): 아래 앞의 두 항목과 `grant_expires_at` 대체값은 [U7](ANALYSIS_RENEWAL_VERIFICATION.md)이 구현했다. 그 기록은 실제 Compute가 없는
route에도 `JOB_NOT_FOUND`를 준다는 것도 남겼다.

- 마지막 grant가 만료한 `PENDING` job과 `retryAvailable=true`인 job은 **기다리기만 한다.** Compute의 24시간 cutoff가
  `RETRY_EXHAUSTED`로 끝낸 뒤에야 Run이 `FAILED`가 된다.
- 예약한 취소는 보내지 않는다.
- `POLL_HELD`를 끝내는 절차는 없다. Context 질문 [C7](../docs/design/analysis-worker/poll-grant-and-retry.md#context에서-먼저-정할-것)이 남는다.

## 수용 기준

격리 PostgreSQL과 test용 TLS Compute의 [`analysis_tracking_test.go`](../internal/modules/tradingrecord/tests/integration/importcreate/analysis_tracking_test.go)다.

| ID | 결과 | test |
|---|---|---|
| APG-A01 | 통과 | `TestAnalysisTrackingPollsEachJobOnce` |
| APG-A02 | 통과 | `TestAnalysisTrackingFailsAMismatchedAnswer`, `TestAnalysisTrackingDropsALateAnswer` |
| APG-A03 | 통과 | `TestAnalysisTrackingHandsOverACompletedJob`, `TestAnalysisTrackingSurvivesALostCommit` |
| APG-A04 | 통과 | `TestAnalysisTrackingClosesAnEndedJob`, `TestAnalysisTrackingSurvivesALostCommit` |
| APG-A05 | 통과 | `TestAnalysisTrackingHoldsAJobItCannotJudge`, `TestAnalysisTrackingBacksOffWithoutAnAnswer` |
| APG-A06 | 통과 | `TestAnalysisTrackingStopsAtADeletion`(Session·Book·Account, 삭제와 반영의 두 순서) |

A05의 "재기동"은 같은 DB를 쓰는 다른 instance로 확인했고 process를 다시 띄우지 않았다.

## 실행

2026-12-25, Windows 11, Go 1.27.4, 이 검증만을 위해 만든 PostgreSQL 17 cluster(`::1`, `refinvest_integration`)다.

**이 PC는 socket `bind`가 간헐적으로 실패한다**(WinError 10014. 측정 시 `127.0.0.1` listen의 대부분, `[::1]` 접속의 약 10%).
PostgreSQL을 쓰는 실행은 저장소 밖의 `go build -overlay`로 Go 표준 라이브러리의 socket 생성만 다시 시도하게 한 test binary다.
저장소와 Go 설치본은 바꾸지 않았다. overlay 없는 결과는 이 기록의 통과에 넣지 않았다.

| 검사 | 결과 |
|---|---|
| `gofmt`(바꾼 파일, LF 기준), `go build ./cmd/...`, `go vet ./...` | 통과 |
| `go test ./internal/architecture` | 통과 |
| `go test -run AnalysisTracking`(`importcreate`) | 통과. 하위 test를 포함해 51개, skip 0 |
| `go test ./...` | 첫 실행에서 `bootstrap`·`httpserver`·`bookdeletion`·`importcreate`가 socket 오류와 10분 제한으로 실패. 나머지 package는 통과 |
| 위 4개 package 재실행(재시도 보강, `-p 1 -timeout=40m`) | 3개 통과. `importcreate`는 `TestAnalysisWorkerMainTakesARunToRunning` 하나 실패 |
| `TestAnalysisWorkerMain*` 3회 반복 | 통과 |
| `python -B scripts/check-doc-links.py --changed` | `broken=0` |

실패한 `TestAnalysisWorkerMainTakesARunToRunning`은 로그에 임시 폴더 이름(`005`)이 없어야 한다는 검사가 로그 시각
`04:43:35.8460059`에 걸린 것이다. 이 변경 전부터 있는 검사이며 고치지 않았다.

## 확인하지 않은 것

- **실제 Compute의 status 응답.** 계약(Context `openapi/compute-api.yaml`)과 로컬 Compute source를 읽었고 실행하지 않았다.
- Linux와 `-race`(CI), integration 서비스 E2E.
- poll 주기가 Compute에 주는 부하(D13의 G7)와 기본값의 실측.
