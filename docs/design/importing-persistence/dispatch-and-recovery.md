# Dispatch·Receipt·복구 저장 계약

상태: [상세 계약 후보](README.md)의 P06~P09. [Worker 제출/재시도 카드](../normalization-worker/submission-grants-and-polling.md)를
구체화하며 production API/새 table·resolver 구현을 뜻하지 않는다.

## 메서드와 Receipt

| ID / 능력 | 메서드 후보 | 반환·원자 단위 |
|---|---|---|
| P06 due claim | ClaimNext(request), ClaimSubmitted(request), ClaimReady(request) | 각 typed claim·found. due/상태·lease/nonce·단계 counter·send fence 해당 시 기록 후 commit |
| P07 실행 상태 | RecordSubmitted(receipt), SchedulePoll(plan), RecordPollFailure(plan), FinishFailure(plan) | current Run/Session/head·lease CAS와 관련 Run/Attempt/Session/audit의 원자 receipt |
| P08 create 복구 | PrepareCreate(intent), HoldUnknown(claim, safeReason), ReconcileCreate(proof) | 최초 key/body/token·보호 runtime 참조와 send 의도, committed/known-not-accepted/unresolved 구분 |
| P09 grant update | PrepareGrantUpdate(plan), RecordGrantReceipt(receipt), ReconcileGrantUpdate(proof) | 독립 key/exact body·expected/next token/revision·두 grant·현재 attempt/audit 결속 |

Claim은 immutable dispatch/Run ID·stage(kind)·새 nonce·lease expiry·관련 expected version/attempt·필요 counter를 가진다.
명시 ID는 권한 증명이 아니며 저장 시 DB가 다시 검증한다. tx scope/SDK handle·전체 Aggregate/원 response JSON을 claim에 담지 않는다.
SubmittedReceipt는 dispatch/key·Run·source generation·최초/현재 token·검증한 job/result pair를 결속한다.
GrantReceipt는 update ID/key·mode·expected/returned revision/token·정확 요청 fingerprint와 job을 결속한다.
HTTP response를 그대로 receipt로 삼거나 늦은 응답의 job/token을 현재값으로 보정하지 않는다.

## P06 — Queue-only claim SQL shape

```sql
-- 설명용 현재 due SELECT. 후속 UPDATE/clock/RETURNING·상태별 fence는 아래 계약을 따른다.
SELECT id FROM trading_normalization_dispatches
WHERE status = :required_status AND next_attempt_at <= :observed_at
  AND (lease_expires_at IS NULL OR lease_expires_at <= :observed_at)
ORDER BY next_attempt_at, id
LIMIT 1 FOR UPDATE SKIP LOCKED;
```

선택한 row를 같은 짧은 Tx에서 새 nonce/expiry·관련 claim counter로 갱신하고 RETURNING한 뒤 commit한다.
SQL의 초기 due 시간은 후보 선택용이다. lock 대기 뒤 fresh clock·상태/lease를 확인하는 정확한 판정 위치와 expiry 기준을 검증한다.
PENDING은 `create_started_at IS NULL` 등 send fence를 포함한다. UNKNOWN인 PENDING을 일반 due로 돌려놓지 않는다.
claim transaction에서 부모 scope를 기다리지 않고, commit 후 P02/current lifecycle과 lease를 새 Tx에서 확인한다.

## P07 — 상태 저장 CAS

각 메서드는 최소 dispatch ID/Run ID·필요 상태·nonce/lease·token/job·Session active head/source scope를 검사한다.
metadata 의도 시각과 lease/TTL 현재성 판정 시각은 다르다. lock 뒤 실제 결정 시각을 관측하고
`expiry > observedAt`, due는 허용 경계를 명시한다. PostgreSQL `now()`는 Tx 시작 시각이므로 lock 뒤 fresh clock의 대체가 아니다.
fresh 관측도 commit 시각의 전역 동시성을 뜻하지 않는다. 잠금/선형화 지점과 모든 writer 참여가 필요하다.

SchedulePoll의 성공은 dependency 실패 counter를 reset할 수 있지만 submit/result/ACK 이력·원 Run createdAt을 reset하지 않는다.
RecordSubmitted는 Run/Attempt job binding·Run started_at의 기존 null 의미·audit까지 같이 저장한다.
FinishFailure는 승인된 Session 전이와 Run/Attempt/Dispatch terminal·raw terminal anchor/audit를 함께 저장한다.
late receipt/CAS 실패는 부분 성공이 아니다. 이미 얻은 remote job은 원 identity의 복구/삭제 대상으로 남긴다.

## Counter·Clock 매핑

| source 필드/행동 | Go 계약에서 구분할 의미 | 변경/reset |
|---|---|---|
| dispatch.attempt_count: PENDING/SUBMITTED claim 모두 증가 | dispatch 단계 claim 횟수와 submit budget에서 실제 쓰는 값 | claim crash도 증가했음을 보존. 실제 HTTP send 수로 단정 금지 |
| dispatch.poll_failure_count | 연속 poll dependency 실패 | failure 반영 시 증가·정상 poll 때 reset; 정상 PENDING 자체는 실패 아님 |
| dispatch.result_attempt_count → source 모델 attemptCount | receive claim/재시도 예산 | ClaimReady에만 증가, submit counter로 잘못 해석하지 않음 |
| Run.current_attempt / attempt_token | 승인된 계산 attempt | grant action·terminal job retry에서만 전이, claim마다 새 token 금지 |
| ACK.attempt_count | ACK claim/재전송 예산 | 독립 claim·pin된 ACK deadline. 결과 재발행 counter 아님 |
| Run.created_at / Run.started_at / Attempt.started_at | 접수·최초 제출 반영·source attempt 기록 시각 | source Attempt는 접수/advance 시각. 실제 child execution 시작으로 변경 금지 |
| create_started_at / next_attempt_at / lease_expires_at | send 불명확성 fence·due·저장 권한 | 현재성 검증과 operator proof 없이 fence 해제 금지 |

새 이름은 Go receipt/의미 매핑 후보이며 새로운 물리 column을 선언하지 않는다. 기존 누적 count를 근거 없이
submit/poll count로 분해하거나 migration 때 0으로 초기화하지 않는다. retry policy·elapsed origin·지터·Retry-After와 overflow는
각 단계에서 검증하고 generic Retry(func)로 외부 효과 전체를 반복하지 않는다.

## P08 — UNKNOWN과 source의 운영 복구

PrepareCreate는 최초 immutable 계산 입력/dispatch key/token과 재현 가능한 보호된 요청 참조·send intent를 고정한다.
전송 timeout 뒤 HoldUnknown은 결과 불명확성을 보존하고 새 dispatch/key를 허용하지 않는다.
ReconcileCreate는 원 요청 replay/권위 idempotency/job 증거와 현재 Guard/Run/attempt를 비교한다. 같은 key의 SELECT miss만으로
known-not-accepted를 만들지 않는다. 무결한 재현 자료가 없는 legacy는 보류·운영 복구다.

Core [V10](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V10__trading_normalization_transition.sql)은 pause epoch·safe evidence와 DBA 전용 reconcile 함수를 제공한다. function은 create fence와
현재 Run/Session을 검사하고 증명된 job binding 또는 미접수만 반영한다. 자동 Go runtime resolver가 아니다.
Go의 원 요청 재전송 경로와 운영 remediation 권한/증거는 분리하고, DBA 함수/Connection·public 관리 API를 application Port로 노출하지 않는다.
실제 저장 자료/암호화/보관·복구 owner/기한을 확정하기 전 PrepareCreate 등의 이름으로 완성된 능력을 주장하지 않는다.

## P09 — Grant Update의 durable 준비

한 update의 mode·expected revision/token·next token·source/input/version·두 role URI/expiry·독립 key를 send 전에 고정한다.
canonical update fingerprint는 URI/expiry까지 포함하며 create fingerprint와 다르다. 민감 자료는 제한된 암호화 runtime 참조로 보존한다.
START_RETRY_ATTEMPT는 동일 prepare의 replay에서 같은 next token을 사용한다. source처럼 local advance가 먼저 commit될 수 있으면
pending update intent와 exact binding으로 crash를 복구하며 단순 현재 token 비교로 완료했다고 하지 않는다.
timeout/409는 원 update replay/현재 status와 비교해 수렴한다. 늦은 receipt가 최신 revision/attempt를 덮지 못한다.
기존 원 update가 해소되기 전 새 key·새 grant로 바꾸는 것은 다른 요청이며 자동 retry가 아니다.

근거: [Runtime](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt)·[Poll](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/poll/PollTradingNormalizationService.kt)·[Result claim](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[V3](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V10](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V10__trading_normalization_transition.sql)·
[정본 fingerprint](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md#51-logical-keys).
