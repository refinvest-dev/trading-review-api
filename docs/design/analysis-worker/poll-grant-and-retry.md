# D13 — poll·grant 갱신·재시도

상태: **설계 결정 문서**(2026-12-25). 코드·migration·설정·Main 연결을 바꾸지 않았고 정책을 채택하지 않는다.
job 생성 확인([D9](preparation-deadline-and-leases.md), `SUBMITTED`) 다음부터 Compute job이 terminal이 되기까지(AW04~06)를 다룬다.
결과를 받는 일부터는 [D14](result-publication-and-ack.md), 결과 조회는 [D10](result-reads.md)이다.
[AW04~06 후보](polling-grants-and-retries.md)가 다음과 다르게 말한 곳은 이 문서를 따른다.
수치는 모두 **측정 전 기본값**이다.

2026-12-25에 U6은 [격리 구현](../../../engineering/ANALYSIS_POLL_VERIFICATION.md)했다. 설계와 다르게 한 것은 그 기록에 있다. U7도 [격리 구현](../../../engineering/ANALYSIS_RENEWAL_VERIFICATION.md)했다.
[U12](../../../engineering/ANALYSIS_PIPELINE_VERIFICATION.md)가 Worker에 연결하고 APG-A12를 실제 Compute로 확인했다. 없는 route와 없는 job을 구분하는 방법도 그 기록에 있다.

대조한 source는 Go `e467cf0`, Context `3106d56`(origin/main), Compute `f7f6332`다. 읽었고 실행하지 않았다.

## 정해진 것과 정할 것

| 구분 | 내용 | 출처 |
|---|---|---|
| 정해짐 | 최초 포함 최대 3 attempt, job 생성+24시간, backoff 1s/2s/4s+jitter ≤250ms. 재시도는 Go만 시작하고 `START_RETRY_ATTEMPT`만 attempt를 늘린다 | [Job Protocol](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md)(ADR-069) |
| 정해짐 | 갱신 body의 조건 field, mode별 전제, 같은 key·fingerprint는 최초 receipt, terminal job은 갱신 거절 | 같은 곳 |
| 정해짐 | 재시도·검증·저장 중 Run은 `RUNNING`. 삭제와 무관한 `CANCELLED`는 `FAILED`·`INTERNAL_ERROR`와 운영 조사. `failure.retryable`은 Job Protocol 값 | [ADR-102 실행 상태와 실패](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#실행-상태와-실패) |
| 정해짐 | `deletionGeneration`은 Run의 실행 fence(`0`, 삭제가 막으면 `1`) | [ADR-105 C1](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md#c1--deletiongeneration의-뜻) |
| 정할 것(이 문서) | poll claim·상태 대조, mode 선택, 갱신의 UNKNOWN, 파일 유실, terminal 반영, 저장 column, 단위 | 아래 |
| Context에서 먼저 | job 생성 확인 뒤 Go가 끝낼 수 없는 Run의 종료 | [C7](#context에서-먼저-정할-것) |

## D13-1 Dispatch 상태

U3가 만든 phase에 poll 이후를 더한다. 이름은 후보이고 공개 상태가 아니다.

| phase | 뜻 | 선점 | 다음 |
|---|---|---|---|
| `SUBMITTED`(기존) | job이 있고 terminal을 아직 확인하지 않음 | poll: due, lease 없음/만료 | `SUBMITTED`(계속), `RESULT_READY`, `TERMINAL_FAILURE`, `POLL_HELD`, `OBSOLETE` |
| `RESULT_READY` | Compute `COMPLETED`를 확인함. 결과를 아직 발행하지 않음 | [D14](result-publication-and-ack.md)의 선점만 | `PUBLISHED`, `TERMINAL_FAILURE`, `OBSOLETE` |
| `POLL_HELD` | 자동으로 판정할 수 없어 멈춤(job 없음 등) | 선점 대상 아님 | 운영 절차([C7](#context에서-먼저-정할-것)) |
| `TERMINAL_FAILURE`(기존) | Run을 `FAILED`로 닫음 | 남은 취소 요청만([D13-7](#d13-7-terminal-반영과-취소)) | 없음 |
| `OBSOLETE`(기존) | 삭제·비활성으로 중단. job ID는 남긴다 | 선점 대상 아님 | 삭제 정리가 지움 |

`SUBMITTED`를 그대로 poll 대상으로 쓰므로 grant 발급·redemption의 phase predicate를 바꾸지 않는다. `RESULT_READY` 뒤에는 Compute가
입력을 읽지 않으므로 grant를 더 열지 않는다.

submission의 `underClaim`은 Run이 `PENDING`이 아니면 닫힌 것으로 본다. poll 단계의 Run은 `RUNNING`이므로 그 code를 재사용하지 않고
poll 전용 claim·확인 흐름을 둔다.

## D13-2 poll claim과 주기

순서는 정규화 [`Poller`](../../../internal/modules/tradingrecord/normalization/internal/application/poll.go)의 방식이다. Domain code는 공유하지 않는다.

1. **claim**: queue-only Tx. `SUBMITTED` 한 건을 `next_attempt_at` 순으로 `FOR UPDATE SKIP LOCKED`로 잡고 epoch·nonce·lease를 쓴다. parent를 기다리지 않는다.
2. **확인**(parent-first Tx): Account → Book → Session → Run → Dispatch를 잠그고 Run `RUNNING`, claim, 삭제 상태를 본다. 닫혔으면 `OBSOLETE`.
3. **status 조회**(Tx 밖): `GET /trading-review/analytics-jobs/{jobId}`.
4. **반영**(parent-first Tx): 같은 claim·row version일 때만 [D13-3](#d13-3-status-대조)·[D13-4](#d13-4-상태별-행동)의 결과를 저장한다. 만료한 claim의 응답은 버린다.

| 항목 | 기본값 | 근거 |
|---|---|---|
| `POLL_INTERVAL`(정상 `PENDING`·`RUNNING`의 다음 due) | 5초 | 현재 Worker `INTERVAL`과 같다. 정상 poll은 어떤 예산도 쓰지 않는다 |
| poll lease | 1분 | `REQUEST_TIMEOUT` 20초의 3배. 갱신(heartbeat)하지 않는다(D9-4) |
| 조회 실패 backoff | `min(5s·2^n, 5m)`+jitter | 횟수 상한이 없다. Compute 장애만으로 Run을 실패시키지 않는다 |

Run에는 생성 뒤의 hard deadline이 없다(ADR-071 미채택). Compute가 오래 내려가 있으면 Run은 `RUNNING`으로 남고 운영 경보만 낸다.

## D13-3 status 대조

응답을 쓰기 전에 저장한 값과 모두 비교한다.

| 비교 | 규칙 |
|---|---|
| `jobId`, `coreLogicalJobId`, `coreAnalysisRunId`, `kind` | create에서 보낸 값·binding과 같다 |
| `expectedInputHash`, `inputHashSpecificationVersion`, `analysisConfigHash`, `targetVersionSet` | Run에 고정한 값과 같다 |
| `retryPolicyVersion`, `resultDeliveryPolicy` | Dispatch에 저장한 create 값과 같다 |
| `deletionGeneration` | `0`. 삭제가 아닌데 다른 값이면 불일치 |
| `retryCutoffAt` | binding 때 저장한 값과 같다 |
| `attemptToken` | 마지막으로 확인한 token이거나, 보냈고 적용 여부를 모르는 **다음** token. 그 밖이면 불일치 |
| `attempt`, `grantRevision` | 저장한 관측보다 작으면 늦은 응답이므로 버린다. 크면 [D13-5](#d13-5-grant-갱신)의 갱신이 적용된 것으로 반영 |

불일치는 Go나 Compute의 결함이다. 정규화와 같이 `FAILED`·`INTERNAL_ERROR`(`retryable: false`)로 닫고 incident를 남기며 job 취소를 요청한다.
늦은 응답(작은 revision)은 불일치가 아니다.

## D13-4 상태별 행동

Analytics status에는 정규화의 `grantAction`·`grantRefreshDeadlineAt`이 없다. mode는 Go가 status와 자기 grant 만료로 정한다.

| status | 조건 | 행동 |
|---|---|---|
| `PENDING` | `retryAvailable=false`, `lastAttemptFailure` 없음, 마지막 grant 유효 | 대기. 다음 poll |
| `PENDING` | 위와 같고 마지막으로 발급한 grant pair의 만료+10초가 지남, 또는 보낸 교체가 [적용되지 않음](#갱신의-unknown) | [`REPLACE_QUEUED_GRANTS`](#d13-5-grant-갱신). attempt를 쓰지 않는다 |
| `PENDING` | `retryAvailable=true`이고 `lastAttemptFailure` 있음 | backoff 뒤 [`START_RETRY_ATTEMPT`](#d13-5-grant-갱신) |
| `RUNNING` | — | 대기. `progress_stage`는 `DISPATCHING`을 유지한다 |
| `COMPLETED` | `terminalPayloadId`·`resultHash` 있음 | `RESULT_READY`로 넘긴다. 두 값을 저장하고 Run `progress_stage`를 `PERSISTING_RESULT`로 둔다. 상태는 `RUNNING` |
| `FAILED` | — | [D13-7](#d13-7-terminal-반영과-취소) |
| `CANCELLED` | 삭제 아님 | `FAILED`·`INTERNAL_ERROR`와 운영 조사(ADR-102) |

- Compute `f7f6332`의 `progressStage`는 `QUEUED`·`FETCHING_INPUT`·`RETRY_REQUIRED`·terminal 값뿐이다. Run enum의 계산 단계를 추측해 채우지 않는다.
- Compute는 grant가 만료한 `PENDING` job을 선점하지 않고 그대로 둔다. Go가 바꾸지 않으면 24시간 뒤 `RETRY_EXHAUSTED`가 된다. 만료 판단은
  Go의 DB 시각이고, 시계 차이로 Compute가 먼저 선점했다면 갱신은 `409`로 거절되며 다음 status가 `RUNNING`을 보인다. 해가 없다.
- 여러 번 재전송한 create(D9-3)는 Compute가 첫 pair를 쥐고 있을 수 있다. 마지막 pair의 만료를 기다리면 언제나 더 늦으므로 안전하다.
- Go는 attempt 예산과 24시간을 **스스로 판정하지 않는다.** Compute가 조건을 강제하고 `GET`이 cutoff를 넘긴 `PENDING`을 `RETRY_EXHAUSTED`로
  확정한다. Go는 그 결과를 반영한다.

## D13-5 grant 갱신

두 mode는 같은 흐름이고 token만 다르다.

1. **의도 commit**(parent-first Tx): claim 확인. `START_RETRY_ATTEMPT`면 새 `attemptToken`을 정해 Dispatch에 저장한다. 이미 저장한 다음 token이
   있으면 그것을 다시 쓴다. `REPLACE_QUEUED_GRANTS`는 현재 token을 쓴다.
2. **grant 발급**(Tx 밖 호출, U2의 `Issue`): 저장한 token과 `deletionGeneration` `0`으로 두 grant를 만든다. 발급 pair의 만료를 Dispatch에 저장한다.
3. **전송**(Tx 밖): 새 `Idempotency-Key`와 body를 한 번 보낸다. `expectedGrantRevision`·`expectedAttemptToken`은 마지막 status의 값,
   `expectedRetryCutoffAt`은 저장한 `retryCutoffAt`이다.
4. **저장**: 확정 receipt는 token·attempt·grantRevision을 반영한다. 그 밖은 아래 표다.

Issue는 Dispatch의 `attempt_token`과 같은 token만 받고 redemption도 같은 조건이다. 따라서 `START_RETRY_ATTEMPT`는 전송 **전에** 다음 token을
저장해야 한다. 이때 이전 attempt의 grant는 열리지 않게 되지만, 그 attempt는 실패가 확정돼 읽을 주체가 없다. status 대조용으로 마지막으로
확인한 token을 따로 보존한다.

### 갱신의 UNKNOWN

[AW05 후보의 UNKNOWN 복구](polling-grants-and-retries.md#최초-receipt와-unknown-복구)는 "고정 update key/body를 저장해 재전송"을 두었다. 저장하지 않는다.
body에는 grant locator(비밀)가 있고, D9-3처럼 비밀을 DB에 남기지 않는다.

- timeout·응답 유실·해석 불가는 **다음 status를 읽어** 확인한다. `grantRevision`이 늘고 token이 일치하면 적용된 것이다.
- 의도 commit 때 그 전송의 `expectedGrantRevision`을 저장한다. status의 `grantRevision`이 그 값 그대로면 적용되지 않은 것이며 backoff 뒤
  새 key·새 grant로 다시 보낸다. 교체의 경우 새 pair의 만료를 기다리지 않는다. `START_RETRY_ATTEMPT`의 다음 token은 바꾸지 않는다.
  값이 늘었거나 확정 receipt를 받으면 저장한 값을 지운다.
- 늦게 도착한 앞 요청과 뒤 요청은 `expectedGrantRevision` CAS와 job row lock 때문에 **하나만** 적용된다. 어느 쪽이 이겨도 Go가 발급한 grant는
  유효하고 token이 같다.

| 응답 | 저장 |
|---|---|
| receipt(job·mode·token·attempt 일치) | 관측 갱신, 다음 poll |
| `409 STALE_GRANT_UPDATE` | 실패 아님. 다음 status로 다시 판단 |
| `409 RUN_DELETED` | 삭제 중이면 `OBSOLETE`. Go에 삭제가 없으면 incident와 `POLL_HELD` |
| `409 IDEMPOTENCY_CONFLICT`·`ARTIFACT_IDENTITY_CONFLICT`, `400`, `422` | `FAILED`·`INTERNAL_ERROR`와 incident |
| `404` | [D13-6](#d13-6-조회갱신-응답의-이상)의 job 없음 |
| `401`·`403`·5xx·timeout | 상태를 바꾸지 않고 backoff. attempt를 쓰지 않는다 |

### 입력 파일이 없을 때

[제출 기록](../../../engineering/ANALYSIS_SUBMISSION_VERIFICATION.md)이 남긴 질문의 답이다. 재시도·교체의 발급이 `ErrInputMissing`이면
create와 같이 `preparation.Restore`를 부른다(묶인 `RUNNING` Run에도 적용하고 준비 기한을 보지 않는다).

| `Restore` 결과 | 처리 |
|---|---|
| 같은 byte 복구 | 다시 발급하고 진행 |
| 일시 오류 | 보내지 않고 backoff. 24시간 뒤에는 Compute가 `RETRY_EXHAUSTED`로 끝낸다 |
| `Failed`(같은 byte를 만들 수 없음, 그 밖의 결정적 실패) | 그 code로 Run `FAILED`(`retryable: false`)를 한 Tx에 쓰고 job 취소를 요청한다. code는 D9-5·ADR-105 C5의 값이며 새 code가 없다 |
| 삭제·비활성(obsolete) | `OBSOLETE` |

Run을 닫는 것은 취소 결과를 기다리지 않는다. 실패가 확정된 job은 grant가 열리지 않아 결과를 낼 수 없다.

## D13-6 조회·갱신 응답의 이상

| 관측 | 처리 |
|---|---|
| `404`(job 없음) | Compute는 terminal+24시간 뒤 job을 지울 수 있다. 그 전이면 Compute 유실이다. 어느 쪽이든 결과를 알 수 없다. **create를 다시 보내지 않는다**(같은 key가 새 job을 만들 수 있다). `POLL_HELD`, Run `RUNNING` 유지, 운영 경보([C7](#context에서-먼저-정할-것)) |
| `409` | 삭제 중이면 `OBSOLETE`, 아니면 `POLL_HELD`와 incident |
| `401`·`403`·route 부재·429·5xx·timeout·해석 불가 | backoff. 사용자 Run을 배포 설정 오류로 실패시키지 않는다 |

## D13-7 terminal 반영과 취소

`FAILED`는 Run `FAILED`·`TERMINAL`·Dispatch `TERMINAL_FAILURE`를 한 parent-first Tx에 쓴다. 닫힌 scope면 쓰지 않고 `OBSOLETE`다.

| Compute `failure.code` | 공개 code | `retryable` |
|---|---|---|
| [공개 enum](../../../internal/modules/analysis/internal/domain/failure_codes.go)에 있음(`RETRY_EXHAUSTED`, `INPUT_CONTENT_*`, `ENGINE_INVARIANT_VIOLATION`, `RESULT_PAYLOAD_TOO_LARGE` 등) | 같은 이름 | Compute 값 |
| 공개 enum에 없음 | `INTERNAL_ERROR` + incident | `false` |

[ADR-102](https://github.com/refinvest-dev/context/blob/3106d56/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#실행-상태와-실패)가 Run을 끝내는 code를
공개 enum에 넣었으므로 둘째 행은 결함의 방어다. `lastAttemptFailure`(`INPUT_REFERENCE_EXPIRED`, `INPUT_STREAM_ABORTED` 등)는 공개하지 않는다.

**취소.** Go가 스스로 `FAILED`로 닫고 job이 terminal이 아닐 때만 `POST .../cancellation`을 보낸다. key는 Run에서 정해지는 고정 값이다.
terminal `FAILED` row의 별도 due로 최대 8회 시도하고 그만둔다. 취소 성공은 Run 상태의 조건이 아니며 남은 job은 cutoff·보존 만료가 정리한다.
삭제는 취소가 아니라 [runtime 삭제](preparation-deadline-and-leases.md#삭제-연동u4)를 쓴다.

## D13-8 저장 후보

`migrations/analysis/0011`의 후보다. 이름은 구현에서 정한다.

| column(`trading_analysis_dispatches`) | 용도 |
|---|---|
| `phase` CHECK에 `RESULT_READY`·`POLL_HELD`(D14의 `PUBLISHED` 포함) | D13-1 |
| `compute_attempt_token` | 마지막으로 status가 확인한 token. 기존 `attempt_token`은 grant를 발급하는 token(다음 attempt의 의도 포함)이다 |
| `grant_expires_at` | 마지막으로 발급한 pair의 만료. create 전송도 저장하도록 submission을 고친다. 값이 없는 기존 row는 `create_started_at`+grant 수명 |
| `update_expected_revision` | 보냈고 적용을 확인하지 못한 갱신의 `expectedGrantRevision`. 없으면 null |
| `poll_failures`, `last_polled_at` | backoff와 운영 관측 |
| `terminal_payload_id`, `terminal_result_hash` | `RESULT_READY`의 고정 값 |
| `cancel_attempts`, `cancel_next_at` | 취소 |

`job_attempt`·`grant_revision`·`retry_cutoff_at`·`lease_*`·`claim_epoch`·`version`은 있는 column을 쓴다. 갱신 key·body는 저장하지 않는다.

## D13-9 삭제·권위

claim 뒤의 확인, 반영 Tx, 발급(부모 공유 잠금)에서 삭제를 다시 본다(D9-7과 같다). 전송 중 삭제가 commit되면 Compute의 tombstone이 갱신을
`409 RUN_DELETED`로 막거나, 먼저 적용된 갱신을 runtime 삭제가 지운다. 사용자 JWT·Member 권위는 D9-7의 한계를 그대로 가진다.

## Context에서 먼저 정할 것

| ID | 질문 | 왜 Go가 정할 수 없나 | 정하기 전 Go 동작 |
|---|---|---|---|
| C7 | job 생성을 확인한 뒤 Go가 결과를 알 수 없게 된 Run(`404` job 없음, 원인 불명 `409` 보류, D14의 ACK 이전 보류)을 언제 어떤 code로 닫는가 | ADR-102·105의 상태 표에 이 상황이 없다. ADR-105의 `CREATE_HELD` 절차는 create 전 상태만 다룬다 | `POLL_HELD`, Run `RUNNING` 유지. 자동 종료하지 않는다 |

권장안: `CREATE_HELD`와 같은 운영 절차(신규 생성 중지 확인 → `deleteTradingAnalyticsRuntime`(`deletionGeneration` 1) → `ABSENT` →
`FAILED`·`TEMPORARY_DEPENDENCY_FAILURE`·`retryable: true`)를 적용 대상으로 넓힌다.

## Go 내부 질문

| ID | 질문 |
|---|---|
| G6 | poll·grant를 `analysis`의 새 기능 package(`tracking` 후보)로 둘지. 새 package면 [ADR-0008](../../adr/0008-feature-packages-within-a-module.md) 적용 목록과 `AGENTS.md`를 함께 고친다 |
| G7 | grant 만료 여유 10초와 `POLL_INTERVAL` 5초의 실측. job이 많으면 고정 주기가 Compute 부하가 된다 |
| G8 | `CREATE_HELD`(G3)와 `POLL_HELD`의 조회·해소 도구를 한 단위로 만들지 |

## 구현 후속 단위

D9의 U1~U5에 이어 번호를 쓴다. 전체 순서는 [README](README.md#job-생성-이후의-설계와-순서)에 있다. 각 단위는 별도로 승인해 시작하는 격리 구현이며
Main·HTTP·운영 활성화를 포함하지 않는다.

| 단위 | 범위 | 선행 |
|---|---|---|
| **U6** poll·terminal 반영 | Analytics status client, `analysis/0011`, poll claim·대조, `FAILED`·`CANCELLED` 반영, `RESULT_READY` 인계, job 없음 보류 | U3 |
| **U7** grant 갱신·재시도 | 갱신·취소 client, 두 mode, UNKNOWN 확인, grant 만료 저장, 파일 복원, 취소 | U6 |

### 수용 기준 초안

`APG` = Analysis Poll·Grant. 구현 때 실행 결과로 채우며 미실행은 미실행으로 쓴다. Compute 응답은 test용 TLS 서버, 저장은 격리 PostgreSQL이다.

| ID | 단위 | 조건 |
|---|---|---|
| APG-A01 | U6 | 두 instance의 동시 tick이 같은 job을 한 번만 poll한다. lease 만료 뒤 재선점은 epoch·nonce만 바꾸고 늦은 응답의 저장이 거절된다 |
| APG-A02 | U6 | [D13-3](#d13-3-status-대조)의 각 비교를 하나씩 어긋나게 하면 Run이 `INTERNAL_ERROR`가 되고 취소가 예약된다. 작은 `grantRevision`의 늦은 응답은 아무것도 바꾸지 않는다 |
| APG-A03 | U6 | `COMPLETED`는 `RESULT_READY`·`PERSISTING_RESULT`·`RUNNING`이고 payload ID·result hash가 저장된다. 같은 관측 반복이 멱등하다 |
| APG-A04 | U6 | `FAILED` 각 code와 enum 밖 code, 삭제 아닌 `CANCELLED`가 D13-7 표대로 한 Tx에 저장된다 |
| APG-A05 | U6 | `404`는 `POLL_HELD`이고 create·갱신을 보내지 않는다. `401`·`5xx`·timeout은 Run을 바꾸지 않고 backoff가 재기동 뒤에도 이어진다 |
| APG-A06 | U6 | poll 중 Session·Book·Account 삭제의 두 commit 순서 모두 `FAILED`를 쓰지 않고 job ID가 남은 `OBSOLETE`다 |
| APG-A07 | U7 | grant 만료 전에는 갱신하지 않고, 만료 뒤 `REPLACE_QUEUED_GRANTS`가 token·attempt를 유지한 채 한 번 적용된다. 그 사이 선점된 job의 `409`는 해가 없다 |
| APG-A08 | U7 | retryable 실패 뒤 backoff를 지나 새 token으로 `START_RETRY_ATTEMPT`를 보내고 attempt가 1 늘며 새 grant가 읽힌다. 이전 token의 grant는 404다 |
| APG-A09 | U7 | 갱신 응답 유실·지연·중복에서 정확히 한 번 적용되고 attempt가 두 번 늘지 않는다. key·body·locator가 DB와 log에 없다 |
| APG-A10 | U7 | 3번째 attempt 실패와 cutoff 경과는 Go가 갱신을 보내지 않고 Compute의 `RETRY_EXHAUSTED`를 반영한다 |
| APG-A11 | U7 | 입력 파일 삭제 뒤 재시도가 같은 byte를 복원해 진행한다. 다른 byte면 `INPUT_CONTENT_*`로 닫고 취소를 요청하며, 취소 실패가 Run 상태를 바꾸지 않는다 |
| APG-A12 | U7 | 실제 Compute(fixture CA의 TLS)에서 입력 fetch 실패 → 새 attempt → `COMPLETED` 관측까지 간다. 미실행이면 U12로 넘긴다 |

## 이 문서 밖에 남는 것

결과 수신·발행·ACK([D14](result-publication-and-ack.md)), 결과 조회([D10](result-reads.md)), `CREATE_HELD`·`POLL_HELD` 운영 도구(G3·G8),
Core 중계·실제 Member 권위, Main 선택, 운영 활성화. 이 문서는 접수를 여는 근거가 아니다.
