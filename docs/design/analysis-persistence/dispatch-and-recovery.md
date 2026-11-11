# APC-P08~11 — Dispatch·intent·receipt·CAS

상태: [상세 계약](README.md)의 후보. [AW01~06](../analysis-worker/README.md)과 저장 lock graph를 따른다.
물리 field 이름과 단계 enum은 내부 후보이며 public 상태·새 예산을 도입하지 않는다.

## 입출력 계약

| 능력 | 주요 입력 | 반환/원자 변경 |
|---|---|---|
| APC-P08 ClaimNext/RenewClaim/ReleaseClaim | 검증된 단계·bounded limit·worker instance, 기존 nonce/epoch | WorkClaim/found 또는 갱신 receipt. ClaimNext는 queue-only 짧은 Tx; renew/release는 아래 parent 참여 조건을 구분 |
| APC-P09 PrepareCreate/RecordCreateOutcome/ReconcileCreate | Run/claim·complete input ref·원 key/fingerprint/body ref·검증한 effect proof | 고정 create intent, exact job binding/known reject/unresolved receipt |
| APC-P10 PrepareGrantUpdate/RecordGrantReceipt/ReconcileGrantUpdate | current job/claim·mode/expected remote identity·두 grant·key/body·최초 응답 | 원 action의 effect receipt/해소 상태. 최신 job 상태와 별개 |
| APC-P11 RecordStatusObservation/ScheduleNext/FinishFailure | 원 poll intent·검증 status/정책별 plan·현재 claim/Run | 승인 상태/pins·nextDue·독립 counter/failure·Run/Dispatch의 원자 receipt |

## APC-P08 queue-only claim

```sql
-- 신규 제출용 예시. 다른 단계의 predicate는 별도 계약으로 고정한다.
SELECT q.id
FROM candidate_analysis_dispatch q
WHERE q.phase = 'SUBMIT_READY' AND q.create_started_at IS NULL
  AND q.next_due_at <= :candidate_time
  AND (q.lease_until IS NULL OR q.lease_until <= :candidate_time)
ORDER BY q.next_due_at, q.id
LIMIT :bounded_limit
FOR UPDATE OF q SKIP LOCKED;
```

선택한 row는 같은 Tx에서 lock 뒤 fresh DB 시각으로 상태/due/lease를 재검사하고 nonce/claim epoch·유한 lease·해당 claim count를 갱신/RETURNING한다.
`:candidate_time`은 후보 선택용이고 final 판정 시각은 adapter가 lock 뒤 관측한다. caller가 보낸 now를 권위로 받지 않는다.
SUBMIT_READY에 UNKNOWN을 섞지 않는다. RECONCILE_CREATE는 원 intent/send fence가 있는 항목을 자기 predicate로 선점해 원 요청을 복구한다.
preparation/poll/result/ACK/cleanup도 각 상태/expiry/차단 조건을 정의한다. 한 generic phase 인자를 임의 SQL/column으로 변환하지 않는다.
빈 queue의 found=false는 정상이며 부분 Update 실패는 오류/rollback이다.
ReleaseClaim은 원 nonce/epoch 아래 자기 lease만 조건부로 내려놓는다. send fence·UNKNOWN·원 intent/phase·누적 counter를 지우거나
미해결 작업을 SUBMIT_READY로 돌리지 않는다. 외부 효과가 있을 수 있으면 먼저 해당 복구 checkpoint를 보존한다.

queue claim에서 parent lock/외부 I/O를 수행하지 않는다. join이 필요해도 잠금 대상을 q로 명시하고 실제 FK/trigger의 parent 역대기를 검증한다.
SKIP LOCKED는 queue 경쟁 회피용이며 정확한 일반 조회/전체 count에 사용하지 않는다. 모든 종류의 잠금 대기가 없다는 뜻도 아니다.
근거: [PostgreSQL 17 SELECT](https://www.postgresql.org/docs/17/sql-select.html).

## claim epoch·row version·heartbeat

WorkClaim은 dispatch/Run/phase·원 intent ref·nonce/claim epoch·lease expiry를 갖는다. root/Tx/SDK handle은 없다.
새 선점은 epoch/nonce를 바꾸며 renewal은 같은 epoch/nonce를 유지하는 후보로 둔다.
row version을 renewal에서도 증가시킨다면 외부 작업 시작 때의 row version을 완료 CAS에 그대로 써서 정상 receipt를 거절하지 않는다.
parent-first 완료 Tx에서 current Run→Dispatch를 잠그고 **현재** row version/lease와 **원** claim epoch/nonce·intent version을 비교한 뒤 저장한다.
서로 다른 의미의 version을 하나의 숫자로 합치거나 모든 version을 무시하는 방식으로 해결하지 않는다.

```sql
-- parent/Run/Dispatch 순서로 잠그고 검증한 뒤의 heartbeat predicate shape.
UPDATE candidate_analysis_dispatch
SET lease_until = :new_lease_until, row_version = row_version + 1
WHERE id = :dispatch_id AND claim_epoch = :claim_epoch AND lease_nonce = :lease_nonce
  AND row_version = :loaded_row_version AND lease_until > :post_lock_time
  AND phase = :expected_phase
RETURNING id, claim_epoch, row_version, lease_until;
```

nonce만 맞아도 만료한 lease를 부활시키지 않는다. 새 lease 상한은 승인 operation/budget/차단 상태와 함께 검증한다.
renew/release가 parent 권위를 필요로 하면 같은 parent-first graph에 참여하고, queue-only 방식이면 parent를 역으로 기다리지 않는 조건을 검증한다.
동일 row에 대한 renewal/완료 경쟁은 짧은 잠금과 current row reload로 직렬화한다. old Worker가 token을 안다고 새 epoch의 권한을 얻지 않는다.
같은 claim 안의 허용 phase 진전은 원 operation/intent ref에 결속한다. 과거 phase를 고정해 정상 renewal을 실패시키거나
임의의 새 phase를 같은 작업으로 인정하지 않으며, 최종 receipt 저장/반환 때 heartbeat 중단·join과 claim 해제를 조율한다.

## APC-P09 원 create intent·불명확성

PrepareCreate는 complete binding/source/policy·첫 token/generation·create key/stable fingerprint·보호된 grant-bearing 요청 ref와 send fence를
현재 Guard/claim 아래 저장한다. 같은 intent의 재요청은 full identity Existing이며 다른 body/pin으로 덮지 않는다.
최초 HTTP 전에 send 가능성을 durable하게 기록하고 commit한다. 그 뒤 timeout/종료면 실제 send 여부와 관계없이 reconciliation 대상이다.
확실한 미접수 뒤 재전송은 원 stable identity/key·새 grant intent의 허용 전환을 검증하며 이전 기록을 지우지 않는다.

RecordCreateOutcome은 202의 작은 Accepted와 200의 current status를 구분한다. exact job/Run/logical·input/token/generation/policy/시간을 확인해
immutable job binding을 저장하고 필요한 Run/Dispatch를 원자 갱신한다. 이미 진전/terminal인 Run을 지연 응답으로 초기화하지 않는다.
한 Run의 다른 job ID를 upsert하지 않는다. stale claim의 응답은 새 Worker가 원 intent로 복구할 자료이지 old Worker의 저장 권한이 아니다.

ReconcileCreate는 원 key/job·same-fingerprint replay/권위 effect·현재 Guard와 원 intent를 함께 받는다.
capacity의 확실한 no-job 거절과 repository key 조회 전 generic 503/422를 구분한다. 이번 거절이 과거 UNKNOWN을 없애지는 않는다.
known job 404·SELECT miss·유한 key 보관 창 종료 뒤 create replay로 새 job/cutoff를 만들지 않는다.
DB commit UNKNOWN과 remote create UNKNOWN은 별도 outcome/receipt로 복구하며 둘을 같은 rollback으로 취급하지 않는다.

## APC-P10 grant action effect

PrepareGrantUpdate는 원 job/expected revision/token/input hash/VersionSet hash/generation/cutoff·mode·next token·두 fresh grants 전체를 고정한다.
full-body fingerprint에는 locator/expiry가 포함되고 update key는 create/public key와 다르다.
REPLACE_QUEUED_GRANTS는 같은 token/attempt, START_RETRY_ATTEMPT만 distinct next token/attempt 증가다. 각 remote precondition은 AW05대로 검사한다.
한 job의 unresolved update는 하나로 직렬화하는 우선안이다. 새 Worker는 그 원 intent/next token을 복원한다.

RecordGrantReceipt는 원 key/body/job/mode와 expected→returned revision/token/attempt를 비교해 **그 action의 effect**를 기록한다.
최초 receipt replay는 최신 status가 아니므로 원 receipt의 PENDING/token/revision으로 current Run/Dispatch를 덮지 않는다.
최신 progress는 APC-P11에서 원 intent/receipt와 현재 epoch를 함께 검증해 반영한다.
timeout/receipt commit UNKNOWN 뒤 key/body/expiry/next token을 바꾸지 않는다. 효과 불명확인 상태의 409/404를 새 action 허가로 쓰지 않는다.

## APC-P11 상태·counter·clock

RecordStatusObservation은 원 poll ref와 current job/claim·known update effects·exact pins를 확인한다. 높은 revision도 설명 가능한 원 intent 없이 자동 채택하지 않는다.
ScheduleNext는 단계별 nextDue와 승인 counter만 갱신한다. 정상 poll은 Compute attempt를 소비하지 않으며 누적 실패 예산을 reset하지 않는다.
연속 장애 streak가 실제 소비자에게 필요하면 별도 의미/리셋 조건을 정의하고 누적 budget/원 deadline과 분리한다.
FinishFailure는 승인 safe failure/정책과 현재 Run/control을 확인해 Run·Dispatch·필요 논리 claim·차단/cleanup 의도를 원자 저장한다.
active claim 참조를 변경하는 경로는 logical fence를 Run보다 먼저 획득하고, FAILED 후 재접수 가능 여부를 AP01 대신 결정하지 않는다.
상태 관측만으로 public Run을 먼저 FAILED로 바꾸고 나머지를 뒤 tick에 저장하지 않는다.
unexpected CANCELLED·local FAILED 뒤 current payload의 disposition은 미해결 계약을 우회하지 않는다.

Go claim count·실제 전송/SDK replay·poll 실패·download·ACK/cleanup·Compute attempt/grantRevision은 서로 다른 필드/축이다.
정책 version·원 retry anchor·cutoff·nextDue/actual error history를 재시작/새 단계에서 0이나 now로 보정하지 않는다. 산술 overflow도 실패로 분류한다.
lock 뒤 관측은 `clock_timestamp()` 등 실제 DB 시각으로 명시하고 transaction 시작 `now()`/CURRENT_TIMESTAMP와 구분한다.
근거: [PostgreSQL 시각 함수](https://www.postgresql.org/docs/17/functions-datetime.html#FUNCTIONS-DATETIME-CURRENT).
Compute 자기 SQL의 CURRENT_TIMESTAMP 동작을 Go post-lock 시각 검증의 증거로 재사용하지 않는다.
