# Normalization status poll·grant 갱신·재시도 격리 구현 검증

[Go Normalization Worker 인수 설계](../docs/design/normalization-worker/go-takeover-plan.md)의 S3다.
[S2](NORMALIZATION_DISPATCH_VERIFICATION.md)가 `SUBMITTED`로 남긴 dispatch의 job 상태를 읽고, 필요하면 grant를
갱신하며, job의 종료를 Run과 Session에 반영한다. **Worker Main 모드와 설정 key는 없으며 실제 Compute를 호출한 적이
없다.**

대조 기준: Context `0054ec2`, Core `fca3440`, Compute `a1c3e52`.

## 구현

| 위치 | 내용 |
|---|---|
| [`normalization/internal/application`](../internal/modules/tradingrecord/normalization/internal/application/poll.go) | 선점 → Tx 밖 status 조회 → 결과 기록 Tx. grant 갱신은 token 저장 Tx → Tx 밖 발급·갱신 → 기록 Tx |
| [`normalization/internal/domain`](../internal/modules/tradingrecord/normalization/internal/domain/outcome.go) | 종료 code 분류. version set 일치 확인은 [`domain/normalizationrun`](../internal/modules/tradingrecord/internal/domain/normalizationrun/version_set.go) |
| [`adapter/postgres`](../internal/modules/tradingrecord/normalization/internal/adapter/postgres/poll.go) | `SUBMITTED` 선점, attempt 전진, job 재시도 lineage, 거절 저장 |
| [`adapter/compute`](../internal/modules/tradingrecord/normalization/internal/adapter/compute/status.go) | job 조회와 `grant-updates` 응답 분류 |
| [`normalization.NewPoller`](../internal/modules/tradingrecord/normalization/poll.go) | tick 하나를 조립하는 공개 API. grant 발급은 [S1](NORMALIZATION_READ_GRANT_VERIFICATION.md) 능력을 받는다 |

PAUSE는 새 생성만 막는다. poll과 grant 갱신은 전환 잠금을 확인하지 않는다.

## 상태 조회 뒤 저장

| 조회 결과 | 저장 |
|---|---|
| `PENDING`·`RUNNING`, grant action 없음 | 다음 poll 예약, 조회 실패 횟수 초기화 |
| `REPLACE_QUEUED_GRANTS` | 같은 token의 grant 두 개를 새로 발급해 갱신 |
| `START_RETRY_ATTEMPT` | 다음 token과 attempt를 먼저 저장하고 갱신. attempt 예산이 없으면 Session 실패 |
| `COMPLETED`, 현재 token | dispatch·Run `RESULT_READY` |
| `COMPLETED`, 다른 token | 결과를 받지 않고 대기. Run 시간 예산이 끝나면 실패 |
| `FAILED`·`CANCELLED`, 원본 거절 code | Run 종료, Session `REJECTED`, raw 보존 기한 24시간으로 재설정 |
| `FAILED`, 재시도 가능 code | 새 dispatch·compute key·token으로 `DISPATCH_PENDING`. 이전 dispatch는 `TERMINAL_FAILURE` |
| 그 밖의 종료·알 수 없는 state | Session `PROCESSING_FAILED` |
| job·Run·input hash·version set·generation·result pin 불일치 | `RESULT_READY` 없이 Session `PROCESSING_FAILED` |
| 응답 유실·해석 불가·404·409·429·5xx | 실패 횟수를 세고 backoff. 예산이 끝나면 `TEMPORARY_DEPENDENCY_FAILURE` |
| 400·401·403·422 | Session `PROCESSING_FAILED` |

- 결과 저장은 Account → Book → Session → Run을 확인한 뒤 만료 전 lease를 가진 claim만 바꾼다. scope가 닫혔으면
  `OBSOLETE`로 둔다.
- grant 발급에서 원본 만료는 `SOURCE_ARTIFACT_EXPIRED`로 실패시키고, 객체 부재와 일시 실패는 poll을 계속해 Compute의
  갱신 기한에 맡긴다.

## Core·설계 검토안과 다른 점

| 항목 | 이 구현 | 이유와 남은 것 |
|---|---|---|
| grant 갱신 재전송 | 보낼 때마다 새 grant와 새 `Idempotency-Key`. 저장한 token과 현재 status로 수렴 | Core와 같다. 검토안 W03과 NWR-A10의 **원 update key/body 보존은 하지 않았다** |
| Run 시간 예산 뒤의 갱신 | `created_at + maxElapsedTime`이 지나면 갱신하지 않고 `TEMPORARY_DEPENDENCY_FAILURE` | [접수 설계](../docs/design/import-validate-admission.md#grant-갱신-기한)의 해석이다. Core는 확인하지 않는다. Context 확인은 남아 있다 |
| 갱신 기한이 지난 job | Go 시계로 지났으면 갱신을 보내지 않고 대기 | Core는 바로 실패시킨다. 기한은 Compute가 판정하고, 그 종료 code는 job 재시도 대상이다 |
| 이전 attempt token으로 끝난 job | 그 job의 종료로 처리 | 갱신이 Compute에 닿지 않은 경우다. `COMPLETED`는 이전 token이면 받지 않는다 |
| 원본 일부가 이미 만료된 거절 | Session을 `REJECTED`로 두고 남은 원본만 기한을 재설정 | Core는 Session을 바꾸지 않는다. 만료된 원본은 되살리지 않는다 |

## 증적

단위 test:
[종료 분류](../internal/modules/tradingrecord/normalization/internal/domain/outcome_test.go),
[version set](../internal/modules/tradingrecord/internal/domain/normalizationrun/version_set_test.go),
[status·갱신 응답](../internal/modules/tradingrecord/normalization/internal/adapter/compute/status_test.go).

[PostgreSQL 통합 test](../internal/modules/tradingrecord/tests/integration/importcreate/normalization_poll_test.go)
(test용 TLS Compute):

- 실행 중 job 대기와 `RESULT_READY`, PAUSE 중 poll.
- 두 갱신 action과 새 attempt grant의 redemption, 응답 유실 뒤 같은 token 재전송.
- 이전 token으로 끝난 job의 새 dispatch 생성과 S2 tick의 재제출, 재시도 예산 소진.
- 원본 거절의 `REJECTED`와 raw 기한, 운영 실패·알 수 없는 code와 state.
- identity·pin 불일치, 다른 token의 결과, 조회 실패 누적과 초기화.
- 갱신 기한·attempt 예산·Run 시간 예산 뒤 갱신 미전송, 객체 부재와 원본 만료, lease·scope를 잃은 claim.

2026-12-18 로컬 Windows(Go 1.27.4, 임시 PostgreSQL 17) 결과:

- gofmt와 `go vet ./...` 통과. 전체 `go test -count=1`은 package 묶음으로 나눠 병렬 실행했다.
- 전체 실행에서 3건이 실패했다: `importcreate`의 Main 실행 test 1건(listen 전 종료, 알려진 Windows 현상),
  `receiptstorage`와 `bookdeletion` 각 1건(DB identity 확인 실패). 각 test를 다시 실행해 통과했다.
- 전체 실행 뒤 Run 시간 예산 확인을 추가했고, normalization 단위 test·poll 통합 test·`go vet`을 다시 실행해 통과했다.
- `-race`는 로컬에서 test binary가 시작하지 못해(`0xc0000139`) **미실행**이다. CI 결과로 확인한다.

## 확인하지 않은 것

- 실제 Compute와의 요청·응답. 응답 field와 갱신 조건은 Compute source를 읽어 대조했다.
- Core scheduler와 같은 DB에서의 동작. Core 정규화 scheduler를 끄기 전에는 켜지 않는다(S6 조건).
- Book·Account 삭제 접수와의 실제 교차. scope 상실은 column 직접 변경으로만 확인했다.
- NWR-A12의 사용자 명시 Retry 경쟁, A13의 큰 retry count·overflow·파손 policy를 poll 경로에서 확인하지 않았다.
  계산 자체는 [재시도 계산 test](../internal/modules/tradingrecord/internal/domain/normalizationrun/retry_test.go)가 다룬다.
- A14의 Session 전이 실패 rollback을 주입해 확인하지 않았다.
- 결과 수신(S4), 발행·ACK(S5), Main 모드·drain(S6).
