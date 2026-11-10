# 제출·UNKNOWN·grant·poll 실행 카드

상태: [Worker 검토안](README.md)의 W01~W04. 새 Go 실행/DB 계약의 채택·실행 증거가 아니다.
owner/Guard·parent-first/queue-only·시각/UNKNOWN은 [저장 Tx 규칙](../importing-storage/transactions-and-guards.md)을 따른다.

## W01 — Claim과 제출 준비

- 입력: due dispatch와 immutable Run input/policy/result pair. scheduler/process ID는 업무 identity가 아니다.
- 짧은 claim Tx: due/상태·claim lease CAS·필요 counter/관측 시각 기록 후 commit. claim row lock을 외부 작업까지 유지하지 않는다.
- 새 parent-first Tx: 현재 owner/Account/Book/Session·active head·source scope·두 artifact ID/role/hash/size/type/TTL·
  Run/attempt/version pin·lease를 확인한다. 현재 입력을 pin에 덮어써 통과시키지 않는다.
- 외부 Object exists·grant 서명/transport 준비는 DB Tx 밖. grant 발급 기록은 최종 현재 Guard/raw/claim에 묶인 짧은 Tx로 재검증한다.
  준비 후 삭제가 이기면 grant redemption과 최종 publication이 차단하며 이미 열린 stream 철회는 별도 자원 제어다.
- Compute job ID는 아직 없어도 된다. grant는 logical dispatch/Session/Artifact·role/hash·attempt/source generation에 결속한다.
- 최초 제출의 의미 입력·최초 token/key·grant/runtime 요청을 재현할 보호된 참조와 send intent를 durable하게 준비한 뒤 외부 제출한다.
  저장 구조는 실제 consumer/보안·cleanup 조건에 따라 정하며 범용 outbox/table을 미리 만들지 않는다.

정본 grant는 최대 5분·single-read다. [Issuer](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/security/src/main/kotlin/com/refinvest/core/tradingreview/adapter/security/SignedArtifactAccessGrantIssuer.kt)는 Object 확인 뒤 `recordIfEligible`,
[Redemption](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/artifactgrant/redeem/RedeemTradingArtifactGrantService.kt)은 consume commit 뒤 Object stream을 연다. consume 뒤 전송 실패도 소비 여부가 불명확하므로
동일 single-read credential을 다시 살리지 않는다. Compute가 승인된 grant update를 요청하도록 한다.

## W02 — Compute Submit와 결과 불명확성

| 외부 결과 | 영속 처리/복구 |
|---|---|
| 정당한 `202/jobId` | logical dispatch/Run·result pair를 검증한 receipt를 새 Tx에서 현재 head/lease로 저장 |
| 정본이 보장하는 명확한 미접수 | 같은 dispatch/key·원 semantic input으로 bounded schedule, 최초 접수로 추정하지 않음 |
| socket timeout·응답 유실·일반 5xx/불명확 429 | UNKNOWN. 새 key/job/attempt/grant를 생성해 회피하지 않음 |
| 계약/인증/입력 conflict | safe typed 분류. 입력 거부와 운영 failure를 구분하고 raw 응답을 사용자/로그에 전달하지 않음 |
| accepted 뒤 lease/Guard 상실 | stale worker의 binding 저장 금지. 외부 job은 사라지지 않으므로 원 identity로 reconcile/delete |

Normalization same key/fingerprint replay는 최초 **202/jobId**를 반환한다. Analytics의 200 current-status replay와 다르다.
create fingerprint는 최초 token·계산/결과 pin을 포함하고 grant URI/expiry는 제외한다. replay는 저장된 grant/token을 갱신하지 않는다.
최초 body/identity를 보존해 같은 요청으로 복구하고 status를 얻은 뒤 별도 grant update를 실행한다.
request body/credential이 필요한 재전송 자료는 암호화된 runtime 영역에 제한적으로 두고 log/metric·평문 멱등 장부에 넣지 않는다.

Core [Runtime](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationRuntimeAdapter.kt)의 `create_started_at` fence는 PENDING 재claim을 막고 `holdUnknownCreate`로 보류한다.
현재 Go에 일반 자동 UNKNOWN resolver가 있다고 하지 않는다. **권장 Go 경로**는 보류 → 원 요청 replay/receipt 확인 →
현재 scope/lease 아래 binding 저장이며, 영속 재현 자료/복구 owner·기한·운영 remediation을 구현 전 확정한다.
lease 만료·새 connection의 SELECT miss·프로세스 종료만으로 미접수/실패가 확정되지 않는다.
재현 자료가 없는 legacy UNKNOWN은 최신 config/새 credential로 원 요청을 추정하지 않고 보류·인계/운영 복구 대상으로 분류한다.
삭제는 jobId를 몰라도 원 Run ID로 Compute tombstone을 설치하는 [runtime 삭제](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_RUNTIME_DELETION.md)를 사용한다.

Core [Client](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/RestClientTradingNormalizationClient.kt)는 정확한 capacity 503/code/양의 Retry-After 조합만 명확한 미접수로 분류하고 일반 429/5xx는 UNKNOWN으로 본다.
Go adapter도 개별 HTTP status만으로 안전한 재시도를 단정하지 않는다. 승인된 retry delay는 Retry-After와 남은 예산을 함께 검사한다.

## W03 — Status와 Grant Update

1. due SUBMITTED claim을 commit한 뒤 status를 요청한다. job/logical dispatch/Run·input hash spec/hash·정확 VersionSet·
   source generation·result pair·현재 token/revision/action을 해석한다. unknown field/state를 성공 상태로 보정하지 않는다.
2. `NONE`: 정상 pending/running poll을 예약한다. poll 성공은 dependency 오류 counter를 reset할 수 있지만 Run/attempt·고정 deadline을 갱신하지 않는다.
3. `REPLACE_QUEUED_GRANTS`: 같은 job·현재 token과 두 fresh role grant를 사용한다.
4. `START_RETRY_ATTEMPT`: 닫힌 이전 attempt와 budget을 검증한 뒤 이전에 안 쓴 next token을 durable 기록한다. 같은 job을 유지한다.
5. update send 전에 mode·expected revision/token·next token·input/version/source generation·두 grant와 **독립 key/body/fingerprint**를
   고정한다. URI/expiry까지 update fingerprint에 포함되므로 재전송 때 새 grant/key를 만들지 않는다.
6. 외부 update 후 receipt/status를 새 Tx에서 현재 Guard/lease와 결속한다. timeout/409는 무조건 새 update가 아니다.
   원 update replay·현재 status로 성공/다른 writer 승리/stale를 판정하고 늦은 receipt가 새 revision을 덮지 못하게 한다.

grant wait deadline/cutoff는 Compute가 DB 시각으로 고정한 값이다. operation 시간과 fresh grant TTL을 함께 검사하고
기한 equality/반복 polling으로 연장하지 않는다. live Compute lease·terminal·scope/input/version mismatch는 갱신 허가가 아니다.
Core [Poll](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/poll/PollTradingNormalizationService.kt)은 호출마다 `grantUpdateKey()`를 만들고 결과를 polling으로 수렴시킨다.
정본의 durable update key/body와 crash/replay 보존을 Go에선 명시 계약으로 강화할 후보이며 Core 경로 전체를 검증했다고 하지 않는다.

## W04 — 재시도·Terminal 판정

| 재시도 단위 | 유지 | 변경/조건 |
|---|---|---|
| 생성 응답 유실 | Run·dispatch/key·최초 token/body | 원 receipt 복구; grant renewal로 대신하지 않음 |
| queued grant 교체 | Run·job·token | 새 grant revision, 독립 durable update |
| Compute 내부 retry attempt | Run·job·계산 pin | 승인 action·예산 아래 next token·revision |
| retryable terminal job | Run·immutable input/policy | 새 dispatch/key·token·retry lineage, 이전 job 부활 금지 |
| 사용자 명시 Retry | 보존된 이전 이력·정본의 입력 재사용 규칙 | 새 Run/retryOf·접수 mapping. 자동 retry와 다른 API 계약 |
| result 수신·ACK 재전송 | 확정 descriptor / ACK identity | 각기 별도 counter·nextDue·lease |

Run pin의 maxAttempts/maxElapsedTime·초기/최대 delay·jitter와 해당 counter를 사용한다. 포화 산술·시간 overflow·음수/파손 policy를
검사하며 최신 config/default로 복구하지 않는다. delay·Retry-After가 남은 budget을 넘으면 안전한 종료/복구 경로로 전이한다.
정상 PENDING/RUNNING을 dependency 실패 횟수로 세지 않는다. 현재 Core submit/poll/result의 경계 equality가 완전히 동일하다고
가정하지 않고 전체 counter/시계 매핑을 확정한다. 성공 poll마다 무조건 hard deadline을 도입하는 정책 변경도 하지 않는다.

결정적 원본 형식/지원 범위/record conflict는 complete failure/quality와 REJECTED, 운영/무결성 문제는 적절한
PROCESSING_FAILED를 기록하고 둘 다 Revision을 만들지 않는다. fail CAS 뒤 Session 전이 실패는 전체 rollback이다.
취소/오래된 attempt/삭제 무효화와 일반 입력 거부를 섞지 않으며 safe code·retryable·userAction은 정본 mapping을 따른다.

근거: [Dispatch](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/dispatch/DispatchTradingNormalizationService.kt)·[Poll](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/poll/PollTradingNormalizationService.kt)·[Retry schedule](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationRetrySchedule.kt)·[Lifecycle](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationWorkerLifecycle.kt)·
[Compute create/grant repository](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_review_jobs.py)·[Persistence §7.1](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_REVIEW_PERSISTENCE.md#71-import).
