# Validation 접수·명시적 Retry

[공통 기준](README.md)과 [Run Domain](../importing-domain/normalization-run.md)을 함께 읽는다.
두 command는 계산 완료가 아니라 durable 실행 접수다. Worker의 실제 grant/poll/result/publication/ACK 구현은 후속이다.

## ValidateImportSession

| 입력 후보 | 출처·의미 |
|---|---|
| Actor, SessionID, Key | 검증 경로, path, Idempotency-Key |
| TargetVersionSet | body의 optional nullable exact typed value. raw JSON/map/HTTP DTO를 Domain에 전달하지 않음 |

body 자체는 필수 JSON object이며 `{}`와 targetVersionSet만 있는 object가 현 계약이다.
선택값의 absent/null 처리와 duplicate key/unknown field·버전 필드 검증을 adapter와 Application 경계로 나눈다.
Result 우선안은 SessionID receipt, public은 현재 Session view와 202다. RunID/Compute jobId는 public DTO에 임의 추가하지 않는다.

RECEIVED와 정확히 두 UPLOADED·실행 가능한 ACTIVE raw, 올바른 role별 descriptor/hash/TTL·VersionSet·정책을 확인한다.
owner와 Account→Book→Session Guard/현재 generation을 lock 아래 다시 검사한다. 기존 current Run이 있으면
어떤 replay/동시 요청이 같은 실행을 가리키는지 확인하고, 새 key라고 새 Run을 무조건 생성하지 않는다.
source는 VALIDATING에서 active Run 일치를 확인한 뒤 새 key에도 기존 Session을 반환한다.
terminal Session의 같은 key replay와 새로운 Validate 요청은 구분하며, REJECTED를 corrected 재입력으로 되돌리지 않는다.

| 단계 | 책임·원자성 |
|---|---|
| 준비 | 승인된 actor·해석한 요청·정책/버전 준비. 외부 registry/Compute/Storage I/O는 Tx 밖 |
| 접수 Tx | 현재 Guard/Session·멱등 claim·입력/정책/TTL 검증; Run/Dispatch·Session VALIDATING·mapping을 한 Tx로 저장 |
| commit 뒤 | receipt/조회 응답. Worker는 durable dispatch를 선점해 Compute에 제출 |

Run 입력은 Session/두 artifact와 exact normalizer/reconstruction·terms·policy·source generation에 고정한다.
Run/dispatch/attempt 식별과 결과 schema/hash 쌍·retry/delivery 정책도 정본대로 저장한다. 전체 Session VersionSet과
normalization identity projection을 혼동하지 않는다. Compute의 create/ACK 키는 public key와 다른 namespace다.
새 입력/Run에 legacy nullable pin을 current default로 채워 실행하지 않는다.

필수 role 누락은 동기 **422 MISSING_REQUIRED_ARTIFACT**이며 RECEIVED와 slot은 그대로다.
raw 만료/삭제는 410, 지원 안 되는 version은 422, 상태/identity/멱등 경합은 해당 409,
admission 전 dependency/전환 gate 실패는 503이며 Run/Dispatch/mapping을 남기지 않는다.
접수 뒤 Compute의 결정적 source 오류는 202 이후 REJECTED, 운영/integrity/delivery 실패는 PROCESSING_FAILED다.
timeout/Compute capacity가 즉시 source rejection을 뜻하지 않는다.

**버전 선택은 미확정 리뷰다.** OpenAPI는 omitted targetVersionSet을 admission 시 current exact set으로 설명하지만
source factory는 생성 때 Session.versionSetJson을 고정해 사용하고 다른 요청값을 VERSION_UNAVAILABLE로 거절한다.
실행 가능성 검사도 currentJson과의 전체 equality다. 어느 쪽으로 통일할지 Context에서 먼저 정리하며
Go 카드가 최신 version 지원 범위나 재처리 동작을 바꾸지 않는다. [IUC-R02](review-and-acceptance.md)를 따른다.

멱등성은 owner+validateTradingImportSession+key다. 현 payload는 SessionID와 requested target의 canonical 표현,
`validate` marker다. omitted와 명시적 pinned set이 같게 resolve돼도 fingerprint가 같다는 보장은 없다.
replay에서 현재 버전 availability/gate를 검사하는 순서가 기존 접수 반환을 불필요하게 막는지 검토한다.
반대로 이미 차단된 scope를 replay가 우회해서는 안 된다. 새 실행 admission·현재 읽기 권한·기존 접수 복구를 구분한다.

수용: role 누락·raw TTL 경계·generation 변경, 동일/다른 key 동시 Validate와 active Run 불일치,
버전 요청 absent/null/exact/unsupported·current 변경, 중간 DB 실패/UNKNOWN·202 응답 유실,
source rejection/운영 실패가 Revision/quality를 합성하지 않는지 확인한다.
[source Validate](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/validate/ValidateTradingImportSessionService.kt), [입력 준비 factory](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionFactory.kt), [Guard](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionGuard.kt).

## RetryImportSession

입력은 Actor·SessionID·Key이며 현재 public에는 request body/새 version override가 없다.
Result는 SessionID receipt, 응답은 Session view와 202다. 일반 Validate·자동 attempt retry·복합 재처리와 구분한다.

전제는 retry 가능한 PROCESSING_FAILED, retained ACTIVE raw·동일 source generation·원래 exact input/VersionSet이다.
현재 owner/부모 chain과 Session deletion·현재 Run을 검사한다. source는 failure.retryable=true도 요구한다.
새 Run을 만들고 retryOf를 남기며 Session은 VALIDATING으로 전이한다. 이전 Run history/terminal failure를 수정하지 않는다.
새 execution attempt/dispatch·정책 pin·멱등 mapping을 같은 Tx에 저장하고 Compute는 Worker가 제출한다.

자동 재시도는 같은 Run/고정 정책의 attempt/dispatch 변화다. 명시 retry는 **새 Run**이지만
inputSetHash·원래 source identity/VersionSet·terms·결과 schema/hash 쌍을 보존하고 새 계산 조건으로 몰래 바꾸지 않는다.
입력 identity가 같은 retry와 결과 쌍/version을 바꾸는 명시 재처리도 구분한다.
새 Run의 retry/delivery 정책 선택은 별도다. 현재 factory는 현재 settings를 읽으며
이를 이전 정책과 같아야 한다고 새 불변식으로 단정하지 않는다([IUC-R03](review-and-acceptance.md)).

같은 key replay는 기존 접수와 현재 Session 상태로 수렴하며 새 Run/dispatch를 만들지 않는다.
새 key로 현재 VALIDATING/ACCEPTED/REJECTED를 다시 Retry하면 기존 상태 규칙을 적용한다.
expired raw는 **410 SOURCE_ARTIFACT_EXPIRED + REUPLOAD_REQUIRED**, 삭제 Session은 410 RESOURCE_DELETED,
잘못된 상태/변경된 input identity는 409, 원 version 실행 불가는 422, 의존성/전환 gate는 503을 대조한다.
corrected source는 새 Session이고 raw-only 삭제는 기존 Revision을 파괴하는 retry로 해석하지 않는다.

request timeout/abort는 commit된 retry를 취소하지 않는다. Worker 재시작도 raw TTL·고정 budget을 연장하지 않는다.
오래된 Run/attempt 결과는 발행하지 않으며 일반 stale attempt에 DISCARDED_STALE ACK를 임의 전송하지 않는다.
정본의 삭제 generation stale disposition과 결과 ACK Outbox/중복 발행 차단을 유지한다.

수용: retryable 실패/아닌 실패·다른 terminal 상태, 만료 직전/동일 시각·raw 삭제 경합,
same key replay와 new key 경쟁, retryOf/old Run 보존, terms/hash/result pair 불변과 정책 선택,
전달 지연 old attempt/commit UNKNOWN/worker 재시작에서 새 Run 하나로 수렴해야 한다.
[source Retry](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/retry/RetryTradingImportSessionService.kt), [factory](https://github.com/refinvest-dev/core-api/blob/8a537fa03ecd4ff14f2348acb6ff5a2c0a6e63c2/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/normalization/NormalizationAdmissionFactory.kt), [정본 Import orchestration](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md).
