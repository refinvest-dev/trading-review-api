# D9 — 준비 기한·lease·재시도 예산

상태: **설계 결정 문서**(2026-12-23). 코드·migration·설정·Main 연결을 바꾸지 않았고 정책을 채택하지 않는다.
[첫 단위 문서의 D9](../analysis-first-unit.md#미결-결정)를 상세화하고 D8([입력 artifact 저장·grant](input-artifact-storage.md))과 한 쌍으로 읽는다.
접수부터 Compute job 생성 확인까지(AW01~03)만 다룬다. poll·grant 갱신·결과·ACK는 이 범위 밖이다.
아래 수치는 모두 **측정 전 기본값**이다. 근거가 되는 정본 숫자(`ANALYTICS_RETRY_V1`, 1시간, PT60S 등)와 Go가 고르는 값을 구분해 적었다.
대조한 source는 D8과 같다(Go `f2d7a63`, Context `29f222f`, Core `a9a5ff4`, Compute `676c608`).

후속(2026-12-23): Context [ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)가
C1~C6을 정했다. C1(`deletionGeneration`)·C3(입력 한도)·C5(Revision 불일치)·C6(기한 뒤 확인)을 이 문서의 해당 행에 반영했다.
정해진 것은 정책과 wire이며 구현과 실제 수용은 별개다.

후속(2026-12-24): Compute가 ADR-105 C2의 삭제 operation을 구현했고(compute-api#139·#141) U4를 **보낸 Run의 삭제까지** 넓혀
[격리 구현](../../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)했다. 규칙은 [삭제 연동](#삭제-연동u4)에 있다. 이 문서의 이전 "보낸 Run은 계속 보류"는 그 범위로 바뀌었다.

후속(2026-12-25): poll 이후는 [D13](poll-grant-and-retry.md)·[D14](result-publication-and-ack.md), 결과 조회는 [D10](result-reads.md) 설계 문서에 있다.

## 정해진 것과 정할 것

| 구분 | 내용 | 출처 |
|---|---|---|
| 정해짐(ADR-102) | 접수부터 Compute job 생성 확인까지의 기한을 접수 때 Run에 고정한다. 초기값 1시간이고 Go 배포 설정이 공급한다 | [ADR-102 실행 상태와 실패](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#실행-상태와-실패) |
| 정해짐(ADR-102) | job 생성 응답을 확인하지 못했으면 같은 key로 먼저 확인하고, 생성 여부가 확인되기 전에는 기한이 지났다는 이유만으로 `FAILED`로 바꾸지 않는다. 일시 장애로 기한을 넘기면 `FAILED`·`TEMPORARY_DEPENDENCY_FAILURE` | 같은 곳 |
| 정해짐(ADR-102) | 생성 뒤에는 ADR-069의 24시간·최대 3회 규칙. ADR-071의 hard deadline은 채택하지 않는다 | 같은 곳, [Job Protocol](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md) |
| 구현됨 | `preparation_deadline_at`을 Run에 저장한다. 설정 `TRADING_REVIEW_ANALYSIS_PREPARATION_TIMEOUT`, 생략하면 `1h` | [접수 검증](../../../engineering/ANALYSIS_ADMISSION_VERIFICATION.md#설정), [`0004`](../../../migrations/analysis/0004_run_admission.sql) |
| 정할 것(이 문서) | 기한이 무엇을 막고 무엇을 막지 않는지, Go claim lease, 단계별 재시도 예산, UNKNOWN 보류·재전송, 실패 mapping, 재검증 시점 | 아래 |

## D9-1 단계와 Dispatch 상태

Dispatch는 지금 `PENDING`과 `next_attempt_at`뿐이다. Worker에 필요한 상태를 후보로 둔다(이름·column은 후보이며 공개 상태가 아니다).
Run의 공개 상태는 Worker가 첫 유효 Compute 접수를 확인할 때까지 `PENDING`이고, 그 뒤 `RUNNING`이다([ADR-102 표](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#실행-상태와-실패)).
`progress_stage`는 기존 enum의 `QUEUED`→`DISPATCHING`을 쓰며 새 값을 만들지 않는다.

| 후보 phase | 뜻 | 선점 predicate의 핵심 | 다음 |
|---|---|---|---|
| `PREPARE_INPUT` | 접수 직후. 현재의 `PENDING`에 해당 | due, lease 없음/만료, send fence 없음 | 두 파일을 만들고 binding(D8-3) → `SUBMIT_READY` |
| `SUBMIT_READY` | binding 완료, create를 아직 보낼 의도를 commit하지 않음 | 위와 같음 | create 의도·send fence commit → 전송 |
| `CREATE_UNKNOWN` | 전송했거나 전송했을 수 있고 결과를 모름 | due, lease 없음/만료. **`SUBMIT_READY`와 섞지 않는다** | 같은 key로 재전송 → `SUBMITTED` |
| `CREATE_HELD` | UNKNOWN 예산 소진. 자동 선점에서 제외 | 선점 대상 아님 | 운영 복구([D9-3](#d9-3-create-제출과-unknown)) |
| `SUBMITTED` | job binding 완료. poll 단위로 넘김 | 이 단위의 predicate 밖 | poll |
| `OBSOLETE` | 전송 전 부모가 닫혀 중단 | 선점 대상 아님 | 삭제 정리가 지움 |
| `TERMINAL_FAILURE` | Run을 `FAILED`로 닫음 | 선점 대상 아님 | 없음 |

한 phase에 여러 의미를 섞은 generic predicate를 만들지 않는다([P08](../analysis-persistence/dispatch-and-recovery.md#apc-p08-queue-only-claim)). 선점 SQL은 phase마다 따로 쓴다.

## D9-2 기한(`preparation_deadline_at`)의 의미

기한은 **새 작업을 시작할 수 있는 마지막 시각**이다. 진행 중인 외부 호출을 끊는 timer가 아니고 Run의 hard deadline도 아니다.

| 상황 | 기한 뒤의 동작 |
|---|---|
| send fence가 **없다**(파일 준비 중이거나 binding만 있음) | 다음 선점 때 parent-first Tx에서 `FAILED`·`TEMPORARY_DEPENDENCY_FAILURE`(`retryable: true`)로 닫는다. Worker가 내려가 있었거나 queue가 밀려 1시간이 지난 경우도 같다 |
| send fence가 있고 결과를 **모른다** | 기한만으로 실패시키지 않는다. 같은 key로 [재전송](#d9-3-create-제출과-unknown)해 확인한다. 이 재전송이 `202`(새 job)나 `200`(기존 job)을 받으면 job 생성의 확인이다. 기한이 지났어도 Run은 `RUNNING`으로 진행하고 job을 취소하지 않는다. `200`이 terminal을 알리면 ADR-102 표대로 반영한다([ADR-105 C6](#context에서-먼저-정할-것)) |
| send fence가 있고 확실한 **no-job** 응답을 받았고 이전 UNKNOWN이 없다 | send fence를 해제하고 기한 안이면 backoff 뒤 다시 보낸다. 기한을 넘었으면 위 첫 행처럼 닫는다 |
| job 생성을 확인함 | 기한은 더 이상 쓰지 않는다. 24시간 cutoff는 Compute가 돌려준 `retryCutoffAt`을 따른다(생성+PT24H, Run 시각이나 접수 시각에서 다시 세지 않는다) |

- 기한은 Worker 재기동·lease 교체·claim 횟수로 연장하거나 다시 시작하지 않는다. 저장한 UTC 시각과 DB 시각으로 판단하며 process timer를 쓰지 않는다([Worker 명세](README.md#identitycounter시계)).
- 판단은 lock 뒤에 `clock_timestamp()`로 관측한 시각으로 한다([P11](../analysis-persistence/dispatch-and-recovery.md#apc-p11-상태counterclock)).
- 늦은 `202`·`200`은 사용자가 1시간을 넘겨 `PENDING`으로 본 Run을 `RUNNING`으로 바꾼다. ADR-105 C6이 이를 확정했다. job 생성을 확인한 순간부터 준비 기한은
  쓰지 않는다. 24시간·최대 3회 규칙은 Compute가 돌려준 `retryCutoffAt`을 따른다. 기한으로 `FAILED`를 쓰는 경우는 보낸 적이 없거나 확실한 no-job 응답을 받은 Run뿐이다.

## D9-3 create 제출과 UNKNOWN

순서는 [AW03](preparation-and-submission.md#aw03-create-intent와-실제-응답)과 정규화 [S2](../../../engineering/NORMALIZATION_DISPATCH_VERIFICATION.md#생성-결과와-unknown-복구)를 따른다.

1. **claim**: queue-only Tx. `SUBMIT_READY`(또는 `CREATE_UNKNOWN`) 한 건을 `FOR UPDATE SKIP LOCKED`로 잡고 lease·epoch·nonce를 쓴다. parent를 기다리지 않는다.
2. **의도 commit**(parent-first Tx): Account·Book·Session 상태, Run `PENDING`, binding 완료, 기한, claim epoch·nonce를 확인하고 한 번에 저장한다.
   - Compute `Idempotency-Key`(`[A-Za-z0-9._~-]{1,128}`). Run ID에서 정해지는 값으로 Run마다 하나다. public key나 lease nonce를 대신 쓰지 않는다.
   - 첫 `attemptToken`(opaque, 한 번 정해 고정).
   - `retryPolicyVersion=ANALYTICS_RETRY_V1`, `resultSchemaVersion`, `resultHashSpecificationVersion`, `resultDeliveryPolicy`(`maxPayloadBytes`는 Go 설정, [G2](#go-내부-질문)), `deletionGeneration`(Run의 실행 fence. 접수한 Run은 `0`이며 Session·Book generation이 아니다. 재전송·grant 갱신에서 같은 값을 보낸다, [ADR-105 C1](input-artifact-storage.md#context에서-먼저-정할-것)).
   - **send fence**(`create_started_at`). 이 commit 뒤에는 "보냈을 수 있다"로 취급한다.
3. **grant 발급**(D8-5): fence를 commit한 **뒤** 새 grant 두 개를 만든다. 요청 body는 고정한 stable 필드와 새 locator·expiry로 **매번 다시 만든다**. 정규화 S2와 같고
   [AW03](preparation-and-submission.md#aw03-create-intent와-실제-응답)이 후보로 둔 "grant를 담은 body를 보호 저장"은 하지 않는다. create의 fingerprint가 locator·expiry를 제외하고
   replay가 기존 grant를 바꾸지 않으므로 필요하지 않고, 비밀을 쓴 body를 DB에 남기지 않는다.
4. **전송**(Tx 밖). timeout은 `REQUEST_TIMEOUT`.
5. **결과 저장**(parent-first Tx): 현재 claim epoch·nonce·row 상태와 원 의도를 대조해 저장한다.

재전송에서 지킬 것: 같은 key, 같은 `attemptToken`, 같은 stable 필드. **이전 전송이 발급한 grant를 무효로 만들지 않는다.** 이전 전송이 실제로 job을 만들었다면 Compute가 쥔 것은 첫 전송의 grant이기 때문이다.
새 grant는 replay로 무시될 수 있고 첫 grant가 만료될 때까지 Compute가 가져가지 않으면 poll 단위의 `REPLACE_QUEUED_GRANTS`가 해결한다.

### 응답 해석

| 응답·장애 | 판정 | 저장 |
|---|---|---|
| `202` 정확히 일치(job·Run·logical·token·generation·input hash·attempt=1·grantRevision=0) | job 생성 확인 | job binding, Dispatch `SUBMITTED`, Run `RUNNING`, 다음 poll due |
| `200` replay | 기존 job의 **현재** 상태. terminal일 수도 있다 | 검증해 binding. `PENDING`으로 되돌리지 않는다. 준비 기한이 지났어도 진행한다(C6) |
| `503 TRADING_REVIEW_CAPACITY_EXCEEDED`(+`Retry-After`) | job·key 기록 없음이 확인됨([Job Protocol](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md): capacity 거절은 job도 key도 만들지 않음) | 이전 UNKNOWN이 없으면 fence 해제, `SUBMIT_READY`로 backoff. 이전 UNKNOWN이 있으면 UNKNOWN 유지 |
| `503 TEMPORARY_DEPENDENCY_FAILURE` | 정의가 겹친다(입력 한도 초과, Compute의 `implementationDigest` 미설정, 저장소 장애가 같은 응답) | 부재의 증거가 아니다. fence 유지, `CREATE_UNKNOWN`으로 재전송 |
| `422` + 계약 code(`INPUT_HASH_MISMATCH`, `ANALYSIS_CONFIG_HASH_MISMATCH`, `VERSION_INCOMPATIBLE`, `INPUT_SCHEMA_UNSUPPORTED` 등) | 검증이 저장보다 앞서므로 job이 없다. 이전 UNKNOWN이 없을 때만 확정 | 이전 UNKNOWN이 없으면 [D9-5](#d9-5-실패-mapping)로 terminal. 있으면 UNKNOWN 유지 |
| `409`(key·fingerprint 충돌, `ARTIFACT_IDENTITY_CONFLICT`) | 우리 key·stable body는 고정이므로 충돌은 Go 결함이나 변조의 신호 | terminal `INTERNAL_ERROR`, 운영 incident. 이전 UNKNOWN이 있으면 UNKNOWN 유지 |
| `409 RUN_DELETED` | 삭제 PUT이 tombstone을 저장한 Run의 create·replay([Runtime 삭제](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_RUNTIME_DELETION.md#analytics-runtime-deletion), ADR-105 C2, compute-api#139·#141) | 삭제로 중단한 Run이다. `FAILED`로 쓰지 않고 `OBSOLETE` |
| `400 IDEMPOTENCY_KEY_INVALID` | Go 결함 | terminal `INTERNAL_ERROR` |
| `401`·`403`·route 부재 | credential·배포 구성 문제. 사용자 입력의 결함이 아니다 | 일시 장애로 backoff, 기한 안에서 계속. 운영 경보 |
| timeout·연결 단절·해석할 수 없는 응답·그 밖의 5xx·429 | 결과를 모름 | `CREATE_UNKNOWN`, backoff 뒤 같은 key로 재전송 |

### UNKNOWN 예산과 보류

- UNKNOWN 재전송은 **최대 8회**, backoff `min(5s·2^n, 2m)`에 최대 250ms 이하의 jitter(약 7분). 소진하면 `CREATE_HELD`로 두고 자동 선점에서 제외한다. 실패로 확정하지 않는다.
  근거는 정규화 S2의 "UNKNOWN은 실패로 확정하지 않고 예산 뒤 보류"이며 수치는 새 값이다.
- 보류한 Run은 공개로는 `PENDING`이다. 정규화에는 Core의 운영 함수(`trading_normalization_reconcile_create`)가 있었지만 분석에는 해당 도구가 없다.
  **보류된 Run을 푸는 운영 절차는 활성화 전 gate**다([질문 G3](#go-내부-질문)). Compute의 key는 terminal+PT24H 뒤 사라질 수 있어 자동 재전송을 영구히 안전하다고 주장하지 않는다([AW03](preparation-and-submission.md#aw03-create-intent와-실제-응답)).
- 확정된 부재가 없는 한 key를 새로 만들거나 새 Run을 만들어 보류를 숨기지 않는다.

## D9-4 Go claim lease

| 항목 | 권장 | 근거 |
|---|---|---|
| claim 식별 | `claim_epoch`(새 선점마다 증가), `lease_nonce`, `lease_until`, 현재 row version. epoch·nonce는 재선점 때 바뀐다 | [P08](../analysis-persistence/dispatch-and-recovery.md#claim-epochrow-versionheartbeat) |
| 갱신 | **하지 않는다.** lease를 한 번 길게 잡고 작업이 lease의 90%를 넘으면 스스로 시도를 접는다 | 정규화 S4가 같은 방식([결과 lease](../../../engineering/NORMALIZATION_WORKER_VERIFICATION.md#worker-모드)). heartbeat goroutine과 join 책임([AW11](ack-cleanup-and-shutdown.md#aw11-go-host-drainjoin재시작))을 이 단위에 들이지 않는다 |
| `PREPARE_INPUT` lease | 기본 15분(`REQUEST_TIMEOUT` 20초의 45배, 정규화 `RESULT_LEASE`와 같은 비율), 작업 자체 기한은 lease의 90% | Revision이 크면 export·암호화·쓰기가 길다. **분석 입력 생성의 실측이 없다.** 큰 Revision의 시간 측정이 수용 기준이다([AIW-A28](#수용-기준-초안)) |
| `SUBMIT_READY`·`CREATE_UNKNOWN` lease | 기본 1분(`REQUEST_TIMEOUT` 20초의 3배) | 정규화의 `LEASE >= 3×REQUEST_TIMEOUT` 규칙과 같다 |
| 재선점 | 새 epoch·nonce. 이전 lease를 소유하지 않는다. **Compute attempt·token·grant revision을 바꾸지 않는다** | [Worker 명세](README.md#identitycounter시계) |
| stale 결과 | 완료 CAS가 원 claim의 epoch·nonce와 **현재** row version·lease를 함께 확인한다. 만료한 lease는 되살리지 않는다 | [P08](../analysis-persistence/dispatch-and-recovery.md#claim-epochrow-versionheartbeat) |
| 동시 실행 | 단계별 bounded pool. 준비(파일·메모리·DB 연결)와 제출(짧음)을 분리해 서로 굶기지 않는다. 한 번에 최대 20건 claim 후보는 정규화와 같은 기본값 | batch Limit은 goroutine 수가 아니다([Worker 명세](README.md#go-소비자상태-경계)) |
| 설정 검사 | 정규화처럼 `LEASE`와 `REQUEST_TIMEOUT`, `PREPARE_LEASE`의 비율을 시작 때 검사하고 어기면 거절 | 정규화 Worker 설정 |

## D9-5 실패 mapping

공개 `failure.code`는 [ADR-102 범위](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#실행-상태와-실패)와 [공개 enum](../../../internal/modules/analysis/internal/domain/failure_codes.go)
안의 값만 쓴다. 새 code·새 상태를 만들지 않는다. `retryable`은 Job Protocol의 자동 재시도 가능 여부이며 사용자가 새 key로 다시 요청하는 것과 별개다.

| 조건 | 결과 | 비고 |
|---|---|---|
| 기한 초과, send fence 없음(일시 장애·밀린 queue 포함) | `FAILED` `TEMPORARY_DEPENDENCY_FAILURE`, `true` | ADR-102가 직접 정함 |
| Revision이 V2 보충 입력을 갖지 않음(F1 `ErrUnsupported`) | `FAILED` `INPUT_SCHEMA_UNSUPPORTED`, `false` | Persistence 문서의 규정. 접수가 이미 거절하므로 저장 상태가 접수 뒤 나빠졌을 때만 닿는다 |
| Revision이 자기 hash·count와 어긋남(F1 `ErrIntegrity`) | `FAILED` `INTERNAL_ERROR`, `false` + 운영 incident | [ADR-105 C5](input-artifact-storage.md#context에서-먼저-정할-것). `INPUT_CONTENT_*`는 파일의 불일치에만 쓴다 |
| manifest·evidence 참조가 유효하지 않음 | `FAILED` `EVIDENCE_REFERENCE_INVALID`, `false` | ADR-105 C5 |
| 저장한 입력 파일이 binding의 size·SHA와 다르고 **다시 만든 byte도 다름**(D8 자기 치유 실패) | `FAILED` `INPUT_CONTENT_LENGTH_MISMATCH`/`INPUT_CONTENT_HASH_MISMATCH`, `false` | 다시 만든 byte가 같으면 실패가 아니라 복구 |
| 입력 파일 하나가 한도 초과 | `FAILED` `ANALYTICS_INPUT_TOO_LARGE`, `false` | [ADR-105 C3](input-artifact-storage.md#context에서-먼저-정할-것). 재시도하지 않는다. Compute의 `503`에 기대지 않고 create 전에 Go가 막는다 |
| Compute `422` 계약 code가 공개 enum에 있음 | 같은 이름의 code, `false` | 이전 UNKNOWN이 없을 때만 |
| Compute `422` 그 밖의 값, `409`, `400` | `INTERNAL_ERROR`, `false` + incident | |
| 삭제·비활성으로 중단 | **`FAILED`로 쓰지 않는다.** Dispatch `OBSOLETE`, 조회는 `410` | [ADR-102 표](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_REVIEW_ANALYSIS_ADMISSION_POLICY.md#실행-상태와-실패) |
| UNKNOWN 예산 소진 | 실패 아님, `CREATE_HELD` | D9-3 |
| 생성 뒤의 모든 실패(`RETRY_EXHAUSTED`, `INPUT_REFERENCE_EXPIRED`, Compute `CANCELLED` 등) | 이 단위 밖(poll·결과 단위) | [AW04~06](polling-grants-and-retries.md) |

실패를 쓰는 Tx는 Run `FAILED`·`TERMINAL`·Dispatch `TERMINAL_FAILURE`를 함께 저장한다. 상태 관측만으로 Run을 먼저 바꾸고 나머지를 뒤 tick에 미루지 않는다([P11](../analysis-persistence/dispatch-and-recovery.md#apc-p11-상태counterclock)).

## D9-6 단계별 재시도 예산

세 카운터를 섞지 않는다. 모두 durable column이며 재기동·재선점으로 0이 되지 않는다. 정상 선점·재전송·Compute attempt를 같은 수로 세지 않는다.

| 단계 | 예산 | backoff | 소진·종료 |
|---|---|---|---|
| 준비(export·암호화·쓰기·bind)의 일시 실패(DB, 파일 시스템, 취소, lease 90% 초과) | **기한까지**. 횟수 상한은 두지 않고 기록만 한다 | `min(5s·2^n, 5m)` + jitter | 기한 → `TEMPORARY_DEPENDENCY_FAILURE` |
| 준비의 결정적 실패(`ErrUnsupported`, `ErrIntegrity`, 한도 초과, 자기 치유 실패) | 0회(재시도 없음) | — | 즉시 terminal(D9-5) |
| create 전 일시 실패(capacity `503`, `401`·`403`, 보내기 전 일시 실패) | **기한까지** | capacity는 `Retry-After`(상한 5분)를 하한으로, 그 밖은 위와 같음 | 기한 → `TEMPORARY_DEPENDENCY_FAILURE`. Compute attempt를 소모하지 않는다([Job Protocol](https://github.com/refinvest-dev/context/blob/29f222f/docs/TRADING_ANALYTICS_JOB_PROTOCOL.md): 503 admission retry는 attempt를 쓰지 않음) |
| `CREATE_UNKNOWN` 재전송 | 8회 | `min(5s·2^n, 2m)` + jitter | `CREATE_HELD` |
| 생성 뒤 | Compute가 강제하는 최대 3 attempt·생성+24시간·1s/2s/4s | [AW06](polling-grants-and-retries.md#aw06-retry-budget과-terminal) | 이 단위 밖 |

수치를 Run마다 고정하지는 않는다. 정규화는 retry policy JSON을 Run에 고정했지만(`ParseRetryPolicy`) 분석은 기한만 고정했고, 이 표의 값은 코드의 상수 세트다.
세트에 version 이름(`ANALYSIS_PREPARATION_V1` 후보)을 붙여 Dispatch에 기록해 두면 값을 바꿔도 진행 중인 Run을 해석할 수 있다. 값은 운영이 실측해 조정한다.
이 표는 [AW06](polling-grants-and-retries.md#aw06-retry-budget과-terminal)이 gate로 남긴 "job 생성 전 예산 수치"의 제안이다. Compute의 24시간 cutoff를 이 단계의 기한으로 쓰지 않는다.

## D9-7 삭제·권위 재검증 시점

Worker는 사용자 JWT를 저장하지 않으므로 Member 권위를 다시 묻지 않는다. 판단은 durable owner와 현재 Account·Book·Session 상태다([Worker 명세](README.md#go-소비자상태-경계)). Core의 Member 차단을 즉시 반영하지 않는 한계는 Worker authority gate가 가진다.

| 시점 | 방법 | 실패하면 |
|---|---|---|
| claim | queue-only. parent를 잠그지 않는다 | — |
| 단계 시작(준비·의도 commit) | parent-first Tx로 Account → Book → Session을 확인하고 Run `PENDING`, claim epoch·nonce를 대조 | 부모가 닫혔으면 외부 작업 없이 `OBSOLETE` |
| 준비 중 | F1이 page 사이마다 owner·활성·삭제 상태를 읽고 마지막에 한 번 더 확인한다([F1](../../../engineering/ANALYSIS_INPUT_VERIFICATION.md#규칙)) | 오류, 만든 byte는 버린다 |
| bind 직전 | parent-first Tx로 다시 확인(D8-3) | binding 없음. 파일은 Revision 것이라 남고 삭제 정리가 처리 |
| 의도 commit | 같은 Tx에서 확인하고 send fence를 쓴다 | 닫혔으면 fence 없이 `OBSOLETE` |
| grant 발급 | 부모 공유 잠금 아래 `INSERT ... SELECT` | 발급 없음, 의도는 이미 있으므로 다음 tick에 `OBSOLETE` 판단 |
| redemption | 한 문장이 현재 조건을 모두 재확인(D8-5) | 404 |
| 응답 저장 | parent-first Tx로 확인 | 부모가 닫혔어도 **job을 기록**한다(`OBSOLETE`, job ID 보존) |

마지막 행이 정규화 S2와 다르다. S2는 닫힌 scope의 응답을 binding 없이 `OBSOLETE`로 두었고 "생긴 job의 삭제는 Run ID로 처리"했다.
Analytics 취소는 job ID로만 보낼 수 있으므로 job ID를 잃으면 안 된다. 삭제는 job ID 없이 Run ID로 한다.

### 삭제 연동(U4)

"보냈다"는 send fence(`create_started_at`)나 job ID가 있다는 뜻이다. 구현과 결과는 [U4 기록](../../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)에 있다.

| 대상 | Session·Book·Account 삭제 |
|---|---|
| 보낸 적 없는 Run(준비 중·binding만·보내기 전 실패) | Compute를 부르지 않고 binding·grant·Run 행과 Revision 파일을 지운다 |
| 보낸 Run(UNKNOWN·`CREATE_HELD`·`SUBMITTED`·job이 남은 `OBSOLETE`·보낸 뒤 `FAILED`) | DB Tx 밖에서 `deleteTradingAnalyticsRuntime`을 부르고 `ABSENT`를 확인한 뒤에만 지운다. `PENDING`은 다시 묻는다 |
| `409 DELETION_IDENTITY_CONFLICT` | 완료·실패로 표시하지 않는 보류. 운영 처리는 정하지 않았다 |
| timeout·응답 유실·그 밖의 응답 | 부재가 아니다. 기존 삭제의 재시도 규칙을 따른다 |
| `COMPLETED` Run, Run 없는 identity | 계속 보류한다. 후속: 보낸 `COMPLETED` Run은 [U8](../../../engineering/ANALYSIS_RESULT_STORAGE_VERIFICATION.md)이 풀었다 |
| Raw-only 삭제 | 분석 입력 파일·행·grant를 지우지 않는다(ADR-105 C4) |

늦게 도착하는 create는 Compute의 tombstone이 `409 RUN_DELETED`로 막고, 지워진 Run의 늦은 응답은 버린다.
**결과 발행 단위는 결과 객체·결과 행·최신 분석 pointer의 삭제를 이 표에 먼저 더해야 한다.** 그 전에는 `COMPLETED` Run이 있는 삭제가 끝나지 않는다.

## D9-8 정규화 Worker와 달라지는 점

| 항목 | 정규화(S2·S3) | 분석(권장) | 이유 |
|---|---|---|---|
| 앞단 | 업로드한 원본을 그대로 grant | **파일을 만드는 준비 phase** | 입력 byte를 Worker가 만든다 |
| retry policy | Run에 JSON으로 고정(`maxAttempts`, `maxElapsed`, delay, jitter) | 기한만 Run에 고정. 예산은 코드 상수 세트 | ADR-102가 고정한 것은 기한뿐이다 |
| 생성 전 상한 | `created_at + maxElapsed`와 시도 횟수 | 접수 때 고정한 `preparation_deadline_at`만 | 같은 의미를 한 값으로 |
| UNKNOWN 보류 | `CREATE_OUTCOME_HELD`, Core의 운영 함수로 해소 | `CREATE_HELD`, **해소 도구 없음** | Core에 대응물이 없다 |
| 첫 생성의 거절(4xx) | terminal | `422`·`409`·`400`만 terminal, `401`·`403`은 일시 장애 | 사용자 Run을 배포 설정 오류로 실패시키지 않는다 |
| 닫힌 scope의 응답 | job을 binding하지 않음 | **job을 기록**(`OBSOLETE`) | 취소에 job ID가 필요하다 |
| 원본 만료 | 원본 만료·객체 부재 분기 | 해당 없음(파일은 Revision 수명) | |
| PAUSE·전환 잠금 | Core scheduler와의 전환을 위한 session 잠금 connection | **없음** | Core에 분석 scheduler가 없어 두 writer가 없다 |
| 동시 전송 | instance당 1(잠금 connection 때문) | 설정한 bounded pool | |
| 갱신 기한 anchor | Run의 `created_at + maxElapsed`(Context 확인 남음) | Compute가 돌려준 `retryCutoffAt`(생성+PT24H) | poll 단위. Job Protocol이 정확한 값을 제공 |
| 결과 조건의 version | V1/V2 쌍을 선점 predicate에 사용 | 해당 없음. 접수가 V2를 요구 | |

## Context에서 먼저 정할 것

D8의 [C1~C5](input-artifact-storage.md#context에서-먼저-정할-것)와 아래 C6은 [ADR-105](https://github.com/refinvest-dev/context/blob/83be1b1/docs/TRADING_REVIEW_ANALYSIS_PREPARATION_POLICY.md)가 정했다.

| ID | 질문 | 결정 | 남은 것 |
|---|---|---|---|
| C6 | 기한 뒤의 UNKNOWN 재전송이 `202`를 받으면 Run은 `RUNNING`으로 진행하는가, 아니면 그 job을 즉시 취소하고 실패시키는가 | `202`·`200` 모두 `RUNNING`으로 진행하고 취소하지 않는다. 24시간 규칙은 Compute의 `retryCutoffAt`을 따른다 | 재전송 예산을 다 쓴 `PENDING`이 얼마나 오래 보이는지와 운영 복구(G3) |

## Go 내부 질문

| ID | 질문 | 비고 |
|---|---|---|
| G1 | Dispatch phase·column의 최종 이름과 migration 분할(`0007` 이후) | 구현 단위에서 정한다. 이 문서의 이름은 후보 |
| G2 | `resultDeliveryPolicy.maxPayloadBytes`의 값과 소유. create 때 고정되어 결과 수신 단위가 따라야 한다 | 결과 단위와 함께 정해야 하나 create 전에 값이 필요하다 |
| G3 | `CREATE_HELD` Run의 운영 복구 절차(조회·재전송 승인·종료)와 도구 | 활성화 전 gate |
| G4 | 준비 lease 15분·UNKNOWN 8회 등 기본값의 실측 | 구현 단위에서 측정 후 확정 |
| G5 | 준비 pool과 제출 pool의 기본 크기와 DB 연결 수 | 정규화는 연결 6개 이상을 요구했다 |

## 구현 후속 단위

이 문서는 설계까지다. 아래는 별도로 승인해 시작하는 격리 구현 단위의 초안이다. 어느 것도 Main·HTTP·운영 활성화를 포함하지 않는다.
범위를 넘는 일(poll·grant 갱신·결과·ACK·Core 중계·V2 활성화)은 포함하지 않는다. 앞 단위의 증거로 뒤 단위를 완료로 표시하지 않는다.

### 순서

| 단위 | 범위 | 선행 |
|---|---|---|
| **U1** 입력 준비·저장·binding | token 기법·저장소 이전, Go 소유 암호화 파일 저장소, Revision 파일 행과 Run binding(`analysis/0007`), 준비 Use Case(F1 호출→쓰기→bind), 자기 치유 | 한도 초과 code는 ADR-105 C3 |
| **U2** 입력 grant | grant table, 발급, redemption handler와 API 조립(분석 전용 flag) | U1 |
| **U3** claim·lease·create 제출 | Dispatch phase·lease column(`analysis/0009`), 선점, Compute analytics client, create 의도·send fence, 응답 해석, UNKNOWN·보류, 기한, 실패 mapping | U1, U2. `deletionGeneration`은 ADR-105 C1의 Run 실행 fence |
| **U4** 삭제 연동 | Removable 범위 확대, binding·grant 정리, Go root의 Revision 파일 정리, 보낸 Run의 Compute 삭제 호출·`ABSENT` 확인, 경합 test | U1, U3 |
| **U5** Worker 모드·서비스 확인 | 명시 Worker 모드, drain, 실제 Compute 확인, 큰 Revision 측정 | U1~U4 |

U1은 [격리 구현](../../../engineering/ANALYSIS_INPUT_STORE_VERIFICATION.md)했다(2026-12-23, 미연결). AIW-A01~A08의 결과는 그 기록에 있다.
U2는 [격리 구현](../../../engineering/ANALYSIS_INPUT_GRANT_VERIFICATION.md)했다(2026-12-24, 발급 소비자 없음). AIW-A09~A13의 결과와
U3에 남긴 attempt token·send fence 조건은 그 기록에 있다. U2가 grant table에 `analysis/0008`을 썼으므로 U3의 column은 그 다음 번호다.
U3는 [격리 구현](../../../engineering/ANALYSIS_SUBMISSION_VERIFICATION.md)했다(2026-12-24, Worker 없음, `analysis/0009`). 위 두 조건을 더했고,
응답 표에 없는 `409 INPUT_REFERENCE_EXPIRED` 등 [설계와 다르게 한 것](../../../engineering/ANALYSIS_SUBMISSION_VERIFICATION.md#설계에-없거나-다르게-한-것)과
poll 단위로 넘긴 파일 유실 질문은 그 기록에 있다.

U4는 [격리 구현](../../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)했다(2026-12-24, `analysis/0010`). AIW-A23·A24·A30~A33과 U1이 남긴 A05의 결과는 그 기록에 있다.
실제 Compute와의 확인은 [U5](../../../engineering/ANALYSIS_WORKER_VERIFICATION.md)에서 했다.

### 수용 기준 초안

번호는 이 초안의 식별자다(`AIW` = Analysis Input Worker). 구현 때 실행한 결과로 채우며 미실행은 미실행으로 쓴다.

| ID | 단위 | 조건 |
|---|---|---|
| AIW-A01 | U1 | 같은 Revision에서 두 번 만든 파일의 byte·size·SHA와 binding이 같고 디스크에 파일 한 쌍만 있다 |
| AIW-A02 | U1 | 첫 파일만 쓰고 종료·두 번째 쓰는 중 종료·bind commit 유실을 주입해도 binding은 전부 있거나 전부 없고, 다음 선점이 같은 byte로 이어받는다 |
| AIW-A03 | U1 | 같은 Revision의 두 Run이 파일을 다시 쓰지 않고 binding만 만든다. 다른 hash의 같은 role 파일은 덮지 않는다 |
| AIW-A04 | U1 | 한도를 넘는 Revision은 쓰는 중에 중단되고 파일이 남지 않는다 |
| AIW-A05 | U1 | 삭제 표식 뒤의 쓰기가 실패하고 자기 임시 파일을 지운다. 삭제 접수와 준비의 두 commit 순서 모두 binding이 남지 않는다 |
| AIW-A06 | U1 | 파일 삭제·size 변경은 같은 byte로 재생성해 복구하고, 다른 byte가 나오면 `INPUT_CONTENT_*`로 실패한다 |
| AIW-A07 | U1 | 디스크의 파일은 평문이 아니고 경로에 owner·Symbol·filename이 없다. DEK는 감싼 상태로만 저장된다 |
| AIW-A08 | U1 | export와 bind 사이에 삭제·비활성이 commit되면 binding이 없다. 기한 안/밖의 실패 code가 D9-5와 같다 |
| AIW-A09 | U2 | 발급→redemption이 암호문을 복호화한 byte로 한 번만 응답한다. 같은 token 동시 8건 중 1건만 성공한다 |
| AIW-A10 | U2 | grant의 Run 상태·attempt token·generation·role·hash·만료, 각 부모의 비활성·삭제 대기·tombstone을 하나씩 바꾸면 404이고 되돌리면 같은 grant가 성공한다 |
| AIW-A11 | U2 | 원본만 삭제한 Session은 발급과 redemption을 막지 않는다. 실제 Session·Book·Account 삭제 접수 commit 뒤에는 404이고 새 발급도 없다 |
| AIW-A12 | U2 | 응답의 `Content-Type`·`Content-Encoding`·`Content-Length`·`no-store`가 Compute의 입력 읽기 함수를 통과한다. redirect가 없다 |
| AIW-A13 | U2 | 정규화 token은 분석 route에서, 분석 token은 정규화 route에서 404다. token·URL·경로가 log·trace에 없다 |
| AIW-A14 | U3 | `SUBMIT_READY`·`CREATE_UNKNOWN`·`PREPARE_INPUT`의 선점이 서로 다른 predicate이고 두 instance의 동시 tick이 같은 항목을 한 번만 처리한다 |
| AIW-A15 | U3 | lease 만료 뒤 재선점은 epoch·nonce만 바꾸고 Compute attempt·token을 바꾸지 않는다. 이전 claim의 결과 저장이 거절된다 |
| AIW-A16 | U3 | 응답 표의 각 행(`202`, `200` terminal 포함, capacity `503`, `503 TEMPORARY_DEPENDENCY_FAILURE`, `422` code, `409`, `400`, `401`/`403`, timeout, 해석 불가)의 저장 결과가 D9-3과 같다(test용 TLS Compute) |
| AIW-A17 | U3 | UNKNOWN 재전송은 같은 key·`attemptToken`·stable body이고 grant만 새로 발급하며 이전 grant를 무효로 만들지 않는다. 응답 유실 뒤 job이 하나다 |
| AIW-A18 | U3 | UNKNOWN 8회 소진은 `CREATE_HELD`이고 Run은 `PENDING`으로 남으며 실패 code가 없다 |
| AIW-A19 | U3 | send fence가 없는 Run은 기한 뒤 `FAILED` `TEMPORARY_DEPENDENCY_FAILURE`(`retryable: true`)가 된다. fence가 있으면 기한만으로는 실패하지 않는다 |
| AIW-A20 | U3 | 재기동·재선점이 기한·카운터를 초기화하지 않는다. 시계 비교는 lock 뒤 DB 시각이다 |
| AIW-A21 | U3 | 전송 중 scope가 닫히면 Run은 `RUNNING`이 되지 않고 job ID가 보존된 `OBSOLETE`가 된다 |
| AIW-A22 | U3 | 결정적 실패(`ErrUnsupported`, 자기 치유 실패, `422`)는 재시도 없이 D9-5의 code로 한 Tx에 `FAILED`가 된다 |
| AIW-A23 | U4 | send fence가 없는 Run(준비 중·binding만 있음)이 Session·Book·Account 삭제를 `COMPLETED`까지 막지 않고 Compute 호출 없이 binding·grant 행과 Revision 파일을 지운다. fence가 있는 Run은 `ABSENT`를 확인하기 전에는 지우지 않는다(AIW-A30) |
| AIW-A24 | U4 | 삭제와 준비·발급의 경합이 두 commit 순서 모두 일관한다. 같은 Revision을 쓰는 형제 Run·Session·Book 삭제가 파일을 한 번만 지우고 부재를 확인한다 |
| AIW-A25 | U5 | 명시 Worker 모드의 시작·ready·drain·종료 순서(새 claim 중단→진행 중 단계 drain→join→pool Close)가 정규화 Worker와 같고 미join이면 pool을 닫지 않는다 |
| AIW-A26 | U5 | 실제 Compute(fixture CA의 TLS)에서 접수→파일 준비→create→두 입력 한 번씩 fetch→`PENDING`/`RUNNING`까지 간다. 서비스 E2E는 integration에 둔다 |
| AIW-A27 | U5 | Compute worker가 소비 뒤 crash할 때 소모되는 attempt를 측정해 기록한다(D8-5의 알려진 비용) |
| AIW-A28 | U5 | 준비 시간·메모리·디스크를 큰 Revision(V2 크기 측정의 최대 Revision)으로 측정해 `PREPARE_LEASE`·`MaxConcurrent`·한도 기본값을 확정한다. 측정 전 기본값을 확정 값으로 쓰지 않는다 |
| AIW-A29 | 전체 | `go vet`, `internal/architecture`, 단위·PostgreSQL 통합 test, 문서 링크 검사. 로컬 Windows의 socket 제약과 Linux CI(`-race` 포함)를 구분해 기록한다 |
| AIW-A30 | U4 | 보낸 Run(UNKNOWN·`CREATE_HELD` 포함)은 Session·Book·Account 삭제가 DB Tx 밖에서 Compute 삭제를 부르고, `PENDING`·재시작 동안 행·파일·`COMPUTE_RUNTIME` checkpoint를 남기며 `ABSENT` 뒤에만 지운다. 요청 identity와 `deletionGeneration`(1 이상)이 계약과 같다 |
| AIW-A31 | U4 | `409`·timeout·응답 유실·`503`·다른 요청의 영수증은 완료가 아니다. `409`는 재시도 예산을 쓰지 않는 보류이고, 나머지는 기존 삭제의 재시도 규칙을 따른다. 행·파일은 남는다 |
| AIW-A32 | U4 | 삭제와 create 전송의 두 순서가 모두 일관한다. 늦게 도착하거나 늦게 응답한 create가 job·행·파일을 되살리지 않는다 |
| AIW-A33 | U4 | `ABSENT` 기록의 commit 결과를 잃어도 다음 tick이 수렴하고 삭제가 끝난다 |

### 이 문서 밖에 남는 것

poll·grant 갱신·재시도(S3 상당), 결과 수신·검증·발행·ACK, Core 중계·실제 Member 권위, Main 선택, 결과 조회 채택(D10), V2 선택 활성화, 결과 발행 뒤의 결과 삭제,
`CREATE_HELD` 운영 절차(G3)는 각각 별도 결정과 단위다. 이 문서의 어떤 부분도 접수를 열거나 Worker 활성화의 근거가 되지 않는다.
