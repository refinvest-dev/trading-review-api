# NormalizationRun·입력 pin·실행 경계

상태: **구현 전 검토안**. [소유권/Go 규칙](README.md)·[Session/Artifact](session-and-artifacts.md)·[수정 후보/검증](review-and-acceptance.md).
정본 [Acceptance §3.1a](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md#3-state-transition-contract),
[Identity](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_NORMALIZATION_IDENTITY.md)·[Integrity](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md)·
[Delivery](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_NORMALIZATION_RESULT_DELIVERY.md)를 따른다.

## 실행 모델 카드

| 묶음 | 불변/변경 기준 |
|---|---|
| Run ID·Session/owner/Book 참조 | admission identity. 현재 Core Run ID는 UUID string이며 새 Root Snowflake 결정으로 재발급하지 않음 |
| 입력 pin | role별 artifact identity/descriptor, source/review timezone·상품/mode·정확한 VersionSet·instrument terms/data policy |
| 실행 정책 | retryPolicyVersion/상세 정책·ResultDeliveryPolicy·결과 schema/hash 쌍. 한 Run/job 안의 재시도/재시작에서 변경 금지 |
| 실행 binding | active Run ID·current attempt/token·Compute job ID·generation·dispatch/lease의 현재 조합 |
| 상태/시각 | 독립 Run status·nextAttemptAt·createdAt/startedAt/updatedAt/completedAt·safe failure/version |
| 명시 retry 이력 | retryOf로 이전 terminal Run을 연결. self-reference/terminal 재개 금지, 원 failure/attempt 감사 보존 |

Session 소속과 독립 실행 상태는 양립한다. 별도 Run table/worker tick은 Root 우회를 허용하는 근거가 아니다.
Root와 모든 과거 Run을 메모리에 적재하지 않아도 현재 Session/Run/pin을 결속하는 Tx/capability가 필요하다.
Domain은 외부 Compute 호출·lease 선점·SDK·DB clock을 하지 않는다. SQL의 원자적 조건과 Domain 전이는 같은 의미를 보장한다.

## 혼동하지 않을 identity/hash

| 값 | 대상/범위 | 포함하지 않거나 바꿀 수 없는 것 |
|---|---|---|
| artifact raw SHA-256 | 실제 원본 bytes | 암호문/filename·다운로드 URL 아님 |
| inputSetHash | V1 NormalizationInputIdentity의 정확한 9개 root field | Run/attempt/generation·grant·크기/media·delivery/result 표현 pin 아님 |
| Core logical key | owner scope + inputSetHash + 결과 schema/hash 쌍 + generation | HTTP 공개 멱등 키·Compute create fingerprint와 동일 개념 아님 |
| dispatch/create identity | Run/correlation·최초 token/generation·결과 쌍 등 immutable create field | timeout 후 새 key/job 임의 생성·POST replay로 grant 교체 금지 |
| payloadSha256 | 받은 단일 HTTP entity body의 exact UTF-8 bytes | JSON 재직렬화한 bytes·semantic resultHash 아님 |
| resultHash/manifest/section hash | 정본의 canonical 결과 의미와 digest 구조 | inputSetHash 일치만으로 결과 검증을 생략하지 않음 |

V1 identity는 hashSpecificationVersion, tradingBookId, sourceImportSessionIds, artifactsByRole,
sourceTimezone, reviewTimezone, declaredProduct, declaredPositionMode, targetVersionSet이다.
targetVersionSet은 정확한 normalizer/reconstruction 및 composite versionSetHash를 보존한다.
Session 전체 VersionSet에 analytics가 있어도 normalization identity에는 analytics를 넣지 않는다.
resultSchemaVersion/resultHashSpecificationVersion은 별도 immutable 결과 표현 pin이며 inputSetHash에 추가하지 않는다.

새 admission에서는 typed semantic pin과 순수 identity 검증/정규화 능력으로 구조·hash·descriptor 일관성을 확인하는
우선안이다. Domain 의미에 속하는 순수 canonical/hash 계산을 I/O 없는 domain service/leaf로 둘 수 있지만 HTTP DTO·
JSON tag/임의 map/SDK를 Aggregate에 노출하지 않는다. 실제 transport projection/중복 key·encoding 검사는 adapter 경계다.
Go 일반 JSON marshal·map 정렬·string 정렬만으로 RFC 8785를 구현했다고 하지 않는다. UTF-16 key 순서·Unicode scalar·
escape·원문 보존과 고정 oracle을 확인한다. 디코딩에서 손상 입력을 대체한 뒤라면 Domain 검증만으로 복원할 수 없다.
Go/Java/Compute의 catalog·strict ingress 조건은 [T04/T05](../account-book-storage/identity-and-values.md)와 함께 리뷰한다.

## admission과 복원

New Run은 Session의 명시 Validate/허용 Retry에서만 시작한다. 정확한 두 raw/owner/Book·현재 Guard/generation,
identity·버전 실행 가능성·정책/결과 쌍을 확인하고 Session VALIDATING + Run + Dispatch + 멱등 admission을 한 Tx에 저장한다.
승인된 요청 선택/registry의 버전·정책을 Application이 검증해 고정하며 임의 body의 pin 주장을 검증 증명으로 받지 않는다.
Run input의 deletionGeneration은 admission 당시 고정값이다. 현재 raw/Session/Book scope의 generation과 혼용하거나
Raw-only 삭제를 Book 전체 무효화로 확대하지 않는다. 오래된 Run의 불변 입력을 현재 세대로 덮어 쓰지 않는다.
초기 DISPATCH_PENDING/attempt 1은 실행이 이미 시작됐다는 뜻이 아니다. startedAt은 첫 실행 전 null, completedAt은 terminal 전 null이다.
nextAttemptAt·request timeout·lease expiry·영속 retry budget은 서로 대체하지 않는다. ADR-071 hard deadline 초안의 새 필드를 채택하지 않는다.

Restore는 정상 저장 이력과 지원하는 legacy absent pin을 구분해 표현한다. absent를 현재 config/default V1로 채워 실행하지 않는다.
새 admission의 필수 조건과 과거 metadata 조회를 같은 gate로 취급하지 않는다. 실제 legacy 버전 decoder/migration·재실행 허용은 별도다.
typed ID나 private constructor만으로 현재 actor/Guard·입력 hash·실행 가능성을 증명하지 않는다.

## Run·attempt·Dispatch 상태

| 사건 | 허용 의미 |
|---|---|
| admission | DISPATCH_PENDING, Session VALIDATING, durable Dispatch |
| Compute create accepted/replay | SUBMITTED, 기존 Compute job/correlation 보존 |
| 실행 claim | RUNNING과 현재 attempt/token. lease 소유/만료는 별도 저장 조건 |
| retryable 실패와 잔여 budget | RETRY_WAIT, Session VALIDATING 유지·실패/audit 보존 |
| 재제출/새 grant attempt CAS | 정본 SUBMITTED/RUNNING 계열, 같은 logical 계산 입력. create UNKNOWN은 동일 key로 조회/복구 |
| source rejection/예산 소진 | TERMINAL_FAILURE. source면 Session REJECTED, 운영 실패면 PROCESSING_FAILED |
| descriptor/수신 resource 확인 | RESULT_READY, 비공개 staging만. Compute COMPLETED는 Go 발행 완료 아님 |
| current binding + 전체 의미 검증 | PUBLISHING, 최종 publication Tx 준비 |
| 원자 publication commit | PUBLISHED + Session ACCEPTED·Revision/membership/pointer, 이후 PERSISTED ACK |
| 더 최신 Run/attempt·입력/버전/삭제 불일치 | OBSOLETE/실패 분류를 정본 gate별 적용, 늦은 결과 비공개/폐기 |
| PUBLISHED 뒤 ACK 실패 | PUBLISHED 유지. 같은 ACK만 재전송, Revision 재생성 없음 |

표는 [정본 전이](https://github.com/refinvest-dev/context/blob/8351e18e83c981d0199d14c74b165233ce82bd21/docs/TRADING_REVIEW_ACCEPTANCE.md#3-state-transition-contract)의 요약이다.
Core restartAfterJobFailure는 새 Dispatch/attempt를 만들며 같은 Run을 DISPATCH_PENDING으로 돌리는 구현 경로가 있다.
이를 정본 RETRY_WAIT/SUBMITTED/RUNNING 의미와 대조할 수정 후보로 기록하며 enum/전이를 이번에 변경하지 않는다.
Run currentAttempt, dispatch 제출 횟수, poll/result 수신 재시도, ACK 횟수는 다른 counter다. 한 숫자로 합치지 않고
후속 Use Case/저장 카드에서 어떤 budget이 어느 counter·기준 시각을 소비하는지 명시한다.

자동 retry는 동일 Run의 pinned policy와 입력을 유지한다. 명시 Retry는 새 Run이므로 원 계산 pin·instrument terms·결과 쌍·
generation/retryOf를 검증한다. 새 Run의 retry/delivery 설정 선택 범위는 [수정 후보](review-and-acceptance.md)의 리뷰 항목이며,
기존 Run/job의 정책을 바꿔도 된다는 뜻은 아니다. worker 재시작만으로 경과 budget/TTL을 초기화하지 않는다.

## 결과 검증·publication·ACK

descriptor의 identity/버전/결과 쌍·policy·expiry·길이를 확인하고, bounded stream으로 actual byte count/hash를 검증한다.
보호된 spool에서 exact bytes 검증을 마친 뒤 bounded parse/staging, count/section/manifest/result hash·근거 참조를 검증한다.
큰 결과/CSV bytes·전체 canonical item 배열을 Run에 넣거나 Domain Restore를 parser 대신 사용하지 않는다.
Session/상위 Guard·현재 attempt/input/version/generation·raw availability를 publication Tx 직전에 재검증한다.
검증 완료된 요약/참조와 PublicationStore capability로 Revision/membership·Session·Run·Book pointer·ACK outbox를 원자 저장한다.
V2의 analyticsInputSupplement는 Compute가 생성한 직접 근거·배분 fee/PnL·stable-time capability의 대응을
독립 검증해 Revision에 불변 저장한다. 누락된 보충값을 Go가 record에서 추정/0으로 채우지 않는다.
과거 Revision의 조회 가능성과 analytics 입력 사용 가능성도 구분한다(TR-I42).
대용량 payload/Storage/Compute 호출은 그 Tx 밖이다. 단순 normalization과 복합 재처리의 staged 동시 공개를 혼동하지 않는다.

ACK는 commit 뒤 전송한다. 결과 무결성 실패는 PROCESSING_FAILED/TERMINAL_FAILURE와 발행/PERSISTED ACK 금지다.
삭제 generation 변경에 의한 폐기에만 정본 DISCARDED_STALE을 적용하며, 이전 attempt 등 모든 stale 결과에 일괄 ACK하지 않는다.
ACK id·Run/attempt·payload/result hash·generation·disposition을 같은 값으로 재전송한다. ACK 성공/Run terminal·취소 접수는
실제 Compute resource/Object 삭제 완료의 근거가 아니다. purge/TTL/외부 부재는 별도 lifecycle 증거다.
